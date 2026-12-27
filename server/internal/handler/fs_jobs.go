package handler

import (
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"cloudpan/internal/oplog"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// ---- 文件复制/剪切后台任务（可观测进度、可取消、原子落位、失败回滚） ----

var errJobCancelled = errors.New("任务已取消")

type fsJobSource struct {
	PolicyID   uint   `json:"policyId"`
	PolicyName string `json:"policyName"`
	Path       string `json:"path"`
}

type fsJobView struct {
	ID            string        `json:"id"`
	Op            string        `json:"op"`
	Status        string        `json:"status"` // queued|running|done|error|cancelled
	Phase         string        `json:"phase"`  // copying|deleting|done
	SrcPolicyID   uint          `json:"srcPolicyId"`
	SrcPolicyName string        `json:"srcPolicyName"`
	DstPolicyID   uint          `json:"dstPolicyId"`
	DstPolicyName string        `json:"dstPolicyName"`
	DstDir        string        `json:"dstDir"`
	Sources       []fsJobSource `json:"sources"`
	CurrentPath   string        `json:"currentPath"`
	ItemCount     int           `json:"itemCount"`
	TotalBytes    int64         `json:"totalBytes"`
	DoneBytes     int64         `json:"doneBytes"`
	TotalFiles    int64         `json:"totalFiles"`
	DoneFiles     int64         `json:"doneFiles"`
	Percent       float64       `json:"percent"`
	Speed         int64         `json:"speed"`
	Error         string        `json:"error,omitempty"`
	CreatedAt     time.Time     `json:"createdAt"`
	UpdatedAt     time.Time     `json:"updatedAt"`
}

type fsJob struct {
	ID            string
	UserID        uint
	Op            string
	Status        string
	Phase         string
	SrcPolicyID   uint
	SrcPolicyName string
	DstPolicyID   uint
	DstPolicyName string
	DstDir        string
	Sources       []fsJobSource
	CurrentPath   string
	ItemCount     int
	TotalBytes    int64
	DoneBytes     int64
	TotalFiles    int64
	DoneFiles     int64
	Speed         int64
	Error         string
	CreatedAt     time.Time
	UpdatedAt     time.Time

	mu         sync.Mutex
	cancelCh   chan struct{}
	cancelOnce sync.Once
	lastT      time.Time
	lastBytes  int64
}

func (j *fsJob) snapshot() fsJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	pct := 0.0
	if j.TotalBytes > 0 {
		pct = float64(j.DoneBytes) * 100 / float64(j.TotalBytes)
	} else if j.Status == "done" {
		pct = 100
	} else if j.TotalFiles > 0 {
		pct = float64(j.DoneFiles) * 100 / float64(j.TotalFiles)
	}
	if pct > 100 {
		pct = 100
	}
	return fsJobView{
		ID: j.ID, Op: j.Op, Status: j.Status, Phase: j.Phase,
		SrcPolicyID: j.SrcPolicyID, SrcPolicyName: j.SrcPolicyName,
		DstPolicyID: j.DstPolicyID, DstPolicyName: j.DstPolicyName, DstDir: j.DstDir,
		Sources: j.Sources, CurrentPath: j.CurrentPath, ItemCount: j.ItemCount,
		TotalBytes: j.TotalBytes, DoneBytes: j.DoneBytes, TotalFiles: j.TotalFiles, DoneFiles: j.DoneFiles,
		Percent: pct, Speed: j.Speed, Error: j.Error, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt,
	}
}

type fsJobManager struct {
	mu    sync.Mutex
	jobs  map[string]*fsJob
	order []string
}

var fsJobMgr = &fsJobManager{jobs: map[string]*fsJob{}}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "fj" + hex.EncodeToString(b[:])
}

func (m *fsJobManager) add(j *fsJob) {
	m.mu.Lock()
	m.jobs[j.ID] = j
	m.order = append(m.order, j.ID)
	// 内存中只保留最近 200 个任务，历史记录由任务中心/操作日志持久化
	if len(m.order) > 200 {
		for _, id := range m.order[:len(m.order)-200] {
			if old := m.jobs[id]; old != nil {
				old.mu.Lock()
				finished := old.Status == "done" || old.Status == "error" || old.Status == "cancelled"
				old.mu.Unlock()
				if finished {
					delete(m.jobs, id)
				}
			}
		}
	}
	m.mu.Unlock()
}

func (m *fsJobManager) get(id string, userID uint) *fsJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil || j.UserID != userID {
		return nil
	}
	return j
}

func (m *fsJobManager) list(userID uint) []fsJobView {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]fsJobView, 0, 16)
	for i := len(m.order) - 1; i >= 0 && len(out) < 80; i-- {
		j := m.jobs[m.order[i]]
		if j == nil || j.UserID != userID {
			continue
		}
		out = append(out, j.snapshot())
	}
	return out
}

func (j *fsJob) set(fn func(j *fsJob)) {
	j.mu.Lock()
	fn(j)
	j.UpdatedAt = time.Now()
	j.mu.Unlock()
}

func (j *fsJob) addBytes(n int64) {
	if n <= 0 {
		return
	}
	now := time.Now()
	j.mu.Lock()
	j.DoneBytes += n
	if j.lastT.IsZero() {
		j.lastT, j.lastBytes = now, j.DoneBytes
	} else if d := now.Sub(j.lastT); d >= 300*time.Millisecond {
		j.Speed = int64(float64(j.DoneBytes-j.lastBytes) / d.Seconds())
		j.lastT, j.lastBytes = now, j.DoneBytes
	}
	j.UpdatedAt = now
	j.mu.Unlock()
}

func (j *fsJob) checkCancel() error {
	select {
	case <-j.cancelCh:
		return errJobCancelled
	default:
		return nil
	}
}

func (j *fsJob) cancel() {
	j.cancelOnce.Do(func() { close(j.cancelCh) })
}

type countingJobReader struct {
	r      io.Reader
	j      *fsJob
	pos    int64
	maxPos int64
}

func (c *countingJobReader) Read(p []byte) (int, error) {
	if err := c.j.checkCancel(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.pos += int64(n)
		// 目标驱动可能先扫描一遍（如百度分片上传预计算 MD5）再 seek 回来上传，
		// 进度只按到达过的最大偏移计，避免重复累计把速度/百分比算成 2 倍。
		if c.pos > c.maxPos {
			c.j.addBytes(c.pos - c.maxPos)
			c.maxPos = c.pos
		}
	}
	return n, err
}

// Seek 透传底层 ReadSeeker，使目标驱动可在不回退为整文件内存/临时落盘的情况下预扫描并分片读取。
func (c *countingJobReader) Seek(offset int64, whence int) (int64, error) {
	if s, ok := c.r.(io.Seeker); ok {
		pos, err := s.Seek(offset, whence)
		if err == nil {
			c.pos = pos
		}
		return pos, err
	}
	return 0, fmt.Errorf("源数据流不支持定位读取")
}

// jobStats 递归统计字节数与文件数（用于总进度）。
func jobStats(d fscore.Driver, vp string) (size int64, files int64, err error) {
	e, err := d.Stat(vp)
	if err != nil {
		return 0, 0, err
	}
	if !e.IsDir {
		return e.Size, 1, nil
	}
	children, err := d.List(vp)
	if err != nil {
		return 0, 0, err
	}
	for _, ch := range children {
		cp, jerr := fscore.Join(vp, ch.Name)
		if jerr != nil {
			continue
		}
		s, f, serr := jobStats(d, cp)
		if serr != nil {
			continue
		}
		size += s
		files += f
	}
	return size, files, nil
}

// copyTracked 把 src 递归复制到目标临时路径 dst（对应项本身，非父目录），逐字节上报进度。
func copyTracked(sd, dd fscore.Driver, src, dstVP string, j *fsJob) error {
	if err := j.checkCancel(); err != nil {
		return err
	}
	e, err := sd.Stat(src)
	if err != nil {
		return fmt.Errorf("读取源失败 %s: %w", src, err)
	}
	j.set(func(j *fsJob) { j.CurrentPath = src })
	if e.IsDir {
		if err := dd.Mkdir(dstVP); err != nil {
			return fmt.Errorf("创建目录失败 %s: %w", dstVP, err)
		}
		children, err := sd.List(src)
		if err != nil {
			return fmt.Errorf("列目录失败 %s: %w", src, err)
		}
		for _, ch := range children {
			sp, _ := fscore.Join(src, ch.Name)
			dp, _ := fscore.Join(dstVP, ch.Name)
			if err := copyTracked(sd, dd, sp, dp, j); err != nil {
				return err
			}
		}
		return nil
	}
	rc, err := sd.Open(src)
	if err != nil {
		return fmt.Errorf("打开文件失败 %s: %w", src, err)
	}
	defer rc.Close()
	if err := dd.CreateFile(dstVP, &countingJobReader{r: rc, j: j}); err != nil {
		if cerr := j.checkCancel(); cerr != nil {
			return cerr
		}
		return fmt.Errorf("写入目标失败 %s: %w", dstVP, err)
	}
	j.set(func(j *fsJob) { j.DoneFiles++ })
	return nil
}

// permanentDeleteSource 剪切完成后永久删除源（不进回收站，物理引用立即释放）。
func permanentDeleteSource(sd fscore.Driver, sp *model.Policy, src string) error {
	clean, err := fscore.Clean(src)
	if err != nil {
		return err
	}
	if err := sd.Delete(clean); err != nil {
		return fmt.Errorf("源删除失败 %s: %s", clean, err.Error())
	}
	return nil
}

type jobItem struct {
	sd     fscore.Driver
	sp     *model.Policy
	src    string
	size   int64
	files  int64
	e      fscore.Entry
	backup string
}

// fsJobIn 创建文件复制/剪切任务：
// op=copy 支持同盘/跨盘复制；op=move 仅跨盘剪切（同盘移动走瞬时 rename 接口）。
type fsJobIn struct {
	Op          string          `json:"op"`
	DstPolicyID uint            `json:"dstPolicyId"`
	DstDir      string          `json:"dstDir"`
	Overwrite   bool            `json:"overwrite"`
	Items       []crossCopyItem `json:"items"`
}

func (h *SiteHandler) CreateFsJob(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsJobIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Items) == 0 || (in.Op != "copy" && in.Op != "move") {
		dto.Fail(c, 400, "参数错误")
		return
	}
	dp, dd, ok := h.resolveWritableByID(in.DstPolicyID, c)
	if !ok {
		return
	}
	dstDir, err := fscore.Clean(in.DstDir)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	if dstDir != "/" {
		if e, err := dd.Stat(dstDir); err != nil || !e.IsDir {
			dto.Fail(c, 400, "目标目录不存在")
			return
		}
	}
	x := ctxOf(c)
	items := make([]jobItem, 0, len(in.Items))
	drivers := map[uint]fscore.Driver{}
	pols := map[uint]*model.Policy{}
	var totalBytes, totalFiles int64
	for _, it := range in.Items {
		src, err := fscore.Clean(it.Path)
		if err != nil || src == "/" {
			dto.Fail(c, 400, fmt.Sprintf("非法源路径 %s", it.Path))
			return
		}
		if in.Op == "move" && it.PolicyID == dp.ID {
			dto.Fail(c, 400, "同盘移动请直接使用移动接口")
			return
		}
		if in.Op == "copy" && it.PolicyID == dp.ID && (dstDir == src || strings.HasPrefix(dstDir+"/", src+"/")) {
			dto.Fail(c, 400, "不能将文件夹复制到其自身内部")
			return
		}
		if in.Op == "move" && rejectIfEditLocked(c, it.PolicyID, src) {
			return
		}
		sd, exists := drivers[it.PolicyID]
		sp := pols[it.PolicyID]
		if !exists {
			var ok2 bool
			sp, sd, ok2 = h.resolveByID(it.PolicyID, c)
			if !ok2 {
				return
			}
			if in.Op == "move" && sp.ReadOnly {
				dto.Fail(c, 403, "内置资源库为只读，不可移出")
				return
			}
			drivers[it.PolicyID], pols[it.PolicyID] = sd, sp
		}
		se, serr := sd.Stat(src)
		if serr != nil {
			dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
			return
		}
		sz, fc, serr := jobStats(sd, src)
		if serr != nil {
			dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
			return
		}
		items = append(items, jobItem{sd: sd, sp: sp, src: src, size: sz, files: fc, e: *se})
		totalBytes += sz
		totalFiles += fc
	}
	if in.Op == "copy" && !checkQuota(c, x, totalBytes) {
		return
	}
	if in.Op == "move" && dp.ReadOnly {
		dto.Fail(c, 403, "内置资源库为只读，不可写入")
		return
	}
	u := x.user
	now := time.Now()
	j := &fsJob{
		ID: newJobID(), UserID: u.ID, Op: in.Op, Status: "queued", Phase: "copying",
		DstPolicyID: dp.ID, DstPolicyName: dp.Name, DstDir: dstDir,
		ItemCount: len(items), TotalBytes: totalBytes, TotalFiles: totalFiles,
		CreatedAt: now, UpdatedAt: now, cancelCh: make(chan struct{}),
	}
	srcSeen := map[uint]bool{}
	for _, it := range items {
		j.Sources = append(j.Sources, fsJobSource{PolicyID: it.sp.ID, PolicyName: it.sp.Name, Path: it.src})
		if !srcSeen[it.sp.ID] {
			srcSeen[it.sp.ID] = true
			if j.SrcPolicyID == 0 {
				j.SrcPolicyID, j.SrcPolicyName = it.sp.ID, it.sp.Name
			} else {
				j.SrcPolicyName += " 等"
			}
		}
	}
	fsJobMgr.add(j)
	userID := u.ID
	username := u.Username
	overwrite := in.Overwrite
	firstSrc := j.Sources[0]
	srcLabel := "复制"
	if in.Op == "move" {
		srcLabel = "剪切"
	}
	oplog.Record(model.AuditLog{
		UserID: userID, Username: username, Category: "file", Action: "file." + in.Op + "_job",
		Detail:     fmt.Sprintf("%s %d 项 %s:%s → %s:%s", srcLabel, len(items), firstSrc.PolicyName, firstSrc.Path, dp.Name, dstDir),
		TargetType: "task", PolicyID: firstSrc.PolicyID, PolicyName: firstSrc.PolicyName, Path: firstSrc.Path,
		DestPolicyID: dp.ID, DestPolicyName: dp.Name, DestPath: dstDir, ItemCount: len(items),
		SizeBytes: totalBytes, Status: "running", TaskID: j.ID, TaskKind: "file-" + in.Op,
		Source: "web", IP: c.ClientIP(), Meta: fmt.Sprintf(`{"jobId":%q,"totalFiles":%d}`, j.ID, totalFiles),
	})
	go h.runFsJob(j, items, dd, dp, userID, username, overwrite)
	dto.OK(c, j.snapshot())
}

func rollbackTarget(dd fscore.Driver, vp string) {
	if vp != "" {
		_ = dd.Delete(vp)
	}
}

func (h *SiteHandler) runFsJob(j *fsJob, items []jobItem, dd fscore.Driver, dp *model.Policy, userID uint, username string, overwrite bool) {
	j.set(func(j *fsJob) { j.Status = "running"; j.Phase = "copying"; j.lastT = time.Now(); j.lastBytes = 0 })
	srcPolicyIDs := []uint{}
	seen := map[uint]bool{}
	for _, it := range items {
		if !seen[it.sp.ID] {
			seen[it.sp.ID] = true
			srcPolicyIDs = append(srcPolicyIDs, it.sp.ID)
		}
	}
	fail := func(err error) {
		msg := err.Error()
		status := "error"
		if errors.Is(err, errJobCancelled) || strings.Contains(msg, "任务已取消") {
			status, msg = "cancelled", "已取消"
		}
		j.set(func(j *fsJob) { j.Status = status; j.Error = msg; j.Speed = 0 })
		touchPolicyUsage(append(srcPolicyIDs, dp.ID)...)
		oplog.FinishTask(j.ID, status, msg, time.Since(j.CreatedAt).Milliseconds())
	}
	for idx := range items {
		it := items[idx]
		if err := j.checkCancel(); err != nil {
			fail(err)
			return
		}
		// 1) 目标目录中先写入临时名，避免半成品对用户可见
		tmpVP, _ := fscore.Join(j.DstDir, fmt.Sprintf(".cloudpan-op-%s-%d", j.ID, idx))
		if err := copyTracked(it.sd, dd, it.src, tmpVP, j); err != nil {
			rollbackTarget(dd, tmpVP)
			fail(err)
			return
		}
		if err := j.checkCancel(); err != nil {
			rollbackTarget(dd, tmpVP)
			fail(err)
			return
		}
		// 2) 生成最终名称；overwrite 时备份同名旧文件，删除失败可恢复
		finalVP, err := uniqueName(dd, j.DstDir, path.Base(it.src))
		if err != nil {
			rollbackTarget(dd, tmpVP)
			fail(err)
			return
		}
		replaced := false
		backupVP := ""
		var overwrittenOldSize int64
		if overwrite {
			origVP, _ := fscore.Join(j.DstDir, path.Base(it.src))
			if te, terr := dd.Stat(origVP); terr == nil && !te.IsDir {
				overwrittenOldSize = te.Size
				if md := fscore.MetaOf(dd); md != nil && !it.e.IsDir {
					// 新内核：零拷贝落位 + 事务内自动归档旧版本
					if perr := md.PromoteNode(tmpVP, origVP, userID); perr != nil {
						rollbackTarget(dd, tmpVP)
						fail(fmt.Errorf("落位失败 %s: %s", origVP, perr.Error()))
						return
					}
					finalVP = origVP
					replaced = true
				} else {
					bakName := fmt.Sprintf(".cloudpan-op-bak-%s-%d", j.ID, idx)
					backupVP, _ = fscore.Join(j.DstDir, bakName)
					if rerr := dd.Rename(origVP, bakName); rerr != nil {
						rollbackTarget(dd, tmpVP)
						fail(fmt.Errorf("备份同名文件失败 %s: %s", origVP, rerr.Error()))
						return
					}
					if rerr := dd.Rename(tmpVP, path.Base(origVP)); rerr != nil {
						_ = dd.Rename(backupVP, path.Base(origVP)) // 尽力恢复旧文件
						rollbackTarget(dd, tmpVP)
						fail(fmt.Errorf("落位失败 %s: %s", origVP, rerr.Error()))
						return
					}
					finalVP = origVP
					replaced = true
				}
			}
		}
		if !replaced {
			if err := dd.Rename(tmpVP, path.Base(finalVP)); err != nil {
				rollbackTarget(dd, tmpVP)
				fail(fmt.Errorf("落位失败 %s: %s", finalVP, err.Error()))
				return
			}
		}
		if j.Op == "copy" {
			addQuotaForPolicy(dp.ID, userID, it.size-overwrittenOldSize)
		} else if j.Op == "move" {
			if overwrittenOldSize > 0 {
				// 覆盖掉目标旧文件：总配额退旧文件大小；云盘分量另按源/目标策略等量转移。
				addQuota(userID, -overwrittenOldSize)
			}
			var cloudDelta int64
			if dp.Type != "local" {
				cloudDelta += it.size - overwrittenOldSize
			}
			if it.sp != nil && it.sp.Type != "local" {
				cloudDelta -= it.size
			}
			adjustCloudUsedOnly(userID, cloudDelta)
		}
		// 3) 剪切：永久删除源（进删除阶段；删除某个源过程中不打断）
		if j.Op == "move" {
			j.set(func(j *fsJob) { j.Phase = "deleting"; j.CurrentPath = it.src; j.Speed = 0 })
			if err := permanentDeleteSource(it.sd, it.sp, it.src); err != nil {
				rollbackTarget(dd, finalVP)
				if backupVP != "" {
					_ = dd.Rename(backupVP, path.Base(finalVP))
				}
				fail(err)
				return
			}
		}
		// 覆盖成功后删除备份旧文件（保留版本历史，不再占普通目录可见项）
		if backupVP != "" {
			rollbackTarget(dd, backupVP)
		}
		if err := j.checkCancel(); err != nil && idx < len(items)-1 {
			fail(err)
			return
		}
	}
	touchPolicyUsage(append(srcPolicyIDs, dp.ID)...)
	j.set(func(j *fsJob) {
		j.Status = "done"
		j.Phase = "done"
		j.Error = ""
		j.DoneBytes = j.TotalBytes
		if j.TotalBytes == 0 {
			j.DoneFiles = j.TotalFiles
		}
		j.CurrentPath = ""
		j.Speed = 0
	})
	oplog.FinishTask(j.ID, "success", "", time.Since(j.CreatedAt).Milliseconds())
	// 文件事件
	var actor *model.User
	if userID > 0 {
		actor = userOfID(userID)
	}
	for _, it := range items {
		ev := "file.copy"
		if j.Op == "move" {
			ev = "file.move"
		}
		emitFileEvent(actor, ev, dp.ID, j.DstDir+"/"+path.Base(it.src), path.Base(it.src), map[string]interface{}{"fromPolicy": it.sp.ID, "jobId": j.ID})
	}
}

// ListFsJobs 当前用户的文件复制/剪切任务（最新在前）
func (h *SiteHandler) ListFsJobs(c *gin.Context) {
	dto.OK(c, fsJobMgr.list(ctxOf(c).user.ID))
}

// GetFsJob 单个任务详情（用户隔离）
func (h *SiteHandler) GetFsJob(c *gin.Context) {
	j := fsJobMgr.get(c.Param("id"), ctxOf(c).user.ID)
	if j == nil {
		dto.Fail(c, 404, "任务不存在或已过期")
		return
	}
	dto.OK(c, j.snapshot())
}

// CancelFsJob 取消任务：复制阶段立即停止并清理临时文件；删除阶段在完成当前项后停止。
func (h *SiteHandler) CancelFsJob(c *gin.Context) {
	j := fsJobMgr.get(c.Param("id"), ctxOf(c).user.ID)
	if j == nil {
		dto.Fail(c, 404, "任务不存在或已过期")
		return
	}
	j.mu.Lock()
	finished := j.Status == "done" || j.Status == "error" || j.Status == "cancelled"
	j.mu.Unlock()
	if !finished {
		j.cancel()
	}
	dto.OK(c, j.snapshot())
}

// 保留 net/http 引用（部分构建标签下用于参数校验的扩展点）
var _ = http.StatusOK
