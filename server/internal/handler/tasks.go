package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/authz"
	"cloudpan/internal/driver"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// ---- 简易任务队列（DB 状态机 + 信号量 worker，重启恢复） ----

type TaskPool struct {
	Svc   *fscore.Service
	Zips  string
	BtDir string
	meds  chan struct{}
	mu    sync.Mutex
	opts  map[uint]bool // 取消标记 taskID
}

var pool *TaskPool

func InitTaskPool(svc *fscore.Service, btDir string) {
	// 压缩临时目录：曾漏赋值导致 Zips=""，mk_* 临时文件落到进程工作目录（位置随启动方式漂移、
	// 可能不可写）。固定到 bt_tmp/task_tmp/——注意不能放 Svc.TmpDir 下：sweepUploads 会把
	// 无 UploadSession 记录的条目当孤儿清掉，压缩进行中的文件会被误删。
	zips := filepath.Join(btDir, "task_tmp")
	_ = os.MkdirAll(zips, 0o755)
	pool = &TaskPool{Svc: svc, Zips: zips, BtDir: btDir, meds: make(chan struct{}, 3), opts: map[uint]bool{}}
	// 重启会中断进行中的异步合并：把 merging 会话回滚为 uploading（分片仍在，
	// 客户端重发 complete 即可续合并），否则这些会话将永远卡在 merging
	model.DB.Model(&model.UploadSession{}).Where("status = ?", "merging").UpdateColumn("status", "uploading")
	pool.resume()
	go pool.sweepLoop()
}

// sweepLoop 定期清扫：游客 24h 临时工作区 + 假死上传会话（每小时，回收要细粒度，
// 假死会话占的是 2×文件大小的临时盘）+ 孤儿分片/回收站超期项（每 6 小时，重盘扫描）
func (p *TaskPool) sweepLoop() {
	startWebhookWorker() // B16：与清扫同生命周期拉起投递 worker
	p.reconcileQuotas()  // 启动即对账（先于各类清扫，避免与其配额扣减交叉竞争）
	p.sweepUploads()
	p.sweepCloudTemp()
	p.sweepCloudVersions()
	fscore.PruneAll()
	p.sweepRecycle()
	p.sweepGuestWorkspace()
	sweepNotifications()
	hours := 0
	t := time.NewTicker(1 * time.Hour)
	defer t.Stop()
	tempT := time.NewTicker(10 * time.Minute)
	defer tempT.Stop()
	for {
		select {
		case <-t.C:
			hours++
			p.sweepUploads()
			p.sweepGuestWorkspace()
			p.sweepBlobGC()
			sweepNotifications()
			if hours%6 == 0 {
				fscore.PruneAll()
				p.sweepRecycle()
			}
		case <-tempT.C:
			p.sweepCloudTemp()
			p.sweepCloudVersions()
		}
	}
}

// sweepCloudTemp 清理旧版永久缓存与超时孤儿云盘临时文件（不删活跃任务/上传会话目录）。
func (p *TaskPool) sweepCloudTemp() {
	dirs := []string{driver.CloudTempDir()}
	if p != nil && p.Svc != nil && p.Svc.TmpDir != "" {
		dirs = append(dirs, p.Svc.TmpDir)
	}
	legacyDirs := append([]string{os.TempDir()}, dirs...)
	if n := driver.CleanupLegacyCloudCache(legacyDirs...); n > 0 {
		log.Printf("[cloudtemp] 已清理旧版遗留缓存 %d 个", n)
	}
	// 正常路径由各操作 immediate defer 清理；这里兜底只回收异常退出遗留的孤儿文件，
	// 阈值取 24h，确保不会误删正在进行的超大文件上传/离线下载临时文件。
	allDirs := append(legacyDirs, os.TempDir())
	if n := driver.CleanupStaleCloudTemp(24*time.Hour, allDirs...); n > 0 {
		log.Printf("[cloudtemp] 已清理超时孤儿临时文件 %d 个", n)
	}
}

// reconcileQuotas 从本地元数据账本重建策略逻辑用量与用户本地配额（叠加云盘分量），
// 不再依赖 POSIX 目录遍历，也不会因存在云盘策略而整体跳过。
func (p *TaskPool) reconcileQuotas() {
	if err := fscore.ReconcileLocalPoliciesAndUsers(); err != nil {
		log.Printf("[quota] 元数据配额对账失败: %v", err)
	}
}

// sweepBlobGC 延迟回收本地对象存储中无引用的 Blob。
func (p *TaskPool) sweepBlobGC() {
	fscore.SweepLocalPolicyGCAll()
}

// sweepGuestWorkspace 游客临时工作区 24 小时 TTL 清理（游客定位见 middleware.GuestReadOnly）：
// ① 游客自己本地盘：mtime 超过 24h 的文件物理删除（含 .versions 版本目录），
//
//	空目录自底向上删除，秒传副本账本与配额同步对账
//
// ② 游客回收站项：全部永久物理删除（临时空间无回收站保留）
// sweepGuestWorkspace 游客 24h 临时工作区清理：
// ① 过期的活动元数据节点按属主/策略永久删除（释放 Blob 引用）；
// ② 游客回收站全部永久清理；③ 清理版本/离线任务行；④ 更新游客用量。
func (p *TaskPool) sweepGuestWorkspace() {
	var gu model.User
	if err := model.DB.Where("username = ?", model.GuestUsername).First(&gu).Error; err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)

	var pols []model.Policy
	model.DB.Where("type = ? AND status = ?", "local", "active").Find(&pols)
	for i := range pols {
		if f, _ := fscore.SweepGuestPolicyData(pols[i].ID, gu.ID, cutoff); f > 0 {
			adjustPolicyUsage(gu.ID, pols[i].ID, -f)
		}
	}
	var items []model.RecycleItem
	model.DB.Where("user_id = ?", gu.ID).Find(&items)
	for i := range items {
		it := items[i]
		if err := fscore.PurgeRecycleItem(&it); err == nil {
			adjustPolicyUsage(recycleRefundID(&it), it.PolicyID, -it.Size)
		}
	}
	// 清理残留的游客历史版本（节点删除已释放大部分，这里仅做兜底行清理）
	var vers []model.FileVersion
	model.DB.Where("user_id = ?", gu.ID).Find(&vers)
	for _, v := range vers {
		_ = fscore.PurgeVersionRow(v.ID)
	}
	model.DB.Where("user_id = ? AND type IN ? AND created_at < ?", gu.ID, []string{"offline", "bt"}, cutoff).Delete(&model.Task{})
}

// sweepRecycle 按用户组的回收站保留天数永久删除超期项，并回补属主配额。
func (p *TaskPool) sweepRecycle() {
	var groups []model.UserGroup
	model.DB.Where("recycle_retention_days > 0").Find(&groups)
	cutoffs := map[uint]time.Time{}
	gids := make([]uint, 0, len(groups))
	for _, g := range groups {
		cutoffs[g.ID] = time.Now().Add(-time.Duration(g.RecycleRetentionDays) * 24 * time.Hour)
		gids = append(gids, g.ID)
	}
	if len(gids) == 0 {
		return
	}
	var users []model.User
	model.DB.Where("group_id IN ?", gids).Find(&users)
	for _, u := range users {
		cutoff, ok := cutoffs[u.GroupID]
		if !ok {
			continue
		}
		var items []model.RecycleItem
		model.DB.Where("user_id = ? AND deleted_at < ?", u.ID, cutoff).Find(&items)
		for i := range items {
			item := items[i]
			if item.RemotePath != "" {
				if p.Svc == nil {
					continue
				}
				var pol model.Policy
				if err := model.DB.First(&pol, item.PolicyID).Error; err != nil {
					continue
				}
				drv, derr := p.Svc.DriverFor(&pol, &u)
				if derr != nil {
					continue
				}
				if cerr := cloudTrashDelete(drv, item.RemotePath); cerr != nil {
					continue // 远端未删成功则保留记录，下次巡检重试
				}
			}
			if err := fscore.PurgeRecycleItem(&item); err != nil {
				continue
			}
			refundRecycleQuota(&item, item.Size)
		}
	}
}

func (p *TaskPool) sweepUploads() {
	// 假死会话回收。⚠️ merging 是活跃态不是终态：大文件合并+哈希需数分钟，
	// 早先的版本用 `status != 'uploading'` 把合并中的会话当垃圾删掉分片目录，
	// 导致合并到一半 "part: no such file"（2026-12-12 事故）。现在：
	//   - completed/aborted 终态：直接回收
	//   - uploading：每收一片都更新 updated_at，24h 无更新 = 客户端已死
	//   - merging：正常几分钟内结束；2h 无更新 = 合并 goroutine 崩溃，宽限后回收
	deadCutoff := time.Now().Add(-24 * time.Hour)
	mergingCutoff := time.Now().Add(-2 * time.Hour)
	var dead []model.UploadSession
	model.DB.Where(
		"status IN ? OR (status = 'uploading' AND updated_at < ?) OR (status = 'merging' AND updated_at < ?)",
		[]string{"completed", "aborted"}, deadCutoff, mergingCutoff,
	).Find(&dead)
	for _, s := range dead {
		_ = os.RemoveAll(filepath.Join(p.Svc.TmpDir, s.ID))
		model.DB.Delete(&s)
	}
	// 磁盘上有但数据库无记录的孤儿目录
	if entries, err := os.ReadDir(p.Svc.TmpDir); err == nil {
		for _, e := range entries {
			var n int64
			model.DB.Model(&model.UploadSession{}).Where("id = ?", e.Name()).Count(&n)
			if n == 0 {
				_ = os.RemoveAll(filepath.Join(p.Svc.TmpDir, e.Name()))
			}
		}
	}
	// 任务历史行（任务中心展示用）：终态保留期清理，防 task 表无限增长。
	// upload 保留 7 天（原行为）；其余类型（offline/bt/compress/decompress 等）此前
	// 永不清理、与 audit_logs 并列全库仅有的「只增不减」表，现统一保留 30 天。
	model.DB.Where("type = 'upload' AND status IN ? AND created_at < ?",
		[]string{"finished", "error", "canceled"}, time.Now().Add(-7*24*time.Hour)).Delete(&model.Task{})
	model.DB.Where("type != 'upload' AND status IN ? AND created_at < ?",
		[]string{"finished", "error", "canceled"}, time.Now().Add(-30*24*time.Hour)).Delete(&model.Task{})
	// 审计日志保留期：全库唯一「高频写入 + 零清理」热表，管理台分页/导出随增长变慢。
	// 保留 180 天（created_at 已有索引，DELETE 走索引扫描）
	if res := model.DB.Where("created_at < ?", time.Now().Add(-180*24*time.Hour)).Delete(&model.AuditLog{}); res.Error != nil {
		log.Printf("[CloudPan] audit_logs 保留期清理失败: %v", res.Error)
	}
}

func (p *TaskPool) resume() {
	var tasks []model.Task
	model.DB.Where("status IN ?", []string{"queued", "processing"}).Find(&tasks)
	for i := range tasks {
		t := tasks[i]
		model.DB.Model(&t).UpdateColumn("status", "queued")
		go p.run(&t)
	}
}

func (p *TaskPool) submit(t *model.Task) error {
	if err := model.DB.Create(t).Error; err != nil {
		return err
	}
	go p.run(t)
	return nil
}

func (p *TaskPool) run(t *model.Task) {
	p.meds <- struct{}{}
	defer func() { <-p.meds }()
	// 任务 goroutine 的 panic 会击穿整进程（gin.Recovery 只护 HTTP handler）：
	// 归档解析/EXIF/PDF 等代码面宽，一个畸形文件不该让全站上传/下载/SSE 陪葬。
	// 捕获后转为单任务失败，与下方 err 路径同语义（defer LIFO：本函数先于 meds 释放执行）。
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[CloudPan] 任务 %d (%s) panic: %v\n%s", t.ID, t.Type, r, debug.Stack())
			model.DB.Model(t).Updates(map[string]interface{}{
				"status": "error", "error": truncateRunes(fmt.Sprintf("任务内部错误: %v", r), 500),
			})
			Notify(t.UserID, "task", "任务失败", taskTypeName(t.Type)+"任务内部错误（文件可能损坏）", t.ID)
		}
	}()
	model.DB.Model(t).UpdateColumn("status", "processing")
	var err error
	switch t.Type {
	case "offline":
		err = p.runOffline(t)
	case "bt":
		err = p.runBT(t)
	case "compress":
		err = p.runCompress(t)
	case "decompress":
		err = p.runDecompress(t)
	default:
		err = fmt.Errorf("未知任务类型 %s", t.Type)
	}
	if p.cancelled(t.ID) {
		model.DB.Model(t).Updates(map[string]interface{}{"status": "canceled"})
		return
	}
	if err != nil {
		model.DB.Model(t).Updates(map[string]interface{}{"status": "error", "error": err.Error()})
		Notify(t.UserID, "task", "任务失败", taskTypeName(t.Type)+"任务失败："+truncateRunes(err.Error(), 200), t.ID)
		return
	}
	model.DB.Model(t).Updates(map[string]interface{}{"status": "finished", "progress": 100})
	Notify(t.UserID, "task", "任务完成", taskTypeName(t.Type)+"任务完成："+taskTargetName(t), t.ID)
}

func taskTypeName(typ string) string {
	switch typ {
	case "offline":
		return "HTTP 离线下载"
	case "bt":
		return "BT/磁力链下载"
	case "compress":
		return "压缩"
	case "decompress":
		return "解压"
	case "upload":
		return "上传"
	case "transfer":
		return "转存"
	}
	return typ
}

// taskTargetName 从任务 Props 里提取可读的目标文件名/路径
func taskTargetName(t *model.Task) string {
	var props struct {
		Name string `json:"name"`
		Path string `json:"path"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal([]byte(t.Props), &props); err == nil {
		if props.Name != "" {
			return truncateRunes(props.Name, 80)
		}
		if props.Path != "" {
			return truncateRunes(props.Path, 80)
		}
		if props.URL != "" {
			return truncateRunes(props.URL, 80)
		}
	}
	return fmt.Sprintf("任务 #%d", t.ID)
}

func (p *TaskPool) cancelled(id uint) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.opts[id]
}

func (p *TaskPool) cancel(id uint) {
	p.mu.Lock()
	p.opts[id] = true
	p.mu.Unlock()
}

func (p *TaskPool) setProgress(id uint, pct int) {
	model.DB.Model(&model.Task{}).Where("id = ?", id).UpdateColumn("progress", pct)
}

// taskTargetForOwner 后台离线/BT 任务执行前的实时权限与存储可用性校验：
// 用户仍存在、用户组仍启用离线下载且非只读（管理员豁免）、策略仍授权且非只读、
// 存储可写且驱动 Capabilities().Upload=true。任何一项失效都拒绝写入。
func (p *TaskPool) taskTargetForOwner(t *model.Task, policyID uint, requireBT bool) (*model.User, *model.UserGroup, *model.Policy, fscore.Driver, error) {
	if p == nil || p.Svc == nil {
		return nil, nil, nil, nil, fmt.Errorf("任务服务未初始化")
	}
	owner := userOfID(t.UserID)
	if owner == nil {
		return nil, nil, nil, nil, fmt.Errorf("任务所属用户不存在")
	}
	var g model.UserGroup
	groupOK := false
	if owner.GroupID != 0 {
		if err := model.DB.First(&g, owner.GroupID).Error; err == nil {
			groupOK = true
		}
	} else if err := model.DB.Where("is_default = ?", true).First(&g).Error; err == nil {
		groupOK = true
	}
	if !groupOK {
		if !authz.IsAdmin(owner) {
			return nil, nil, nil, nil, fmt.Errorf("用户组不存在")
		}
		g = model.UserGroup{AllowOffline: true}
	}
	if !authz.IsAdmin(owner) {
		if !g.AllowOffline {
			return nil, nil, nil, nil, fmt.Errorf("当前用户组未启用离线下载")
		}
		if g.ReadOnly {
			return nil, nil, nil, nil, fmt.Errorf("该用户组为只读，仅可查看和下载")
		}
	}
	if requireBT && !authz.CanUseCore(owner, "bt") {
		return nil, nil, nil, nil, fmt.Errorf("BT/磁力功能未启用")
	}
	var pol model.Policy
	if err := model.DB.First(&pol, policyID).Error; err != nil {
		return nil, nil, nil, nil, fmt.Errorf("存储策略不存在")
	}
	if !policyUsable(owner, &g, &pol) {
		return nil, nil, nil, nil, fmt.Errorf("无权使用该存储")
	}
	if pol.ReadOnly {
		return nil, nil, nil, nil, fmt.Errorf("存储策略为只读，无法写入")
	}
	if !policyUploadCapable(&pol) {
		return nil, nil, nil, nil, fmt.Errorf("该存储不支持写入")
	}
	d, err := p.Svc.DriverFor(&pol, owner)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if !d.Capabilities().Upload {
		return nil, nil, nil, nil, fmt.Errorf("该存储当前不可写入")
	}
	return owner, &g, &pol, d, nil
}

// runOffline HTTP(S) URL 服务器代下载入网盘
func (p *TaskPool) runOffline(t *model.Task) error {
	var props struct {
		URL      string `json:"url"`
		PolicyID uint   `json:"policyId"`
		Dest     string `json:"dest"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal([]byte(t.Props), &props); err != nil {
		return err
	}
	owner, group, policy, d, err := p.taskTargetForOwner(t, props.PolicyID, false)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("GET", props.URL, nil)
	if err != nil {
		return err
	}
	// 尽量模拟浏览器请求头，降低多数 CDN 基于 UA/Referer 的防盗链 403
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Connection", "keep-alive")
	resp, err := ssrfHTTP.Do(req) // SSRF 防护客户端（重定向复检 + 拨号层 IP 复检）
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("下载失败 HTTP %d：该链接可能禁止服务器端下载（防盗链/需登录/需签名），请改用可直接访问的直链", resp.StatusCode)
	}
	name := props.Name
	if name == "" {
		if u, perr := url.Parse(props.URL); perr == nil && path.Base(u.Path) != "/" && path.Base(u.Path) != "." {
			name = path.Base(u.Path)
		} else {
			name = fmt.Sprintf("download_%d.bin", t.ID)
		}
	}
	target, err := fscore.Join(props.Dest, name)
	if err != nil {
		return err
	}
	// 先落一次性临时文件（数据盘 cloud_tmp），边下边报进度；所有返回路径都立即关闭并删除
	tmpPath := filepath.Join(driver.CloudTempDir(), "cp_offline_"+fmt.Sprint(t.ID)+".tmp")
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}()
	total := resp.ContentLength
	// 硬性总量上限（20GB）：即使未设配额，也防止恶意链接拖爆磁盘
	const offlineHardCap int64 = 20 << 30
	if total > offlineHardCap {
		return fmt.Errorf("文件大小 %dMB 超过 20GB 上限，已拒绝", total>>20)
	}
	// 配额预检（用户个人覆盖优先）：已知总大小且将超限时直接失败，避免白下
	if total > 0 && quotaExceeded(owner, group, policy.ID, total) {
		limit, _ := effectivePolicyQuota(owner, group, policy.ID)
		return fmt.Errorf("超出该存储配额（已用 %dMB / 上限 %dMB），未开始下载", policyUsedBytes(owner.ID, policy.ID)>>20, limit>>20)
	}
	var written int64
	buf := make([]byte, 256<<10)
	lastPct := -1
	for {
		if p.cancelled(t.ID) {
			return fmt.Errorf("已取消")
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > offlineHardCap {
				// Content-Length 缺失/谎报时按实际流入字节兜底
				return fmt.Errorf("下载量超过 20GB 上限，已中止")
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			if total > 0 {
				pct := int(written * 100 / total)
				if pct != lastPct {
					p.setProgress(t.ID, pct)
					lastPct = pct
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	tf, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	defer tf.Close()
	// 配额按实际下载大小在写云前原子提交；写回失败即时回滚
	if written > 0 {
		ok, msg := commitQuotaCore(ctx3{user: owner}, owner, policy.ID, written)
		if !ok {
			return fmt.Errorf("%s", msg)
		}
	}
	if err := d.CreateFile(target, tf); err != nil {
		if written > 0 {
			adjustPolicyUsage(owner.ID, policy.ID, -written)
		}
		return err
	}
	touchPolicyUsage(policy.ID)
	return nil
}

// runCompress 异步压缩：把若干路径打包为 zip 写入网盘，按文件数报进度
func (p *TaskPool) runCompress(t *model.Task) error {
	var props struct {
		PolicyID           uint     `json:"policyId"`
		Paths              []string `json:"paths"`
		Name               string   `json:"name"`
		LegacyChineseNames bool     `json:"legacyChineseNames"`
	}
	if err := json.Unmarshal([]byte(t.Props), &props); err != nil {
		return err
	}
	var policy model.Policy
	if err := model.DB.First(&policy, props.PolicyID).Error; err != nil {
		return fmt.Errorf("存储策略不存在")
	}
	d, err := p.Svc.DriverFor(&policy, userOfID(t.UserID)) // 任务结果落回属主隔离目录
	if err != nil {
		return err
	}
	if len(props.Paths) == 0 {
		return fmt.Errorf("没有要压缩的路径")
	}
	name := props.Name
	if name == "" {
		name = fmt.Sprintf("archive_%s.zip", time.Now().Format("0102150405"))
	}
	// 按扩展名决定归档格式：.zip / .tar / .tar.gz(.tgz) / .tar.bz2(.tbz2)
	kind, tarCompress, name := archiveFormatOf(name)
	if kind == "tar" && tarCompress == "bzip2" {
		return fmt.Errorf("暂不支持打包为 .tar.bz2（Go 标准库无 bzip2 压缩；.tar.bz2 可以解压）")
	}
	// 目标目录 = 首个路径的父目录；与已有同名时自动加序号，避免覆盖
	parent := props.Paths[0]
	if i := strings.LastIndex(parent, "/"); i > 0 {
		parent = parent[:i]
	} else {
		parent = "/"
	}
	vp, err := p.uniqueArchiveName(d, parent, name)
	if err != nil {
		return err
	}
	tmpZip := filepath.Join(p.Zips, "mk_"+genID16())
	defer os.Remove(tmpZip)
	// 同一父目录下的选择用纯文件名做条目名（解压不嵌套）；跨目录时保留相对路径
	sameParent := true
	for _, pt := range props.Paths[1:] {
		if parentOf(pt) != parent {
			sameParent = false
			break
		}
	}
	items := make([]fscore.ZipItem, len(props.Paths))
	for i, pt := range props.Paths {
		it := fscore.ZipItem{Path: pt}
		if sameParent {
			it.Name = baseOf(pt)
		}
		items[i] = it
	}
	var lastPct int
	onFile := func(done, total int64) error {
		if p.cancelled(t.ID) {
			return fmt.Errorf("已取消")
		}
		if total > 0 {
			pct := int(done * 100 / total)
			if pct > lastPct && pct < 100 {
				lastPct = pct
				p.setProgress(t.ID, pct)
			}
		}
		return nil
	}
	var archSize int64
	var aerr error
	if kind == "tar" {
		archSize, aerr = p.Svc.BuildTar(d, items, tmpZip, tarCompress, onFile)
	} else {
		archSize, aerr = p.Svc.BuildZipWithOptions(d, items, tmpZip, onFile, fscore.ZipOptions{
			LegacyChineseNames: props.LegacyChineseNames,
		})
	}
	if aerr != nil {
		return aerr
	}
	if p.cancelled(t.ID) {
		return fmt.Errorf("已取消")
	}
	// 配额预检（用户个人覆盖优先）：超限则失败，不落盘
	var u model.User
	if model.DB.First(&u, t.UserID).Error == nil {
		var g model.UserGroup
		if model.DB.First(&g, u.GroupID).Error == nil && quotaExceeded(&u, &g, props.PolicyID, archSize) {
			limit, _ := effectivePolicyQuota(&u, &g, props.PolicyID)
			return fmt.Errorf("超出该存储配额（已用 %dMB / 上限 %dMB），压缩结果未保存", policyUsedBytes(u.ID, props.PolicyID)>>20, limit>>20)
		}
	}
	f, err := os.Open(tmpZip)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := d.CreateFile(vp, f); err != nil {
		return fmt.Errorf("写入失败: %w", err)
	}
	addQuotaForPolicy(props.PolicyID, t.UserID, archSize)
	touchPolicyUsage(props.PolicyID) // 压缩结果落盘
	return nil
}

// runDecompress 异步解压：zip/7z/rar/tar 族 → 默认落归档同目录同名文件夹（或 props.Dst 指定目录），
// 支持密码（7z/rar）、zip 文件名编码（GBK 等）、mask 部分解压，按条目数报进度
func (p *TaskPool) runDecompress(t *model.Task) error {
	var props struct {
		PolicyID uint   `json:"policyId"`
		Path     string `json:"path"`
		Password string `json:"password"`
		Encoding string `json:"encoding"`
		Mask     string `json:"mask"`
		Dst      string `json:"dst"`
	}
	if err := json.Unmarshal([]byte(t.Props), &props); err != nil {
		return err
	}
	var policy model.Policy
	if err := model.DB.First(&policy, props.PolicyID).Error; err != nil {
		return fmt.Errorf("存储策略不存在")
	}
	d, err := p.Svc.DriverFor(&policy, userOfID(t.UserID)) // 任务结果落回属主隔离目录
	if err != nil {
		return err
	}
	if props.Path == "" {
		return fmt.Errorf("没有要解压的文件")
	}
	// 目标目录/条目二次校验（handler 已校验，任务重启恢复路径也必须安全）
	if props.Dst != "" {
		dst, err := fscore.Clean(props.Dst)
		if err != nil {
			return fmt.Errorf("目标目录非法")
		}
		st, err := d.Stat(dst)
		if err != nil || !st.IsDir {
			return fmt.Errorf("目标目录不存在")
		}
		props.Dst = dst
	}
	if props.Mask != "" {
		m := filepath.ToSlash(props.Mask)
		if err := fscore.ArchiveCheckPath(m); err != nil {
			return fmt.Errorf("目标条目非法")
		}
		props.Mask = m
	}
	var lastPct int
	onFile := func(done, total int) error {
		if p.cancelled(t.ID) {
			return fmt.Errorf("已取消")
		}
		if total > 0 {
			pct := done * 100 / total
			if pct > lastPct && pct < 100 {
				lastPct = pct
				p.setProgress(t.ID, pct)
			}
		}
		return nil
	}
	// 配额预检：解压产物（未压缩总大小）将超限时整体中止、不落盘
	precheck := func(total int64) error {
		var u model.User
		if model.DB.First(&u, t.UserID).Error != nil {
			return nil
		}
		var g model.UserGroup
		if model.DB.First(&g, u.GroupID).Error != nil {
			return nil
		}
		if quotaExceeded(&u, &g, props.PolicyID, total) {
			limit, _ := effectivePolicyQuota(&u, &g, props.PolicyID)
			return fmt.Errorf("超出该存储配额（已用 %dMB / 上限 %dMB），解压未开始", policyUsedBytes(u.ID, props.PolicyID)>>20, limit>>20)
		}
		return nil
	}
	// 解压写入的字节计入用户配额（与删除/清空回收站的冲销配对，避免账目漂移）。
	// 三种格式都在落盘前完成配额预检：zip 读中央目录；tar/7z/rar 先扫描一遍元数据
	// 累计总大小再预检，超限直接中止，不会写出半截目录/文件。
	var written int64
	var err2 error
	switch fscore.ArchiveKindOf(props.Path) {
	case "tar":
		written, err2 = p.Svc.ExtractTar(d, props.Path, props.Mask, props.Dst, onFile, precheck)
	case "7z", "rar":
		written, err2 = p.Svc.Extract7zOrRar(d, props.Path, props.Mask, props.Dst, props.Password, onFile, precheck)
	case "zip":
		written, err2 = p.Svc.ExtractZip(d, props.Path, props.Encoding, props.Mask, props.Dst, onFile, precheck)
	default:
		return fmt.Errorf("不支持的归档格式")
	}
	if err2 != nil {
		return err2
	}
	addQuotaForPolicy(props.PolicyID, t.UserID, written)
	touchPolicyUsage(props.PolicyID) // 解压文件落盘
	return nil
}

// archiveFormatOf 按文件名判定归档格式，返回 (kind, compress, canonicalName)。
// kind: "zip"|"tar"；compress: ""|"gzip"|"bzip2"（仅 tar）；canonicalName 归一化后缀
func archiveFormatOf(name string) (kind, compress, canonical string) {
	low := strings.ToLower(name)
	switch {
	case strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz"):
		if strings.HasSuffix(low, ".tgz") {
			name = strings.TrimSuffix(name, ".tgz") + ".tar.gz"
		}
		return "tar", "gzip", name
	case strings.HasSuffix(low, ".tar.bz2") || strings.HasSuffix(low, ".tbz2"):
		if strings.HasSuffix(low, ".tbz2") {
			name = strings.TrimSuffix(name, ".tbz2") + ".tar.bz2"
		}
		return "tar", "bzip2", name
	case strings.HasSuffix(low, ".tar"):
		return "tar", "", name
	default:
		if !strings.HasSuffix(low, ".zip") {
			name += ".zip"
		}
		return "zip", "", name
	}
}

// archiveSuffixOf 返回归档文件的完整后缀（用于冲突改名时保留扩展名）
func archiveSuffixOf(name string) string {
	low := strings.ToLower(name)
	for _, s := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tgz", ".tbz2", ".txz", ".tar", ".zip", ".7z", ".rar"} {
		if strings.HasSuffix(low, s) {
			return s
		}
	}
	return ""
}

// uniqueArchiveName 在 dir 下为 name 找一个不与现有文件冲突的虚拟路径（保留归档扩展名）
func (p *TaskPool) uniqueArchiveName(d fscore.Driver, dir, name string) (string, error) {
	suf := archiveSuffixOf(name)
	base := strings.TrimSuffix(name, suf)
	cand, err := fscore.Join(dir, name)
	if err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		if _, serr := d.Stat(cand); serr != nil {
			return cand, nil // 不存在 → 可用
		}
		cand, err = fscore.Join(dir, fmt.Sprintf("%s_%d%s", base, n, suf))
		if err != nil {
			return "", err
		}
	}
}

// accountQuota 任务下载内容计入用户配额（BT 多文件导入用，defer 调用）
func (p *TaskPool) accountQuota(t *model.Task, policyID uint, bytes *int64) {
	if *bytes > 0 {
		adjustPolicyUsage(t.UserID, policyID, *bytes)
	}
}

// ---- Offline API ----

type OfflineHandler struct{}

func (h *OfflineHandler) Create(c *gin.Context) {
	x := ctxOf(c)
	if !x.group.AllowOffline {
		dto.Fail(c, 403, "当前用户组未启用离线下载")
		return
	}
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId" binding:"required"`
		Dest     string `json:"dest"`
		URL      string `json:"url" binding:"required"`
		Name     string `json:"name"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	dest, err := fscore.Clean(in.Dest)
	if err != nil || dest == "" {
		dest = "/"
	}
	var pol model.Policy
	if err := model.DB.First(&pol, in.PolicyID).Error; err != nil || !policyUsable(x.user, x.group, &pol) {
		dto.Fail(c, 403, "无权使用该存储")
		return
	}
	if !requirePolicyWritable(c, &pol) {
		return
	}
	if !policyUploadCapable(&pol) {
		dto.Fail(c, 403, "该存储不支持写入，无法创建离线下载")
		return
	}
	if pool == nil || pool.Svc == nil {
		dto.Fail(c, 500, "任务服务未初始化")
		return
	}
	if d, derr := pool.Svc.DriverFor(&pol, x.user); derr != nil {
		dto.Fail(c, 403, derr.Error())
		return
	} else if !d.Capabilities().Upload {
		dto.Fail(c, 403, "该存储当前不可写入，无法创建离线下载")
		return
	}
	kind := sniffOfflineKind(in.URL)
	trimmed := strings.TrimSpace(in.URL)
	// SSRF 防护：非磁力链（http 直链 / .torrent）都按 URL 校验，禁止内网/保留地址
	if !strings.HasPrefix(trimmed, "magnet:") {
		if err := validateFetchURL(in.URL); err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
	}
	if kind == "bt" {
		// BT/磁力要求「BT/磁力」功能独立开启（offline_http 只覆盖 HTTP 直链，
		// 避免仅有直链权限的用户借磁力链走 P2P 下载通道）
		if !authz.CanUseCore(x.user, "bt") {
			dto.Fail(c, 403, "BT/磁力功能未启用")
			return
		}
		if strings.HasPrefix(trimmed, "magnet:") {
			if err := validateMagnetTrackers(trimmed); err != nil {
				dto.Fail(c, 400, err.Error())
				return
			}
		}
	}
	props, _ := json.Marshal(map[string]interface{}{
		"url": in.URL, "policyId": in.PolicyID, "dest": dest, "name": in.Name, "kind": kind,
	})
	taskType := "offline"
	if kind == "bt" {
		taskType = "bt"
	}
	t := &model.Task{UserID: x.user.ID, Type: taskType, Props: string(props)}
	if err := pool.submit(t); err != nil {
		dto.Fail(c, 500, err.Error())
		return
	}
	middleware.Audit(c, "offline", in.URL)
	dto.OK(c, t)
}

// 任务中心可见的用户任务类型白名单：即便库中混入历史/内部类型，也只返回用户任务。
var userVisibleTaskTypes = []string{"upload", "offline", "bt", "compress", "decompress", "transfer"}
var userCancelableTaskTypes = []string{"offline", "bt", "compress", "decompress", "transfer"}

func (h *OfflineHandler) List(c *gin.Context) {
	x := ctxOf(c)
	var items []model.Task
	model.DB.Where("user_id = ? AND type IN ?", x.user.ID, []string{"offline", "bt"}).Order("id DESC").Limit(50).Find(&items)
	dto.OK(c, items)
}

// TaskList 列当前用户全部用户任务（upload/offline/bt/compress/decompress/transfer），任务中心统一轮询用。
// 普通用户只能看到自己的任务（与同组/其他用户隔离）；管理员全站任务走 /api/admin/tasks。
func (h *OfflineHandler) TaskList(c *gin.Context) {
	x := ctxOf(c)
	var items []model.Task
	model.DB.Where("user_id = ? AND type IN ?", x.user.ID, userVisibleTaskTypes).Order("id DESC").Limit(50).Find(&items)
	dto.OK(c, items)
}

func (h *OfflineHandler) cancelOwned(c *gin.Context, allowedTypes []string) {
	x := ctxOf(c)
	id := parseUintParam(c, "id")
	var t model.Task
	if err := model.DB.Where("id = ? AND user_id = ? AND type IN ?", id, x.user.ID, allowedTypes).First(&t).Error; err != nil {
		dto.Fail(c, 404, "任务不存在")
		return
	}
	if pool != nil {
		pool.cancel(id)
	}
	model.DB.Model(&t).UpdateColumn("status", "canceled")
	dto.OK(c, nil)
}

// Cancel DELETE /api/offline/:id — 仅离线下载/BT 任务，且只能取消本人任务（设置页/资源管理器离线队列使用）。
func (h *OfflineHandler) Cancel(c *gin.Context) {
	h.cancelOwned(c, []string{"offline", "bt"})
}

// TaskCancel DELETE /api/tasks/:id — 任务中心统一取消：仅本人、仅可取消类型（压缩/解压/离线/BT/转存）。
func (h *OfflineHandler) TaskCancel(c *gin.Context) {
	h.cancelOwned(c, userCancelableTaskTypes)
}

func parseUintParam(c *gin.Context, key string) uint {
	var v uint64
	fmt.Sscanf(c.Param(key), "%d", &v)
	return uint(v)
}
