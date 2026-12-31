package fscore

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"

	"cloudpan/internal/authz"
	"cloudpan/internal/model"
)

// Service 文件服务：策略解析 + 驱动缓存 + 上传会话
type Service struct {
	TmpDir     string // 上传分片临时区
	RecycleDir string // 回收区根目录
	ThumbDir   string // 图片缩略图缓存区
	ZipTmp     string // zip 解压临时区（流式解压用，避免整包读入内存）
	mu         sync.Mutex
	drivers    map[string]*cachedDriver
	// chunkLocks 分片记账按会话加锁（sid → *sync.Mutex）。
	// 不能复用 mu：mu 同时守着驱动缓存，原先任一会话的分片记账会阻塞
	// 所有会话的 DriverFor/Invalidate，把上传变成全局串行。
	chunkLocks sync.Map
}

func NewService(tmpDir, recycleDir, thumbDir, zipTmp string) *Service {
	return &Service{TmpDir: tmpDir, RecycleDir: recycleDir, ThumbDir: thumbDir, ZipTmp: zipTmp, drivers: map[string]*cachedDriver{}}
}

// Invalidate 失效某策略的全部驱动缓存（含各用户的本地/云盘隔离实例）
func (s *Service) Invalidate(policyID uint) {
	s.mu.Lock()
	for k, cd := range s.drivers {
		if cd != nil && cd.policyID == policyID {
			delete(s.drivers, k)
		}
	}
	s.mu.Unlock()
}

// Resolve 校验用户可用性并返回策略与该用户视角的驱动（本地策略 = 用户隔离目录）
func (s *Service) Resolve(user *model.User, group *model.UserGroup, policyID uint) (*model.Policy, Driver, error) {
	var p model.Policy
	if err := model.DB.First(&p, policyID).Error; err != nil {
		return nil, nil, errors.New("存储策略不存在")
	}
	if p.Status == "disabled" {
		return nil, nil, errors.New("该存储已停用")
	}
	// 统一权限入口（默认拒绝）：管理员全通；普通用户必须由用户组显式授权该策略；
	// 游客只能访问本地临时空间。云盘驱动在 DriverFor 中另套个人目录沙箱。
	if user == nil || !authz.CanUsePolicy(user, &p) {
		if model.IsGuestUser(user) && p.Type != "local" {
			return nil, nil, errors.New("游客只能访问本地临时空间")
		}
		return nil, nil, errors.New("无权访问该存储")
	}
	_ = group
	d, err := s.DriverFor(&p, user)
	if err != nil {
		return nil, nil, err
	}
	return &p, d, nil
}

// ---- 本地对象存储内容秒传（同策略 Blob 池内跨用户命中） ----
// 文件身份 = 完整内容 SHA-256 + 精确字节数；只要该策略对象存储中存在活跃且被引用的
// 同内容 Blob，已登录且有写权限的用户可直接建自己的节点/引用，无需重复上传。
// 命中不暴露原文件属主或路径；每个用户仍独立计逻辑配额。

func LocalHashReady(p *model.Policy, hash string, size int64) bool {
	if p == nil || p.Type != "local" || size < 0 || !ValidateBlobHash(hash) {
		return false
	}
	var obj model.BlobObject
	if err := model.DB.Where("policy_id = ? AND hash = ?", p.ID, hash).First(&obj).Error; err != nil {
		return false
	}
	if obj.Size != size || obj.State != "active" || obj.RefCount <= 0 {
		return false
	}
	return BlobExists(p.RootPath, hash, size)
}

// LocalHashOwned 保留旧名字兼容测试/调用：现在语义是“本地策略 Blob 池可秒传”。
func LocalHashOwned(p *model.Policy, _ uint, hash string, size int64) bool {
	return LocalHashReady(p, hash, size)
}

// ---- 分块上传（断点续传） ----

func (s *Service) chunkPath(sid string, idx int) string {
	return filepath.Join(s.TmpDir, sid, fmt.Sprintf("%06d.part", idx))
}

func (s *Service) InitUpload(uid, ownerID uint, policyID uint, parent, name string, size int64, chunkSize int64, hash string) (*model.UploadSession, []int, bool, error) {
	if chunkSize <= 0 {
		chunkSize = 8 << 20
	}
	total := int((size + chunkSize - 1) / chunkSize)
	if total < 1 {
		total = 1
	}
	// 秒传判定：本地对象存储同一策略池内按完整内容 SHA-256 + 大小全局命中（跨用户可复用）。
	// 调用方已校验登录/写权限；匿名收集入口传空 hash，不会进入此分支。
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash != "" && size >= 0 && ValidateBlobHash(hash) {
		var pol model.Policy
		if model.DB.First(&pol, policyID).Error == nil && LocalHashReady(&pol, hash, size) {
			return nil, nil, true, nil
		}
	}
	// 续传：同用户同策略同目录同名同大小的活跃会话。
	// 必须带上 owner_id：同一个 (用户, 策略, 路径, 文件名) 既可能是「传到自己盘」，
	// 也可能是「传到共享创建者的盘」（路径是对方的命名空间），两者不能互相认领对方的会话。
	var old model.UploadSession
	q := model.DB.Where("user_id=? AND owner_id=? AND policy_id=? AND parent_path=? AND name=? AND size=? AND status=?",
		uid, ownerID, policyID, parent, name, size, "uploading")
	if hash != "" {
		q = q.Where("hash=?", hash)
	}
	if err := q.First(&old).Error; err == nil {
		return &old, old.ReceivedList(), false, nil
	}
	sid := genID()
	_ = os.MkdirAll(filepath.Join(s.TmpDir, sid), 0o755)
	rc, _ := json.Marshal([]int{})
	sess := &model.UploadSession{ID: sid, UserID: uid, OwnerID: ownerID, PolicyID: policyID, ParentPath: parent, Name: name,
		Size: size, ChunkSize: chunkSize, TotalChunks: total, Hash: hash, Received: string(rc), Status: "uploading"}
	if err := model.DB.Create(sess).Error; err != nil {
		return nil, nil, false, err
	}
	return sess, []int{}, false, nil
}

// SaveChunk 写入单个分片并记账。返回当前已收分片数。
// 记账（received）读/写失败时返回错误——分片数据本身已落盘，
// 客户端重试同一分片是安全的（os.Create 覆盖写），重试后记账重新执行。
func (s *Service) SaveChunk(sid string, idx int, r io.Reader) (int, error) {
	var sess model.UploadSession
	if err := model.DB.First(&sess, "id = ?", sid).Error; err != nil || sess.Status != "uploading" {
		return 0, errors.New("上传会话不存在或已结束")
	}
	if idx < 0 || idx >= sess.TotalChunks {
		return 0, errors.New("分片序号非法")
	}
	_ = os.MkdirAll(filepath.Join(s.TmpDir, sid), 0o755)
	f, err := os.Create(s.chunkPath(sid, idx))
	if err != nil {
		return 0, err
	}
	// 限制读取上限（声明分片大小 + 4KB 容差）：超限请求提前截断，避免恶意大分片占满临时盘
	n, err := io.Copy(f, io.LimitReader(r, sess.ChunkSize+4096))
	closeErr := f.Close()
	if err != nil {
		return 0, err
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if n > sess.ChunkSize+1024 {
		_ = os.Remove(s.chunkPath(sid, idx))
		return 0, errors.New("分片过大")
	}
	lock := s.chunkLock(sid)
	lock.Lock()
	defer lock.Unlock()
	// 锁内重新读取最新 Received，避免并发上传同会话多个分片时基于过期值互相覆盖、丢失已上传分片记录
	var fresh model.UploadSession
	if err := model.DB.Select("received").First(&fresh, "id = ?", sid).Error; err != nil {
		return 0, fmt.Errorf("读取上传会话记录失败: %w", err)
	}
	received := fresh.ReceivedList()
	found := false
	for _, v := range received {
		if v == idx {
			found = true
			break
		}
	}
	if !found {
		received = append(received, idx)
	}
	sort.Ints(received)
	rc, _ := json.Marshal(received)
	if err := model.DB.Model(&model.UploadSession{}).Where("id = ?", sid).
		Updates(map[string]interface{}{"received": string(rc), "updated_at": time.Now()}).Error; err != nil {
		return 0, fmt.Errorf("更新上传进度失败: %w", err)
	}
	return len(received), nil
}

// chunkLock 取（或新建）某会话的分片记账锁
func (s *Service) chunkLock(sid string) *sync.Mutex {
	v, _ := s.chunkLocks.LoadOrStore(sid, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// releaseChunkLock 会话进入终态后释放锁条目，避免 sync.Map 随会话数无限增长
func (s *Service) releaseChunkLock(sid string) { s.chunkLocks.Delete(sid) }

// CompleteUpload 合并分片为临时文件并校验 size/SHA-256，然后统一提交到目标驱动。
// 本地元数据盘走 CommitFile：临时文件直接成为不可变 Blob，元数据事务更新节点/版本/引用，
// 不再对用户物理目录做任何原地覆盖；其他驱动退回流式 CreateFile。
func (s *Service) CompleteUpload(d Driver, sess *model.UploadSession) (*Entry, error) {
	received := sess.ReceivedList()
	if len(received) != sess.TotalChunks {
		return nil, fmt.Errorf("分片不完整: %d/%d", len(received), sess.TotalChunks)
	}
	targetVP, err := Join(sess.ParentPath, sess.Name)
	if err != nil {
		return nil, err
	}
	tmpDir := s.TmpDir
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	tmpOut := filepath.Join(tmpDir, sess.ID+".assembling")
	out, err := os.Create(tmpOut)
	if err != nil {
		return nil, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpOut)
		}
	}()
	hasher := sha256.New()
	writer := io.MultiWriter(out, hasher)
	var written int64
	for _, idx := range received {
		f, err := os.Open(s.chunkPath(sess.ID, idx))
		if err != nil {
			_ = out.Close()
			return nil, err
		}
		n, err := io.Copy(writer, f)
		_ = f.Close()
		if err != nil {
			_ = out.Close()
			return nil, err
		}
		written += n
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	if written != sess.Size {
		return nil, fmt.Errorf("大小校验失败: 期望 %d 实际 %d", sess.Size, written)
	}
	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if sess.Hash != "" && sess.Hash != actualHash {
		return nil, errors.New("SHA-256 校验失败，文件已损坏")
	}
	var entry *Entry
	if md := MetaOf(d); md != nil {
		if err := md.CommitFile(targetVP, tmpOut, actualHash, written, sess.UserID); err != nil {
			return nil, err
		}
		cleanupTmp = false // CommitFile 已消费临时文件
		if e, serr := md.Stat(targetVP); serr == nil {
			entry = e
		}
	} else {
		f, err := os.Open(tmpOut)
		if err != nil {
			return nil, err
		}
		cerr := d.CreateFile(targetVP, f)
		_ = f.Close()
		if cerr != nil {
			return nil, cerr
		}
		if e, serr := d.Stat(targetVP); serr == nil {
			entry = e
		}
	}
	if entry == nil {
		entry = &Entry{Name: sess.Name, IsDir: false, Size: written, ModTime: time.Now().UnixMilli(), Ext: extOf(sess.Name)}
	}
	model.DB.Model(sess).UpdateColumn("status", "completed")
	_ = os.RemoveAll(filepath.Join(s.TmpDir, sess.ID))
	s.releaseChunkLock(sess.ID)
	return entry, nil
}

func (s *Service) AbortUpload(sid string, uid uint) error {
	var sess model.UploadSession
	if err := model.DB.First(&sess, "id = ?", sid).Error; err != nil {
		return errors.New("会话不存在")
	}
	if sess.UserID != uid {
		return errors.New("无权操作")
	}
	model.DB.Model(&sess).UpdateColumn("status", "aborted")
	_ = os.RemoveAll(filepath.Join(s.TmpDir, sess.ID))
	s.releaseChunkLock(sess.ID) // 会话已终态，回收分片记账锁条目
	// 顺带清理中断合并可能残留的 .assembling（尽力而为，不阻塞取消）
	s.removeAssembling(&sess, uid)
	return nil
}

// removeAssembling 删除会话在临时目录残留的合并临时文件。
func (s *Service) removeAssembling(sess *model.UploadSession, uid uint) {
	if sess == nil || sess.ID == "" {
		return
	}
	_ = os.Remove(filepath.Join(s.TmpDir, sess.ID+".assembling"))
}

// ---- zip 打包（递归目录，写到临时文件） ----

type ZipItem struct {
	Path string `json:"path"`
	// Name 条目名覆盖（缺省 = Path 去前导斜杠）。同一父目录下的多个文件压缩时
	// 用纯文件名，避免 zip 里出现整条相对路径（解压后嵌套一层目录）
	Name string `json:"name,omitempty"`
}

// ZipFileProgress 压缩进度回调：done/total 为已处理/总文件数；返回 error 可中止（如任务取消）
type ZipFileProgress func(done, total int64) error

// ZipEntryProgress 解压进度回调（同上，int 版）
type ZipEntryProgress func(done, total int) error

// countZipFiles 统计路径下的普通文件数（进度分母用）
func countZipFiles(d Driver, vp string, depth int) (int64, error) {
	if depth > 12 {
		return 0, errors.New("目录层级过深")
	}
	e, err := d.Stat(vp)
	if err != nil {
		return 0, err
	}
	if !e.IsDir {
		return 1, nil
	}
	children, err := d.List(vp)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, ch := range children {
		childVP, err := Join(vp, ch.Name)
		if err != nil {
			continue
		}
		m, err := countZipFiles(d, childVP, depth+1)
		if err != nil {
			return 0, err
		}
		n += m
	}
	return n, nil
}

// ZipOptions 控制压缩包条目的写入方式。
type ZipOptions struct {
	// LegacyChineseNames 面向中文 Windows 资源管理器自带解压器：其 zipfldr 对
	// ZIP 原始文件名字节数有 260 字节上限；长中文路径用 UTF-8（每字 3 字节）会
	// 超限并使整个压缩包被判定为损坏。此时改用 GBK（CP936）写入原始名，
	// 中文 Windows 的 ANSI 代码页会按 GBK 正确还原。不要附加 0x7075 Unicode Path
	// 扩展字段：实测 Windows 自带解压器会因此跳过该长路径条目不落盘。
	LegacyChineseNames bool
}

// zipEntry 是打包前收集到的一个归档条目（目录和文件）。
type zipEntry struct {
	vp      string
	arcName string
	isDir   bool
	mod     time.Time
}

// collectZipEntries 递归收集待打包条目并返回普通文件总数（进度分母）。
func collectZipEntries(d Driver, items []ZipItem) ([]zipEntry, int64, error) {
	var out []zipEntry
	var total int64
	var walk func(vp, arcName string, depth int) error
	walk = func(vp, arcName string, depth int) error {
		if depth > 12 {
			return errors.New("目录层级过深")
		}
		e, err := d.Stat(vp)
		if err != nil {
			return err
		}
		mod := zipModTime(e.ModTime)
		if !e.IsDir {
			total++
			out = append(out, zipEntry{vp: vp, arcName: arcName, mod: mod})
			return nil
		}
		if arcName != "" {
			out = append(out, zipEntry{vp: vp, arcName: arcName, isDir: true, mod: mod})
		}
		children, err := d.List(vp)
		if err != nil {
			return err
		}
		for _, ch := range children {
			childVP, err := Join(vp, ch.Name)
			if err != nil {
				continue
			}
			childArc := ch.Name
			if arcName != "" {
				childArc = arcName + "/" + ch.Name
			}
			if err := walk(childVP, childArc, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, item := range items {
		// 条目名不能带前导斜杠（否则违反 zip 规范，且会被我们自己的安全校验拒绝）
		base := item.Name
		if base == "" {
			base = strings.TrimPrefix(strings.TrimRight(item.Path, "/"), "/")
		}
		if err := walk(item.Path, base, 0); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

func (s *Service) BuildZip(d Driver, items []ZipItem, outPath string, onFile ZipFileProgress) (int64, error) {
	return s.BuildZipWithOptions(d, items, outPath, onFile, ZipOptions{})
}

func (s *Service) BuildZipWithOptions(d Driver, items []ZipItem, outPath string, onFile ZipFileProgress, opts ZipOptions) (int64, error) {
	entries, total, err := collectZipEntries(d, items)
	if err != nil {
		return 0, err
	}
	namer := zipNamer{}
	if opts.LegacyChineseNames {
		gbk := simplifiedchinese.GBK.NewEncoder()
		allOK := true
		for _, ent := range entries {
			if ent.arcName == "" {
				continue
			}
			name := ent.arcName
			if ent.isDir && !strings.HasSuffix(name, "/") {
				name += "/"
			}
			if _, err := gbk.Bytes([]byte(name)); err != nil {
				allOK = false
				break
			}
		}
		if allOK {
			namer.gbk = gbk
		}
	}
	var done int64
	var lastErr error
	report := func() error {
		if lastErr != nil {
			return lastErr
		}
		done++
		if onFile != nil {
			lastErr = onFile(done, total)
		}
		return lastErr
	}
	out, err := os.Create(outPath)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	for _, ent := range entries {
		if ent.arcName == "" {
			continue
		}
		if ent.isDir {
			if err := zipWriteDir(zw, namer, ent.arcName, ent.mod); err != nil {
				zw.Close()
				return 0, err
			}
			continue
		}
		if err := report(); err != nil {
			zw.Close()
			return 0, err
		}
		rc, err := d.Open(ent.vp)
		if err != nil {
			zw.Close()
			return 0, err
		}
		hdr, err := namer.header(ent.arcName, zip.Deflate, ent.mod)
		if err != nil {
			rc.Close()
			zw.Close()
			return 0, err
		}
		hdr.SetMode(0o644)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			rc.Close()
			zw.Close()
			return 0, err
		}
		_, err = io.Copy(w, rc.(io.Reader))
		rc.Close()
		if err != nil {
			zw.Close()
			return 0, err
		}
	}
	if err := zw.Close(); err != nil {
		return 0, err
	}
	fi, _ := out.Stat()
	if fi == nil {
		return 0, nil
	}
	return fi.Size(), nil
}

// zipModTime 返回 ZIP 条目可用的修改时间。
// 不能把零值 time.Time 直接写给 archive/zip：其 DOS 日期会写成 month=0/day=0
// （1980-00-00），部分解压器会直接判定压缩包损坏。非法/超范围时间回退为当前时间。
func zipModTime(ms int64) time.Time {
	t := time.UnixMilli(ms)
	if ms <= 0 || t.Year() < 1980 || t.Year() > 2107 {
		return time.Now()
	}
	return t
}

// zipNamer 为 ZIP 条目生成原始文件名。gbk 非空时用 GBK（CP936）写入原始名，
// 以兼容中文 Windows 自带解压器的 260 字节路径长度上限。
type zipNamer struct {
	gbk *encoding.Encoder
}

func (n zipNamer) header(name string, method uint16, mod time.Time) (*zip.FileHeader, error) {
	hdr := &zip.FileHeader{Method: method, Modified: mod}
	if n.gbk != nil {
		raw, err := n.gbk.Bytes([]byte(name))
		if err != nil {
			return nil, err
		}
		hdr.Name = string(raw)
		hdr.NonUTF8 = true
	} else {
		hdr.Name = name
	}
	return hdr, nil
}

// zipWriteDir 写入显式目录条目（含空目录），并带上合法的修改时间与目录权限。
func zipWriteDir(zw *zip.Writer, namer zipNamer, name string, mod time.Time) error {
	name = strings.TrimSuffix(name, "/") + "/"
	if name == "/" {
		return nil
	}
	hdr, err := namer.header(name, zip.Store, mod)
	if err != nil {
		return err
	}
	hdr.SetMode(fs.ModeDir | 0o755)
	_, err = zw.CreateHeader(hdr)
	return err
}

// ---- 搜索 / 属性 ----

func (s *Service) Search(d Driver, root, keyword string, limit int) []Entry {
	var out []Entry
	kw := strings.ToLower(keyword)
	var walk func(vp string, depth int)
	walk = func(vp string, depth int) {
		if len(out) >= limit || depth > 8 {
			return
		}
		items, err := d.List(vp)
		if err != nil {
			return
		}
		for _, it := range items {
			if it.Name == CloudTrashDirName || it.Name == CloudVersionDirName {
				continue
			}
			if len(out) >= limit {
				return
			}
			if strings.Contains(strings.ToLower(it.Name), kw) {
				child, jerr := Join(vp, it.Name)
				if jerr == nil {
					it.Path = child
					out = append(out, it)
				}
			}
			if it.IsDir {
				child, err := Join(vp, it.Name)
				if err == nil {
					walk(child, depth+1)
				}
			}
		}
	}
	walk(root, 0)
	return out
}

type Properties struct {
	Count    int64 `json:"count"`
	DirCount int64 `json:"dirCount"`
	Size     int64 `json:"size"`
}

func (s *Service) Properties(d Driver, vp string) (*Properties, error) {
	e, err := d.Stat(vp)
	if err != nil {
		return nil, err
	}
	p := &Properties{}
	if !e.IsDir {
		p.Count, p.Size = 1, e.Size
		return p, nil
	}
	var walk func(vp string, depth int)
	walk = func(vp string, depth int) {
		if depth > 10 {
			return
		}
		items, err := d.List(vp)
		if err != nil {
			return
		}
		for _, it := range items {
			if it.Name == CloudTrashDirName || it.Name == CloudVersionDirName {
				continue
			}
			if it.IsDir {
				p.DirCount++
				child, err := Join(vp, it.Name)
				if err == nil {
					walk(child, depth+1)
				}
			} else {
				p.Count++
				p.Size += it.Size
			}
		}
	}
	walk(vp, 0)
	return p, nil
}

// ---- zip 解压 ----

// ExtractZip 将 zip 文件解压到其所在目录下（以 zip 名命名的子目录）。
// 流式实现：先落盘到临时区再解析目录表，zip 本身不整体读入内存（大 zip 不会 OOM）。
// 返回解压写入的总字节数（未压缩大小，供配额记账）；precheck 在写任何文件前
// 以该总数做配额预检（返回 error 则整体中止、不落盘）。
// 解压资源硬上限：防 zip-bomb 类恶意归档拖爆磁盘/CPU（配额预检是业务约束，这里是安全兜底）
const (
	extractInputCap   = int64(20) << 30 // 压缩文件本身 ≤ 20GB
	extractTotalCap   = int64(20) << 30 // 解压产物总量 ≤ 20GB
	extractMaxEntries = 100000          // 条目数 ≤ 10 万
)

// copyArchiveInput 把归档完整复制到临时区，超过硬上限即中止
func copyArchiveInput(rc io.Reader, tmp *os.File) error {
	n, err := io.Copy(tmp, io.LimitReader(rc, extractInputCap+1))
	if err != nil {
		return err
	}
	if n > extractInputCap {
		return errors.New("归档文件过大（超过 20GB），已拒绝解压")
	}
	return nil
}

// exactSizeReader 限制读取不超过声明的未压缩大小，并探测是否存在多余字节。
// 用于防止归档头伪造小尺寸绕过配额预检/20GB 硬上限。
type exactSizeReader struct {
	r    io.Reader
	left int64
	done bool
}

var errArchiveSizeMismatch = errors.New("归档条目实际大小与声明不符")

func (e *exactSizeReader) Read(p []byte) (int, error) {
	if e.left > 0 {
		if int64(len(p)) > e.left {
			p = p[:e.left]
		}
		n, err := e.r.Read(p)
		e.left -= int64(n)
		if err == io.EOF && e.left > 0 {
			return n, io.ErrUnexpectedEOF
		}
		return n, err
	}
	if e.done {
		return 0, io.EOF
	}
	var probe [1]byte
	n, err := e.r.Read(probe[:])
	if n > 0 {
		return 0, errArchiveSizeMismatch
	}
	if err == nil {
		return 0, nil
	}
	e.done = true
	if err == io.EOF {
		return 0, io.EOF
	}
	return 0, err
}

// ExtractZip 解压 zip。参数：
//   - encodingName 文件名编码（GBK 等，见 ZipEncodings；空 = 不转码）
//   - mask 只解压指定条目：尾 "/" = 目录子树（保留层级）；否则 = 单文件平铺到目标目录
//   - dst 目标根目录（空 = 归档同目录下的同名文件夹，原有行为）
//
// 返回解压写入的总字节数（未压缩大小，供配额记账）；precheck 在写任何文件前
// 以该总数做配额预检（返回 error 则整体中止、不落盘）。
func (s *Service) ExtractZip(d Driver, zipVP, encodingName, mask, dst string, onFile ZipEntryProgress, precheck func(totalUncompressed int64) error) (int64, error) {
	var enc encoding.Encoding
	if encodingName != "" {
		var ok bool
		enc, ok = ZipEncodings[strings.ToLower(encodingName)]
		if !ok {
			return 0, fmt.Errorf("不支持的文件名编码 %s", encodingName)
		}
	}
	rc, err := d.Open(zipVP)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	if err := os.MkdirAll(s.ZipTmp, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(s.ZipTmp, "extract-*.zip")
	if err != nil {
		return 0, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := copyArchiveInput(rc, tmp); err != nil {
		tmp.Close()
		return 0, err
	}
	tmp.Close()
	zf, err := os.Open(tmpPath)
	if err != nil {
		return 0, err
	}
	defer zf.Close()
	fi, _ := zf.Stat()
	zr, err := zip.NewReader(zf, fi.Size())
	if err != nil {
		return 0, errors.New("不是有效的 zip 文件")
	}
	if len(zr.File) > extractMaxEntries {
		return 0, errors.New("归档条目数超过 10 万，已拒绝解压")
	}
	rootVP := dst
	if rootVP == "" {
		rootVP, err = resolveExtractRoot(d, zipVP)
		if err != nil {
			return 0, err
		}
	}
	flatMask := ""
	if mask != "" && !strings.HasSuffix(mask, "/") {
		flatMask = mask
	}
	// zip 内路径安全校验：逐段拒绝 .. 与绝对路径（允许 "a..b.txt" 这类合法文件名）
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\x00\\") {
			return 0, errors.New("zip 内包含非法路径")
		}
		for _, seg := range strings.Split(name, "/") {
			if seg == ".." {
				return 0, errors.New("zip 内包含非法路径")
			}
		}
		if f.Flags&0x1 != 0 { // 通用标志位 bit0 = 条目加密（Go 标准库无法解密，整体拒绝）
			return 0, errors.New("加密 zip 暂不支持在线解压")
		}
	}
	// 进度分母 = 实际要解压的非目录条目数；同时累计未压缩总字节（配额预检 + 记账）
	totalFiles := 0
	var totalUncompressed int64
	for _, f := range zr.File {
		isDir := strings.HasSuffix(f.Name, "/") || f.FileInfo().IsDir()
		if isDir {
			continue
		}
		name := decodeZipName(normalizeArchiveName(f.Name), f.NonUTF8, enc)
		if flatMask != "" {
			if name != flatMask {
				continue
			}
		} else if !matchMask(name, mask) {
			continue
		}
		totalFiles++
		if f.UncompressedSize64 > uint64(extractTotalCap) || totalUncompressed > extractTotalCap-int64(f.UncompressedSize64) {
			return 0, fmt.Errorf("解压后总大小超过 20GB 上限，已拒绝")
		}
		totalUncompressed += int64(f.UncompressedSize64)
	}
	if mask != "" && totalFiles == 0 {
		return 0, errors.New("归档中未找到指定条目")
	}
	if totalUncompressed > extractTotalCap {
		return 0, fmt.Errorf("解压后总大小 %dMB 超过 20GB 上限，已拒绝", totalUncompressed>>20)
	}
	if precheck != nil && totalUncompressed > 0 {
		if err := precheck(totalUncompressed); err != nil {
			return 0, err
		}
	}
	_ = d.Mkdir(rootVP)
	doneFiles := 0
	for _, f := range zr.File {
		isDir := strings.HasSuffix(f.Name, "/") || f.FileInfo().IsDir()
		name := decodeZipName(normalizeArchiveName(f.Name), f.NonUTF8, enc)
		if name == "" {
			continue
		}
		// 嵌套路径不能用 Join（它拒绝含 / 的名称），直接拼接后 Clean 校验
		var vp string
		if flatMask != "" {
			// 单文件平铺：目录条目跳过，目标文件直接落目标目录
			if isDir || name != flatMask {
				continue
			}
			vp, err = Clean(rootVP + "/" + path.Base(flatMask))
		} else {
			if !matchMask(name, mask) {
				continue
			}
			vp, err = Clean(rootVP + "/" + name)
		}
		if err != nil {
			continue
		}
		if isDir {
			_ = d.Mkdir(vp)
			continue
		}
		fr, err := f.Open()
		if err != nil {
			continue
		}
		// 按中央目录声明的未压缩大小精确读取：实际流比声明更长（伪造大小绕过配额/炸弹）
		// 或更短（截断包）都会返回错误，不会把超量内容写进目标存储。
		err = d.CreateFile(vp, &exactSizeReader{r: fr, left: int64(f.UncompressedSize64)})
		fr.Close()
		if err != nil {
			return 0, err
		}
		doneFiles++
		if onFile != nil {
			if cerr := onFile(doneFiles, totalFiles); cerr != nil {
				return 0, cerr
			}
		}
	}
	return totalUncompressed, nil
}

// ---- tar / tar.gz / tar.bz2（纯 Go 标准库，无外部依赖）----

// BuildTar 打包为 tar（compression: "" 纯 tar / "gzip" / "bzip2"），返回归档文件字节数
func (s *Service) BuildTar(d Driver, items []ZipItem, outPath string, compression string, onFile ZipFileProgress) (int64, error) {
	var total int64
	for _, item := range items {
		n, err := countZipFiles(d, item.Path, 0)
		if err != nil {
			return 0, err
		}
		total += n
	}
	var done int64
	var lastErr error
	report := func() error {
		if lastErr != nil {
			return lastErr
		}
		done++
		if onFile != nil {
			lastErr = onFile(done, total)
		}
		return lastErr
	}
	out, err := os.Create(outPath)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	// 注：Go 标准库只有 bzip2 解压没有压缩——tar.bz2 只能解不能打（调用方已拦截）
	var w io.WriteCloser = out
	if compression == "gzip" {
		w = gzip.NewWriter(out)
	}
	tw := tar.NewWriter(w)
	for _, item := range items {
		base := item.Name
		if base == "" {
			base = strings.TrimPrefix(strings.TrimRight(item.Path, "/"), "/")
		}
		if err := tarWalk(d, tw, item.Path, base, 0, report); err != nil {
			tw.Close()
			w.Close()
			return 0, err
		}
	}
	if err := tw.Close(); err != nil {
		w.Close()
		return 0, err
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	// 纯 tar 时 w 就是 out（已被 Close），必须用 os.Stat 按路径取大小——
	// 对已关闭的 *os.File 调 Stat 会失败并返回 0，导致配额漏记账
	fi, err := os.Stat(outPath)
	if err != nil || fi == nil {
		return 0, nil
	}
	return fi.Size(), nil
}

func tarWalk(d Driver, tw *tar.Writer, vp, arcName string, depth int, onFile func() error) error {
	if depth > 12 {
		return errors.New("目录层级过深")
	}
	e, err := d.Stat(vp)
	if err != nil {
		return err
	}
	mtime := time.UnixMilli(e.ModTime)
	if !e.IsDir {
		if err := onFile(); err != nil {
			return err
		}
		rc, err := d.Open(vp)
		if err != nil {
			return err
		}
		defer rc.Close()
		hdr := &tar.Header{Name: arcName, Mode: 0o644, Size: e.Size, ModTime: mtime}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = io.Copy(tw, rc.(io.Reader))
		return err
	}
	hdr := &tar.Header{Name: arcName + "/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: mtime}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	children, err := d.List(vp)
	if err != nil {
		return err
	}
	for _, ch := range children {
		childVP, err := Join(vp, ch.Name)
		if err != nil {
			continue
		}
		childArc := ch.Name
		if arcName != "" {
			childArc = arcName + "/" + ch.Name
		}
		if err := tarWalk(d, tw, childVP, childArc, depth+1, onFile); err != nil {
			return err
		}
	}
	return nil
}

// tarCheckPath tar 条目路径安全校验（与 zip 一致：拒绝绝对路径 / .. 段 / NUL / 反斜杠）
func tarCheckPath(name string) error {
	if strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\x00\\") {
		return errors.New("归档内包含非法路径")
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return errors.New("归档内包含非法路径")
		}
	}
	return nil
}

// ExtractTar 解压 tar/tar.gz/tar.bz2 到 zipVP 同目录下同名文件夹；返回写入总字节数。
// tar 无中央目录，无法预先得知总大小，故不做 precheck（记账在解压完成后）。
// ExtractTar 解压 tar 族（plain/gzip/bzip2/xz）。
// mask：尾 "/" = 目录子树（保留层级）；否则 = 单文件平铺到目标目录。
// dst：目标根目录（空 = 归档同目录下的同名文件夹，原有行为）。
// tar 无中央目录，无法预先得知总大小，故不做 precheck（记账在解压完成后）。
func (s *Service) ExtractTar(d Driver, arcVP, mask, dst string, onFile ZipEntryProgress, precheck func(total int64) error) (int64, error) {
	rc, err := d.Open(arcVP)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	if err := os.MkdirAll(s.ZipTmp, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(s.ZipTmp, "extract-*.tar")
	if err != nil {
		return 0, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := copyArchiveInput(rc, tmp); err != nil {
		tmp.Close()
		return 0, err
	}
	tmp.Close()
	rootVP := dst
	if rootVP == "" {
		rootVP, err = resolveExtractRoot(d, arcVP)
		if err != nil {
			return 0, err
		}
	}
	flatMask := ""
	if mask != "" && !strings.HasSuffix(mask, "/") {
		flatMask = mask
	}
	resolveTarget := func(name string, typ byte) (string, bool) {
		if flatMask != "" {
			if typ != tar.TypeReg || name != flatMask {
				return "", false
			}
			vp, cerr := Clean(rootVP + "/" + path.Base(flatMask))
			if cerr != nil {
				return "", false
			}
			return vp, true
		}
		if !matchMask(name, mask) {
			return "", false
		}
		vp, cerr := Clean(rootVP + "/" + name)
		if cerr != nil {
			return "", false
		}
		return vp, true
	}

	// 第一遍只扫描 tar 头累计选中条目的总大小与条目数：tar 无中央目录，
	// 必须在写任何目标文件前完成 20GB 硬上限与用户配额预检（超限整体中止、不落盘）。
	scan, err := os.Open(tmpPath)
	if err != nil {
		return 0, err
	}
	tr, _, err := openTarReader(scan)
	if err != nil {
		scan.Close()
		return 0, errors.New("不是有效的 tar 文件")
	}
	var total int64
	n := 0
	matched := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			scan.Close()
			return 0, err
		}
		name := normalizeArchiveName(hdr.Name)
		if name == "" {
			continue
		}
		if err := tarCheckPath(name); err != nil {
			scan.Close()
			return 0, err
		}
		if _, ok := resolveTarget(name, hdr.Typeflag); !ok {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			matched = true
		case tar.TypeReg:
			if n >= extractMaxEntries {
				scan.Close()
				return 0, errors.New("归档条目数超过 10 万，已拒绝解压")
			}
			if hdr.Size < 0 || hdr.Size > extractTotalCap || total > extractTotalCap-hdr.Size {
				scan.Close()
				return 0, fmt.Errorf("解压后总大小超过 20GB 上限，已拒绝")
			}
			total += hdr.Size
			n++
			matched = true
		}
	}
	scan.Close()
	if mask != "" && !matched {
		return 0, errors.New("归档中未找到指定条目")
	}
	if precheck != nil && total > 0 {
		if err := precheck(total); err != nil {
			return 0, err
		}
	}

	// 第二遍正式解压写入
	zf, err := os.Open(tmpPath)
	if err != nil {
		return 0, err
	}
	defer zf.Close()
	tr, _, err = openTarReader(zf)
	if err != nil {
		return 0, errors.New("不是有效的 tar 文件")
	}
	_ = d.Mkdir(rootVP)
	var written int64
	n = 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
		name := normalizeArchiveName(hdr.Name)
		if name == "" {
			continue
		}
		if err := tarCheckPath(name); err != nil {
			return 0, err
		}
		vp, ok := resolveTarget(name, hdr.Typeflag)
		if !ok {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			_ = d.Mkdir(vp)
		case tar.TypeReg:
			if n >= extractMaxEntries {
				return 0, errors.New("归档条目数超过 10 万，已拒绝解压")
			}
			if hdr.Size < 0 || hdr.Size > extractTotalCap || written > extractTotalCap-hdr.Size {
				return 0, fmt.Errorf("解压后总大小超过 20GB 上限，已拒绝")
			}
			if err := d.CreateFile(vp, io.LimitReader(tr, hdr.Size)); err != nil {
				return 0, err
			}
			written += hdr.Size
			n++
			if onFile != nil {
				// 总数未知：done 递增、total 传 0（前端进度按「处理中」显示）
				if cerr := onFile(n, 0); cerr != nil {
					return 0, cerr
				}
			}
		default:
			// 符号链接/硬链接/设备等一律跳过（避免链接逃逸与设备文件风险）
			continue
		}
	}
	return written, nil
}

// ---- 工具 ----

// ensureFileTarget 确保 physTarget 位置可写入文件：
// 目标不存在或为普通文件 → 放行（rename/create 会覆盖）；
// 目标为已存在的目录 → 空目录删除后放行，非空目录报错（Windows 下用文件覆盖
// 目录会报 ERROR_DIR_NOT_FOUND 267"找不到请求的文件或目录"，这里给出明确提示）
func ensureFileTarget(phys string) error {
	fi, err := os.Stat(phys)
	if err != nil {
		return nil
	}
	if !fi.IsDir() {
		return nil
	}
	entries, _ := os.ReadDir(phys)
	if len(entries) == 0 {
		return os.Remove(phys)
	}
	return fmt.Errorf("已存在同名目录，无法用文件覆盖（请先删除该目录或改名上传）")
}

// PhysicalOf 取本地驱动下虚拟路径的物理路径（仅本地策略）。
// 管理员本地盘视图（AdminLocalDriver）按其路由规则落到具体物理根，
// 否则管理员在用户目录内的删除/移动/恢复全部会误报"非本地存储"。
func PhysicalOf(d Driver, vp string) (string, error) {
	switch ld := d.(type) {
	case *LocalDriver:
		return ld.Physical(vp)
	case *AdminLocalDriver:
		return ld.route(vp).Physical(vp)
	default:
		return "", errors.New("非本地存储")
	}
}

// LocalRoot 取本地存储按 vp 路由到的底层本地驱动（版本迁移/归档等需要具体物理根）。
// 非本地存储返回 nil；管理员视图下不同路径可能路由到不同物理根，跨根操作由调用方判等。
func LocalRoot(d Driver, vp string) *LocalDriver {
	switch ld := d.(type) {
	case *LocalDriver:
		return ld
	case *AdminLocalDriver:
		return ld.RouteFor(vp)
	default:
		return nil
	}
}

func extOf(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return strings.ToLower(name[i+1:])
	}
	return ""
}

func genID() string {
	b := make([]byte, 16)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}
