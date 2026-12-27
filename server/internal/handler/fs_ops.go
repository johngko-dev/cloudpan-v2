// fs_ops.go — 文件操作主体：CRUD/移动复制/搜索/属性/回收站/收藏/版本/下载/归档/通用助手（从 fs.go 拆出，纯移动）。
package handler

import (
	"cloudpan/internal/config"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// SiteHandler 全局依赖
type SiteHandler struct {
	Cfg    *config.Config
	Fs     *fscore.Service
	ZipTmp string
}

func (h *SiteHandler) List(c *gin.Context) {
	p, d, ok := h.resolve(c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(c.Query("path"))
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	entries, err := d.List(vp)
	if err != nil {
		dto.Fail(c, 404, "目录不存在或不可访问")
		return
	}
	// 收藏标记
	var stars []model.UserStar
	model.DB.Where("user_id = ? AND policy_id = ?", ctxOf(c).user.ID, p.ID).Find(&stars)
	starMap := map[string]bool{}
	for _, s := range stars {
		starMap[s.Path] = true
	}
	// 标签标记（账号级元数据，与收藏同款装饰；上限防超宽目录联查失控）
	var tagings []model.FileTagging
	model.DB.Where("user_id = ? AND policy_id = ?", ctxOf(c).user.ID, p.ID).Limit(5000).Find(&tagings)
	tagMap := map[string][]uint{}
	for _, tg := range tagings {
		tagMap[tg.Path] = append(tagMap[tg.Path], tg.TagID)
	}
	items := make([]gin.H, 0, len(entries))
	for _, e := range entries {
		full, _ := fscore.Join(vp, e.Name)
		items = append(items, gin.H{
			"name": e.Name, "isDir": e.IsDir, "size": e.Size, "modTime": e.ModTime, "ext": e.Ext,
			"path": full, "starred": starMap[full], "tags": tagMap[full],
		})
	}
	dto.OK(c, gin.H{"policy": p, "path": vp, "items": items})
}

// ---- 单目录操作 ----

type fsOpIn struct {
	PolicyID uint     `json:"policyId"`
	Path     string   `json:"path"`
	Name     string   `json:"name"`
	NewName  string   `json:"newName"`
	DstDir   string   `json:"dstDir"`
	Paths    []string `json:"paths"`
	Keyword  string   `json:"keyword"`
	// Overwrite 粘贴替换（Windows 剪切粘贴的"替换"选项）：目标已有同名文件时
	// 先归档旧版本再覆盖；同名目录不受该标志影响，仍拒绝
	Overwrite bool `json:"overwrite"`
}

func (h *SiteHandler) Mkdir(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsOpIn
	if err := c.ShouldBindJSON(&in); err != nil || in.Name == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	parent, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	vp, err := fscore.Join(parent, in.Name)
	if err != nil {
		dto.Fail(c, 400, "目录名非法")
		return
	}
	if san, err := fscore.SanitizeNewPath(vp); err != nil {
		dto.Fail(c, 400, err.Error())
		return
	} else {
		vp = san
	}
	if err := d.Mkdir(vp); err != nil {
		dto.Fail(c, 400, "创建失败："+err.Error())
		return
	}
	middleware.Audit(c, "mkdir", p.Name+":"+vp)
	emitFileEvent(middleware.CurrentUser(c), "file.mkdir", p.ID, vp, webhookBase(vp), nil)
	dto.OK(c, gin.H{"path": vp})
}

func (h *SiteHandler) Rename(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsOpIn
	if err := c.ShouldBindJSON(&in); err != nil || in.Path == "" || in.NewName == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	if sn, err := fscore.SanitizeName(in.NewName); err != nil {
		dto.Fail(c, 400, err.Error())
		return
	} else {
		in.NewName = sn
	}
	// B13 协作硬锁：他人编辑器持锁时拒绝（重命名会断掉编辑会话的保存路径）
	if vp, ok2 := cleanLockPath(in.Path); ok2 && rejectIfEditLocked(c, p.ID, vp) {
		return
	}
	if err := d.Rename(in.Path, in.NewName); err != nil {
		dto.Fail(c, 400, "重命名失败："+err.Error())
		return
	}
	// 版本历史跟随文件迁移（同目录重命名：新旧路径路由到同一物理根）
	if ld := fscore.LocalRoot(d, in.Path); ld != nil {
		if oldVP, err := fscore.Clean(in.Path); err == nil {
			if newVP, err := fscore.Join(parentOf(oldVP), in.NewName); err == nil {
				if e, err := d.Stat(newVP); err == nil {
					fscore.MigrateVersions(ld, p.ID, oldVP, newVP, e.IsDir)
				}
			}
		}
	}
	middleware.Audit(c, "rename", p.Name+":"+in.Path+" -> "+in.NewName)
	emitFileEvent(middleware.CurrentUser(c), "file.rename", p.ID, in.Path, webhookBase(in.Path), map[string]interface{}{"to": in.NewName})
	dto.OK(c, nil)
}

func (h *SiteHandler) Move(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsOpIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Paths) == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	dst, err := fscore.Clean(in.DstDir)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	if dst != "/" {
		if e, err := d.Stat(dst); err != nil || !e.IsDir {
			dto.Fail(c, 400, "目标目录不存在")
			return
		}
	}
	// B13 协作硬锁：源路径被他人编辑中时拒绝
	for _, src := range in.Paths {
		if vp, ok2 := cleanLockPath(src); ok2 && rejectIfEditLocked(c, p.ID, vp) {
			return
		}
	}
	x := ctxOf(c)
	for _, src := range in.Paths {
		srcClean, _ := fscore.Clean(src)
		// 版本相关操作需按路径路由到具体物理根；管理员视图下源/目标可能跨根，
		// 跨根移动不迁移版本（版本文件无法跨根物理移动，保持历史行为）
		srcRoot := fscore.LocalRoot(d, srcClean)
		dstRoot := fscore.LocalRoot(d, dst)
		// 原地移动 = 无操作
		if parentOf(src) == dst {
			continue
		}
		// 不能把目录移动到自身或自身的子目录内（Windows 同样拒绝）
		if dst == srcClean || strings.HasPrefix(dst+"/", srcClean+"/") {
			dto.Fail(c, 400, fmt.Sprintf("不能将 %s 移动到其自身内部", baseOf(srcClean)))
			return
		}
		// 粘贴替换（overwrite）：目标已有同名文件时先归档旧版本再删除，随后正常移动覆盖
		if in.Overwrite {
			if tgtVP, jerr := fscore.Join(dst, baseOf(srcClean)); jerr == nil {
				if te, terr := d.Stat(tgtVP); terr == nil {
					if te.IsDir {
						dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: 目标已存在同名目录", baseOf(srcClean)))
						return
					}
					if dstRoot != nil {
						if tp, perr := dstRoot.Physical(tgtVP); perr == nil {
							fscore.SaveVersion(p.ID, x.user.ID, tgtVP, tp)
						}
					}
					if derr := d.Delete(tgtVP); derr != nil {
						dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: 无法移除同名旧文件", baseOf(srcClean)))
						return
					}
				}
			}
		}
		var isDir bool
		if e, err := d.Stat(src); err == nil {
			isDir = e.IsDir
		}
		if err := d.Move(src, dst); err != nil {
			dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: %s", src, err.Error()))
			return
		}
		// 版本历史跟随文件迁移（同物理根时；跨根移动版本无法物理跟随，保持历史行为跳过）
		if srcRoot != nil && srcRoot == dstRoot {
			if newVP, err := fscore.Join(dst, baseOf(srcClean)); err == nil {
				fscore.MigrateVersions(srcRoot, p.ID, srcClean, newVP, isDir)
			}
		}
	}
	middleware.Audit(c, "move", fmt.Sprintf("%s: %v -> %s", p.Name, in.Paths, dst))
	for _, srcp := range in.Paths {
		emitFileEvent(middleware.CurrentUser(c), "file.move", p.ID, srcp, webhookBase(srcp), map[string]interface{}{"dst": dst})
	}
	dto.OK(c, nil)
}

func (h *SiteHandler) Copy(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsOpIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Paths) == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	dst, err := fscore.Clean(in.DstDir)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	// 复制产生新副本：先算总增量做配额预检，成功后记账
	x := ctxOf(c)
	var add int64
	for _, src := range in.Paths {
		sz, serr := entryBytes(d, src)
		if serr != nil {
			dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
			return
		}
		add += sz
	}
	if !checkQuota(c, x, add) {
		return
	}
	for _, src := range in.Paths {
		if err := d.Copy(src, dst); err != nil {
			dto.Fail(c, 400, fmt.Sprintf("复制 %s 失败: %s", src, err.Error()))
			return
		}
	}
	addQuota(x.user.ID, add)
	touchPolicyUsage(p.ID) // 复制产生新副本，用量增加
	middleware.Audit(c, "copy", fmt.Sprintf("%s: %v -> %s", p.Name, in.Paths, dst))
	for _, srcp := range in.Paths {
		emitFileEvent(middleware.CurrentUser(c), "file.copy", p.ID, srcp, webhookBase(srcp), map[string]interface{}{"dst": dst})
	}
	dto.OK(c, nil)
}

// ---- 跨存储复制 / 移动（源与目标策略可不同） ----

type crossCopyItem struct {
	PolicyID uint   `json:"policyId"`
	Path     string `json:"path"`
}

type crossCopyIn struct {
	DstPolicyID uint            `json:"dstPolicyId"`
	DstDir      string          `json:"dstDir"`
	Items       []crossCopyItem `json:"items"`
}

// splitNameExt 拆分文件名与扩展名，用于重名自增（"a.txt" -> "a", ".txt"）
func splitNameExt(name string) (base, ext string) {
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		return name[:i], name[i:]
	}
	return name, ""
}

// uniqueName 在 dir 下生成不与已有条目冲突的名称，冲突时按 "name (n).ext" 递增
func uniqueName(d fscore.Driver, dir, name string) (string, error) {
	base, ext := splitNameExt(name)
	candidate := name
	for i := 1; i <= 9999; i++ {
		vp, err := fscore.Join(dir, candidate)
		if err != nil {
			return "", err
		}
		if _, statErr := d.Stat(vp); statErr != nil {
			return vp, nil // 不存在即可用
		}
		candidate = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
	return "", fmt.Errorf("无法生成唯一名称: %s", name)
}

// crossCopyEntry 将 src（位于 sd）递归复制到 dd 的 dstDir 下；目标同名自动加 (1)
// 台账（覆盖前摘旧行 + 落地登记）由 LocalDriver.CreateFile 统一负责，此处不再重复处理
func crossCopyEntry(sd, dd fscore.Driver, src, dstDir string) error {
	_, err := crossCopyEntryOut(sd, dd, src, dstDir)
	return err
}

// crossCopyEntryOut 同 crossCopyEntry，并返回本次创建的目标顶层路径（用于失败回滚）。
func crossCopyEntryOut(sd, dd fscore.Driver, src, dstDir string) (string, error) {
	e, err := sd.Stat(src)
	if err != nil {
		return "", fmt.Errorf("读取源失败 %s: %w", src, err)
	}
	dst, err := uniqueName(dd, dstDir, path.Base(src))
	if err != nil {
		return "", err
	}
	if e.IsDir {
		if err := dd.Mkdir(dst); err != nil {
			return "", fmt.Errorf("创建目录失败 %s: %w", dst, err)
		}
		children, err := sd.List(src)
		if err != nil {
			return dst, fmt.Errorf("列目录失败 %s: %w", src, err)
		}
		for _, ch := range children {
			childPath, _ := fscore.Join(src, ch.Name)
			if _, err := crossCopyEntryOut(sd, dd, childPath, dst); err != nil {
				return dst, err
			}
		}
		return dst, nil
	}
	rc, err := sd.Open(src)
	if err != nil {
		return "", fmt.Errorf("打开文件失败 %s: %w", src, err)
	}
	defer rc.Close()
	if err := dd.CreateFile(dst, rc); err != nil {
		return dst, fmt.Errorf("写入目标失败 %s: %w", dst, err)
	}
	return dst, nil
}

// removeSource 删除源：本地策略送入回收站（与其它删除一致），否则物理删除
func (h *SiteHandler) removeSource(d fscore.Driver, p *model.Policy, src string, x ctx3) error {
	if phys, err := fscore.PhysicalOf(d, src); err == nil {
		recycleUserDir := filepath.Join(h.Fs.RecycleDir, fmt.Sprint(x.user.ID))
		_ = os.MkdirAll(recycleUserDir, 0o755)
		e, err := d.Stat(src)
		if err != nil {
			return err
		}
		// 目录需记递归总大小（与 Delete 一致），否则清空回收站时配额退款不足；
		// 必须在移入回收站之前统计
		size := e.Size
		if e.IsDir {
			if sz, serr := entryBytes(d, src); serr == nil {
				size = sz
			}
		}
		ts := time.Now().Format("20060102150405")
		trashRel := ts + "_" + e.Name
		trashFull := filepath.Join(recycleUserDir, trashRel)
		if err := os.Rename(phys, trashFull); err != nil {
			return err
		}
		// 移入回收站是物理改名：文件仍在（回收站内），副本记录随新路径走并继续计为存活副本
		fscore.HashPathRenamed(phys, trashFull)
		model.DB.Create(&model.RecycleItem{UserID: x.user.ID, OwnerID: recycleOwnerID(p, phys), PolicyID: p.ID, OrigPath: parentOf(src),
			TrashPath: trashRel, Name: e.Name, IsDir: e.IsDir, Size: size, DeletedAt: time.Now()})
		return nil
	}
	return d.Delete(src)
}

// recycleOwnerID 本地盘按物理路径一级目录定位文件属主（非本地/无法定位 = 0，退款时回退删除者）
func recycleOwnerID(p *model.Policy, phys string) uint {
	if p.Type != "local" {
		return 0
	}
	if ow := fscore.OwnerOfPhys(p.RootPath, phys); ow != nil {
		return ow.ID
	}
	return 0
}

// recycleRefundID 回收站项配额退款对象：优先属主，历史记录（OwnerID=0）回退删除者
func recycleRefundID(item *model.RecycleItem) uint {
	if item.OwnerID > 0 {
		return item.OwnerID
	}
	return item.UserID
}

// resolveDriverByID 解析策略驱动（带权限校验），用于跨盘复制的源策略
func (h *SiteHandler) resolveDriverByID(policyID uint, c *gin.Context) (fscore.Driver, bool) {
	_, d, ok := h.resolveByID(policyID, c)
	return d, ok
}

func (h *SiteHandler) CrossCopy(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in crossCopyIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Items) == 0 {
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
	drivers := map[uint]fscore.Driver{}
	for _, it := range in.Items {
		if _, done := drivers[it.PolicyID]; done {
			continue
		}
		sd, ok := h.resolveDriverByID(it.PolicyID, c)
		if !ok {
			return
		}
		drivers[it.PolicyID] = sd
	}
	type crossItem struct {
		sd   fscore.Driver
		src  string
		size int64
	}
	items := make([]crossItem, 0, len(in.Items))
	var add int64
	for _, it := range in.Items {
		src, err := fscore.Clean(it.Path)
		if err != nil {
			dto.Fail(c, 400, fmt.Sprintf("非法源路径 %s", it.Path))
			return
		}
		sd := drivers[it.PolicyID]
		sz, serr := entryBytes(sd, src)
		if serr != nil {
			dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
			return
		}
		items = append(items, crossItem{sd: sd, src: src, size: sz})
		add += sz
	}
	x := ctxOf(c)
	if !checkQuota(c, x, add) {
		return
	}
	for _, it := range items {
		if err := crossCopyEntry(it.sd, dd, it.src, dstDir); err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
	}
	addQuota(x.user.ID, add)
	touchPolicyUsage(dp.ID) // 目标盘产生新副本（源保留，仅目标盘用量变化）
	middleware.Audit(c, "cross-copy", fmt.Sprintf("%s <- %v", dp.Name, in.Items))
	for _, it := range items {
		nm := webhookBase(it.src)
		emitFileEvent(middleware.CurrentUser(c), "file.copy", dp.ID, dstDir+"/"+nm, nm, nil)
	}
	dto.OK(c, gin.H{"done": true})
}

func (h *SiteHandler) CrossMove(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in crossCopyIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Items) == 0 {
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
	drivers := map[uint]fscore.Driver{}
	for _, it := range in.Items {
		if _, done := drivers[it.PolicyID]; done {
			continue
		}
		sd, ok := h.resolveDriverByID(it.PolicyID, c)
		if !ok {
			return
		}
		drivers[it.PolicyID] = sd
	}
	type srcEntry struct {
		sd   fscore.Driver
		src  string
		sp   *model.Policy
		size int64
	}
	var srcs []srcEntry
	var add int64
	for _, it := range in.Items {
		sd := drivers[it.PolicyID]
		src, err := fscore.Clean(it.Path)
		if err != nil {
			dto.Fail(c, 400, fmt.Sprintf("非法源路径 %s", it.Path))
			return
		}
		// B13 协作硬锁：移走他人正在编辑的源文件会断掉其保存路径
		if rejectIfEditLocked(c, it.PolicyID, src) {
			return
		}
		sz, serr := entryBytes(sd, src)
		if serr != nil {
			dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
			return
		}
		var sp model.Policy
		if err := model.DB.First(&sp, it.PolicyID).Error; err != nil {
			dto.Fail(c, 400, "源策略不存在")
			return
		}
		if sp.ReadOnly {
			dto.Fail(c, 403, "内置资源库为只读，不可移出")
			return
		}
		srcs = append(srcs, srcEntry{sd: sd, src: src, sp: &sp, size: sz})
		add += sz
	}
	x := ctxOf(c)
	if !checkQuota(c, x, add) {
		return
	}
	// 剪切=移动：逐项复制到目标并落位后，永久删除源（不进回收站）；源删除失败回滚该项目标副本。
	for _, s := range srcs {
		if s.src == "/" {
			dto.Fail(c, 400, "不能剪切根目录")
			return
		}
		dstPath, err := crossCopyEntryOut(s.sd, dd, s.src, dstDir)
		if err != nil {
			if dstPath != "" {
				_ = dd.Delete(dstPath)
			}
			dto.Fail(c, 400, err.Error())
			return
		}
		if err := permanentDeleteSource(s.sd, s.sp, s.src); err != nil {
			_ = dd.Delete(dstPath)
			dto.Fail(c, 400, err.Error())
			return
		}
	}
	// 用户配额净变化为 0（源移出、目标写入）；本地源真正删盘，空间立即释放。
	moveIDs := []uint{dp.ID}
	for _, s := range srcs {
		moveIDs = append(moveIDs, s.sp.ID)
	}
	touchPolicyUsage(moveIDs...)
	middleware.Audit(c, "cross-move", fmt.Sprintf("%s <- %v", dp.Name, in.Items))
	for _, s := range srcs {
		nm := webhookBase(s.src)
		emitFileEvent(middleware.CurrentUser(c), "file.move", dp.ID, dstDir+"/"+nm, nm, map[string]interface{}{"fromPolicy": s.sp.ID})
	}
	dto.OK(c, gin.H{"done": true})
}

// Delete 删除到回收站
func (h *SiteHandler) Delete(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsOpIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Paths) == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	x := ctxOf(c)

	// B13 协作硬锁：不能删除他人正在编辑的文件
	for _, src := range in.Paths {
		if vp, ok2 := cleanLockPath(src); ok2 && rejectIfEditLocked(c, p.ID, vp) {
			return
		}
	}

	// 远程存储驱动：直接调用 Delete 方法（不经过回收站）
	if p.Type != "local" {
		for _, src := range in.Paths {
			if err := d.Delete(src); err != nil {
				dto.Fail(c, 400, fmt.Sprintf("删除 %s 失败: %s", src, err.Error()))
				return
			}
		}
		touchPolicyUsage(p.ID)
		middleware.Audit(c, "delete", fmt.Sprintf("%s: %v", p.Name, in.Paths))
		for _, delp := range in.Paths {
			emitFileEvent(middleware.CurrentUser(c), "file.delete", p.ID, delp, webhookBase(delp), nil)
		}
		dto.OK(c, nil)
		return
	}

	// 本地存储：移到回收站
	recycleUserDir := filepath.Join(h.Fs.RecycleDir, fmt.Sprint(x.user.ID))
	_ = os.MkdirAll(recycleUserDir, 0o755)
	for _, src := range in.Paths {
		if msg, halt := trashMoveToRecycle(d, p, x.user.ID, recycleUserDir, src); halt {
			dto.Fail(c, 400, msg)
			return
		}
	}
	touchPolicyUsage(p.ID) // 文件已移出盘根（进回收站），用量立即失效
	middleware.Audit(c, "delete", fmt.Sprintf("%s: %v", p.Name, in.Paths))
	for _, delp := range in.Paths {
		emitFileEvent(middleware.CurrentUser(c), "file.delete", p.ID, delp, webhookBase(delp), nil)
	}
	dto.OK(c, nil)
}

// trashMoveToRecycle 把单个条目录入回收站：改名 → 秒传台账改名对账 → 版本清理 → 回收站落账。
// 返回 (消息, 是否需立即中断请求)；不存在的路径静默跳过（Delete/DupPurge 共用语义）。
func trashMoveToRecycle(d fscore.Driver, p *model.Policy, userID uint, recycleUserDir, src string) (string, bool) {
	if src == "/" {
		return "不能删除根目录", true
	}
	e, err := d.Stat(src)
	if err != nil {
		return "", false
	}
	// 目录的 e.Size 只是目录项自身大小（通常为 0），必须记递归总大小，
	// 否则清空回收站退款时配额会泄漏。必须在移入回收站之前统计。
	size := e.Size
	if e.IsDir {
		if sz, serr := entryBytes(d, src); serr == nil {
			size = sz
		}
	}
	ts := time.Now().Format("20060102150405")
	trashRel := ts + "_" + e.Name
	physSrc, err := fscore.PhysicalOf(d, src)
	if err != nil {
		return "仅本地存储支持删除", true
	}
	trashFull := filepath.Join(recycleUserDir, trashRel)
	if err := os.Rename(physSrc, trashFull); err != nil {
		return fmt.Sprintf("删除 %s 失败: %s", src, err.Error()), true
	}
	// 移入回收站是物理改名：文件仍在（回收站内），副本记录随新路径走并继续计为存活副本
	fscore.HashPathRenamed(physSrc, trashFull)
	// 版本历史随文件一并清理（回收站不保留历史版本）
	if srcClean, err := fscore.Clean(src); err == nil {
		if e.IsDir {
			fscore.PurgeDirVersions(p.ID, srcClean)
		} else {
			fscore.DeleteVersions(p.ID, srcClean)
		}
	}
	model.DB.Create(&model.RecycleItem{UserID: userID, OwnerID: recycleOwnerID(p, physSrc), PolicyID: p.ID, OrigPath: parentOf(src),
		TrashPath: trashRel, Name: e.Name, IsDir: e.IsDir, Size: size, DeletedAt: time.Now()})
	return "", false
}

// DupPurge 重复文件清理（存储分析「同内容多副本」的行动入口）：把指定路径批量移入回收站。
// 「每组保留哪一份」由 UI 决策（默认保留第一份），服务端只执行回收搬移；
// 回收站内可还原、清空退款，误删有兜底。仅本地盘（秒传台账的来源，分析接口同此约束）。
func (h *SiteHandler) DupPurge(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in fsOpIn
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Paths) == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	x := ctxOf(c)
	recycleUserDir := filepath.Join(h.Fs.RecycleDir, fmt.Sprint(x.user.ID))
	_ = os.MkdirAll(recycleUserDir, 0o755)
	for _, src := range in.Paths {
		if msg, halt := trashMoveToRecycle(d, p, x.user.ID, recycleUserDir, src); halt {
			dto.Fail(c, 400, msg)
			return
		}
	}
	touchPolicyUsage(p.ID)
	middleware.Audit(c, "dup_purge", fmt.Sprintf("%s: %v", p.Name, in.Paths))
	dto.OK(c, nil)
}

// ---- 文本读写（记事本/代码编辑） ----

func (h *SiteHandler) ReadText(c *gin.Context) {
	_, d, ok := h.resolve(c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(c.Query("path"))
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	rc, err := d.Open(vp)
	if err != nil {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	defer rc.Close()
	buf := make([]byte, 2<<20) // 最多读 2MB
	// io.ReadFull 循环读满或遇 EOF：网络型驱动单次 Read 可能短读，
	// 旧实现把短读内容静默当完整内容返回（截断的"全文"）
	n, rerr := io.ReadFull(rc, buf)
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		dto.Fail(c, 500, "读取文件失败")
		return
	}
	dto.OK(c, gin.H{"content": string(buf[:n])})
}

func (h *SiteHandler) WriteText(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint   `json:"policyId"`
		Path     string `json:"path"`
		Content  string `json:"content"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Path == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	p, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	if e, err := d.Stat(vp); err == nil && e.IsDir {
		dto.Fail(c, 400, "目标是目录")
		return
	}
	// B13 协作硬锁：记事本保存同样被编辑锁拦截（编辑器打开时用别的写入通道会互相覆盖）
	if rejectIfEditLocked(c, p.ID, vp) {
		return
	}
	// 配额校验 + 记账（覆盖写入按新旧大小差值）
	x := ctxOf(c)
	oldSize := existingSize(d, vp)
	add := int64(len(in.Content)) - oldSize
	if !checkQuota(c, x, add) {
		return
	}
	// 版本管理：目标文件已存在时，覆盖前归档旧版本（与上传/Office 覆盖路径一致）
	if p.Type == "local" {
		// 覆盖前归档旧版本；新内容的台账登记由 LocalDriver.CreateFile 负责
		if phys, err := fscore.PhysicalOf(d, vp); err == nil {
			fscore.SaveVersion(in.PolicyID, x.user.ID, vp, phys)
		}
	}
	if err := d.CreateFile(vp, strings.NewReader(in.Content)); err != nil {
		dto.Fail(c, 400, "保存失败："+err.Error())
		return
	}
	emitFileEvent(middleware.CurrentUser(c), "file.write", p.ID, vp, webhookBase(vp), map[string]interface{}{"size": len(in.Content)})
	if add != 0 {
		model.DB.Model(&model.User{}).Where("id = ?", x.user.ID).
			UpdateColumn("used_bytes", quotaExpr(add))
	}
	touchPolicyUsage(p.ID) // 文本保存改变文件大小
	middleware.Audit(c, "write", p.Name+":"+vp)
	dto.OK(c, nil)
}

// ---- 搜索 / 属性 ----

func (h *SiteHandler) Search(c *gin.Context) {
	_, d, ok := h.resolve(c)
	if !ok {
		return
	}
	root, _ := fscore.Clean(c.DefaultQuery("path", "/"))
	kw := c.Query("keyword")
	if kw == "" {
		dto.OK(c, []fscore.Entry{})
		return
	}
	dto.OK(c, h.Fs.Search(d, root, kw, 200))
}

// GlobalSearch 全局跨盘搜索：遍历当前用户可见的所有存储策略
func (h *SiteHandler) GlobalSearch(c *gin.Context) {
	// 内容全文检索走独立的懒索引路径（见 contentsearch.go）
	if c.Query("kind") == "content" {
		h.ContentSearch(c)
		return
	}
	x := ctxOf(c)
	kw := strings.TrimSpace(c.Query("q"))
	var list []model.Policy
	model.DB.Where("status != ?", "disabled").Order("letter").Find(&list)
	out := make([]gin.H, 0, 32)
	// 总上限 200；push 满时返回 false 让调用方提前收手
	push := func(p *model.Policy, it fscore.Entry) bool {
		out = append(out, gin.H{
			"policyId": p.ID, "letter": p.Letter, "policyName": p.Name, "policyType": p.Type,
			"name": it.Name, "isDir": it.IsDir, "size": it.Size, "modTime": it.ModTime,
			"ext": it.Ext, "path": it.Path,
		})
		return len(out) < 200
	}
	if kw == "" {
		// 无关键字浏览（kind=browse）：搜索面板不输词时的各页签内容源——
		// 采集各盘顶层首屏（深度 ≤3，命中上限即返回）：本地盘即时，
		// 云盘通常每盘只花一次 List（根目录条目已够上限）
		if c.Query("kind") != "browse" {
			dto.OK(c, out)
			return
		}
		for i := range list {
			p := &list[i]
			if !policyUsable(x.user, x.group, p) {
				continue
			}
			d, err := h.Fs.DriverFor(p, x.user)
			if err != nil {
				continue
			}
			var walk func(vp string, depth int)
			walk = func(vp string, depth int) {
				if depth > 3 {
					return
				}
				items, err := d.List(vp)
				if err != nil {
					return
				}
				for _, it := range items {
					child, jerr := fscore.Join(vp, it.Name)
					if jerr == nil {
						it.Path = child
						if !push(p, it) {
							return
						}
					}
					if it.IsDir && jerr == nil {
						walk(child, depth+1)
					}
				}
			}
			walk("/", 0)
		}
		dto.OK(c, out)
		return
	}
	for i := range list {
		p := &list[i]
		if !policyUsable(x.user, x.group, p) {
			continue
		}
		d, err := h.Fs.DriverFor(p, x.user)
		if err != nil {
			continue
		}
		for _, it := range h.Fs.Search(d, "/", kw, 30) {
			if !push(p, it) {
				dto.OK(c, out)
				return
			}
		}
	}
	dto.OK(c, out)
}

func (h *SiteHandler) Properties(c *gin.Context) {
	_, d, ok := h.resolve(c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(c.Query("path"))
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	e, err := d.Stat(vp)
	if err != nil {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	props, _ := h.Fs.Properties(d, vp)
	out := gin.H{"entry": e, "count": props.Count, "dirCount": props.DirCount, "size": props.Size, "path": vp}
	// 文件属性附带 SHA-256：本地盘优先复用秒传账本（免重读大文件），
	// 未命中/大小不符/云盘才流式计算（≤4GB；超大文件不计算避免阻塞）
	if !e.IsDir {
		out["sha256"] = ""
		if phys, perr := fscore.PhysicalOf(d, vp); perr == nil {
			if s, ok := fscore.HashOfPhys(phys, e.Size); ok {
				out["sha256"] = s
			}
		}
		if out["sha256"] == "" {
			const maxHashSize = int64(4 << 30)
			if e.Size <= maxHashSize {
				if rc, err := d.Open(vp); err == nil {
					hf := sha256.New()
					_, cerr := io.Copy(hf, rc)
					rc.Close()
					if cerr == nil {
						out["sha256"] = hex.EncodeToString(hf.Sum(nil))
					}
				}
			} else {
				out["sha256Note"] = "文件超过 4GB，未计算"
			}
		}
	}
	dto.OK(c, out)
}

// ---- 原始流（预览）与下载 ----

// forceAttachmentExts 浏览器会当作可执行文档渲染的扩展名：
// 若以 inline 方式直接响应，内容里的脚本会在本站域执行（存储型 XSS 面）。
// 这些类型一律强制 attachment 下载（图片查看器等预览入口按扩展名白名单工作，不受影响）。
var forceAttachmentExts = map[string]bool{"html": true, "htm": true, "xhtml": true, "svg": true}

// dispositionOf 按扩展名决定 Content-Disposition：危险文档类型强制下载，其余 inline
func dispositionOf(name string) string {
	if forceAttachmentExts[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))] {
		return "attachment"
	}
	return "inline"
}

func (h *SiteHandler) Download(c *gin.Context) {
	p, d, ok := h.resolve(c)
	if !ok {
		return
	}
	var in fsOpIn
	_ = c.ShouldBindQuery(&in)
	paths := in.Paths
	if len(paths) == 0 && c.Query("path") != "" {
		paths = []string{c.Query("path")}
	}
	if len(paths) == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if len(paths) == 1 {
		if e, err := d.Stat(paths[0]); err == nil && !e.IsDir {
			rc, err := d.Open(paths[0])
			if err != nil {
				dto.Fail(c, 404, "文件不存在")
				return
			}
			defer rc.Close()
			c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEscape(e.Name)))
			rc = wrapThrottle(rc, ctxOf(c).group.DownloadSpeedKB)
			http.ServeContent(c.Writer, c.Request, e.Name, time.UnixMilli(e.ModTime), rc)
			return
		}
	}
	// 多文件/目录 → zip
	zipName := fmt.Sprintf("%s_%s.zip", p.Letter, time.Now().Format("0102150405"))
	tmpZip := filepath.Join(h.ZipTmp, zipName)
	defer os.Remove(tmpZip)
	items := make([]fscore.ZipItem, len(paths))
	for i, pt := range paths {
		items[i] = fscore.ZipItem{Path: pt}
	}
	size, err := h.Fs.BuildZip(d, items, tmpZip, nil)
	if err != nil {
		dto.Fail(c, 500, "打包失败："+err.Error())
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEscape(zipName)))
	c.File(tmpZip)
	_ = size
}

// ---- 压缩 / 解压（同步实现，后续接入任务队列） ----

func (h *SiteHandler) Archive(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	var in struct {
		PolicyID uint     `json:"policyId"`
		Paths    []string `json:"paths"`
		Name     string   `json:"name"`
		Extract  bool     `json:"extract"`
		Password string   `json:"password"` // 7z/rar 解压密码
		Encoding string   `json:"encoding"` // zip 文件名编码（gbk 等）
		Mask     string   `json:"mask"`     // 只解压指定条目：尾 / = 目录子树；否则 = 单文件平铺
		Dst      string   `json:"dst"`      // 目标目录（空 = 归档同目录同名文件夹）
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	_, d, ok := h.resolveWritableByID(in.PolicyID, c)
	if !ok {
		return
	}
	x := ctxOf(c)
	if !x.group.AllowArchive {
		dto.Fail(c, 403, "当前用户组不允许压缩/解压")
		return
	}
	if in.Extract {
		if len(in.Paths) != 1 {
			dto.Fail(c, 400, "一次只能解压一个文件")
			return
		}
		if fscore.ArchiveKindOf(in.Paths[0]) == "" {
			dto.Fail(c, 400, "不支持的归档格式（支持 zip / 7z / rar / tar / tar.gz / tar.bz2 / tar.xz）")
			return
		}
		dst := ""
		if in.Dst != "" {
			cleaned, err := fscore.Clean(in.Dst)
			if err != nil {
				dto.Fail(c, 400, "目标目录非法")
				return
			}
			st, err := d.Stat(cleaned)
			if err != nil || !st.IsDir {
				dto.Fail(c, 400, "目标目录不存在")
				return
			}
			dst = cleaned
		}
		mask := ""
		if in.Mask != "" {
			m := filepath.ToSlash(in.Mask)
			if err := fscore.ArchiveCheckPath(m); err != nil {
				dto.Fail(c, 400, "目标条目非法")
				return
			}
			mask = m
		}
		props, _ := json.Marshal(map[string]interface{}{
			"policyId": in.PolicyID, "path": in.Paths[0], "name": baseOf(in.Paths[0]),
			"password": in.Password, "encoding": in.Encoding, "mask": mask, "dst": dst,
		})
		t := &model.Task{UserID: x.user.ID, Type: "decompress", Props: string(props)}
		if err := pool.submit(t); err != nil {
			dto.Fail(c, 500, err.Error())
			return
		}
		middleware.Audit(c, "extract", "异步解压 "+in.Paths[0])
		dto.OK(c, t)
		return
	}
	if len(in.Paths) == 0 {
		dto.Fail(c, 400, "请选择要压缩的文件")
		return
	}
	name := in.Name
	if name == "" {
		name = fmt.Sprintf("archive_%s.zip", time.Now().Format("0102150405"))
	}
	// 归一化归档后缀（zip / tar / tar.gz / tar.bz2），格式由文件名决定
	_, _, name = archiveFormatOf(name)
	props, _ := json.Marshal(map[string]interface{}{
		"policyId": in.PolicyID, "paths": in.Paths, "name": name,
	})
	t := &model.Task{UserID: x.user.ID, Type: "compress", Props: string(props)}
	if err := pool.submit(t); err != nil {
		dto.Fail(c, 500, err.Error())
		return
	}
	middleware.Audit(c, "archive", fmt.Sprintf("异步压缩 %d 项 → %s", len(in.Paths), name))
	dto.OK(c, t)
}

// ---- 压缩包在线浏览（功能门控：archive_view） ----

// previewInlineExts 归档内可直接内嵌预览的扩展名（图片/文档/媒体）
var previewInlineExts = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true, "bmp": true, "ico": true,
	"pdf": true, "txt": true, "md": true, "json": true, "log": true, "csv": true,
	"mp4": true, "webm": true, "mov": true, "mp3": true, "wav": true, "ogg": true, "flac": true, "m4a": true,
}

// ArchiveList GET /fs/archive/list?policyId=&path=&encoding=&password= 列出归档内容（扁平条目表）
func (h *SiteHandler) ArchiveList(c *gin.Context) {
	_, d, ok := h.resolve(c)
	if !ok {
		return
	}
	vp, err := fscore.Clean(c.Query("path"))
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	st, err := d.Stat(vp)
	if err != nil || st.IsDir {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	meta, entries, err := h.Fs.ListArchive(d, vp, c.Query("encoding"), c.Query("password"))
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	if meta != nil {
		meta.Size = st.Size
	}
	middleware.Audit(c, "archive-list", "在线浏览 "+vp)
	dto.OK(c, gin.H{"meta": meta, "entries": entries})
}

// ArchiveRaw GET /fs/archive/raw?policyId=&path=&entry=&encoding=&password=&t=
// 流式返回归档内单个文件（预览/单文件下载；支持 ?t= 令牌直链供 img/iframe 使用）
func (h *SiteHandler) ArchiveRaw(c *gin.Context) {
	_, d, ok := h.resolve(c)
	if !ok {
		return
	}
	x := ctxOf(c)
	vp, err := fscore.Clean(c.Query("path"))
	if err != nil {
		dto.FailHTTP(c, 400, err.Error())
		return
	}
	entry := c.Query("entry")
	rc, name, size, err := h.Fs.OpenArchiveEntry(d, vp, entry, c.Query("encoding"), c.Query("password"))
	if err != nil {
		code := 400
		if errors.Is(err, os.ErrNotExist) {
			code = 404
		}
		dto.FailHTTP(c, code, err.Error())
		return
	}
	defer rc.Close()
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	disp := "attachment"
	if previewInlineExts[ext] && !forceAttachmentExts[ext] {
		disp = "inline"
	}
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, disp, urlEscape(name)))
	c.Header("Content-Length", fmt.Sprintf("%d", size))
	c.Header("Cache-Control", "no-cache")
	rc = wrapThrottle(rc, x.group.DownloadSpeedKB)
	io.Copy(c.Writer, rc)
}

func (h *SiteHandler) RecycleList(c *gin.Context) {
	x := ctxOf(c)
	var items []model.RecycleItem
	model.DB.Where("user_id = ?", x.user.ID).Order("deleted_at DESC").Find(&items)
	dto.OK(c, items)
}

func (h *SiteHandler) RecycleRestore(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	x := ctxOf(c)
	var in struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var restoredIDs []uint
	for _, id := range in.IDs {
		var item model.RecycleItem
		if err := model.DB.Where("id = ? AND user_id = ?", id, x.user.ID).First(&item).Error; err != nil {
			continue
		}
		var p model.Policy
		if err := model.DB.First(&p, item.PolicyID).Error; err != nil {
			continue
		}
		if !policyUsable(x.user, x.group, &p) {
			continue // 策略不可用（如已撤销授权/游客访问云盘）则不恢复
		}
		if p.ReadOnly {
			continue // 只读策略不应有回收站条目（防御性兜底）
		}
		d, err := h.Fs.DriverFor(&p, x.user) // 恢复到该用户自己的隔离目录
		if err != nil {
			continue
		}
		trashPhys := filepath.Join(h.Fs.RecycleDir, fmt.Sprint(x.user.ID), item.TrashPath)
		if _, err := os.Stat(trashPhys); err != nil {
			model.DB.Delete(&item)
			continue
		}
		// 目标目录可能已不存在：逐级重建
		parentPhys, err := fscore.PhysicalOf(d, item.OrigPath)
		if err != nil {
			continue
		}
		_ = os.MkdirAll(parentPhys, 0o755)
		target := filepath.Join(parentPhys, item.Name)
		if _, err := os.Stat(target); err == nil {
			target = filepath.Join(parentPhys, fmt.Sprintf("%s(恢复_%s)", item.Name, time.Now().Format("150405")))
		}
		if err := os.Rename(trashPhys, target); err != nil {
			continue
		}
		// 从回收站恢复是物理改名：副本记录随新路径走
		fscore.HashPathRenamed(trashPhys, target)
		model.DB.Delete(&item)
		restoredIDs = append(restoredIDs, p.ID)
	}
	touchPolicyUsage(restoredIDs...) // 恢复使文件回到盘根，用量增加
	dto.OK(c, nil)
}

func (h *SiteHandler) RecyclePurge(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	x := ctxOf(c)
	var in struct {
		IDs []uint `json:"ids"`
		All bool   `json:"all"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	q := model.DB.Where("user_id = ?", x.user.ID)
	if !in.All {
		if len(in.IDs) == 0 {
			dto.Fail(c, 400, "参数错误")
			return
		}
		q = q.Where("id IN ?", in.IDs)
	}
	var items []model.RecycleItem
	q.Find(&items)
	for _, item := range items {
		trashPhys := filepath.Join(h.Fs.RecycleDir, fmt.Sprint(x.user.ID), item.TrashPath)
		// 清空回收站 = 永久物理删除：移除副本记录并对账（最后一个副本消失时索引与数据随之释放）
		fscore.HashPathGone(trashPhys)
		_ = os.RemoveAll(trashPhys)
		// 目录项的 Size 为删除前统计的递归总大小，与文件同样需要退款；
		// 退款对象是文件属主（管理员代删他户文件时回到属主头上，而非删除者）
		if item.Size > 0 {
			model.DB.Model(&model.User{}).Where("id = ?", recycleRefundID(&item)).
				UpdateColumn("used_bytes", quotaExpr(-item.Size))
		}
		model.DB.Delete(&item)
	}
	dto.OK(c, nil)
}

// ---- 收藏 ----

func (h *SiteHandler) StarList(c *gin.Context) {
	x := ctxOf(c)
	var items []model.UserStar
	model.DB.Where("user_id = ?", x.user.ID).Order("created_at DESC").Find(&items)
	dto.OK(c, items)
}

func (h *SiteHandler) StarAdd(c *gin.Context) {
	x := ctxOf(c)
	var in struct {
		PolicyID uint   `json:"policyId"`
		Path     string `json:"path"`
		Name     string `json:"name"`
		IsDir    *bool  `json:"isDir"` // 缺省视为目录（存量行为）；文件收藏点击后进所在目录并选中
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Path == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	isDir := true
	if in.IsDir != nil {
		isDir = *in.IsDir
	}
	var n int64
	model.DB.Model(&model.UserStar{}).Where("user_id=? AND policy_id=? AND path=?", x.user.ID, in.PolicyID, in.Path).Count(&n)
	if n == 0 {
		model.DB.Create(&model.UserStar{UserID: x.user.ID, PolicyID: in.PolicyID, Path: in.Path, Name: in.Name, IsDir: isDir})
	}
	dto.OK(c, nil)
}

func (h *SiteHandler) StarRemove(c *gin.Context) {
	x := ctxOf(c)
	var in struct {
		PolicyID uint   `json:"policyId"`
		Path     string `json:"path"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	model.DB.Where("user_id=? AND policy_id=? AND path=?", x.user.ID, in.PolicyID, in.Path).Delete(&model.UserStar{})
	dto.OK(c, nil)
}

// ---- 文件版本管理 ----

func (h *SiteHandler) FileVersions(c *gin.Context) {
	x := ctxOf(c)
	var in struct {
		PolicyID uint   `form:"policyId" binding:"required"`
		Path     string `form:"path" binding:"required"`
	}
	if err := c.ShouldBindQuery(&in); err != nil || in.Path == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var versions []model.FileVersion
	model.DB.Where("user_id=? AND policy_id=? AND path=?", x.user.ID, in.PolicyID, in.Path).
		Order("version DESC").Find(&versions)
	dto.OK(c, versions)
}

func (h *SiteHandler) FileVersionRestore(c *gin.Context) {
	if !requireWritable(c) {
		return
	}
	x := ctxOf(c)
	var in struct {
		PolicyID uint   `json:"policyId"`
		Path     string `json:"path"`
		Version  int    `json:"version" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Path == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var ver model.FileVersion
	if err := model.DB.Where("version=? AND path=? AND policy_id=? AND user_id=?", in.Version, in.Path, in.PolicyID, x.user.ID).First(&ver).Error; err != nil {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	// B13 协作硬锁：版本还原会覆盖当前文件，编辑中拒绝
	if vp, ok2 := cleanLockPath(in.Path); ok2 && rejectIfEditLocked(c, in.PolicyID, vp) {
		return
	}
	// 找到当前路径对应的策略
	var pol model.Policy
	if err := model.DB.First(&pol, in.PolicyID).Error; err != nil {
		dto.Fail(c, 400, "策略不存在")
		return
	}
	if !policyUsable(x.user, x.group, &pol) {
		dto.Fail(c, 403, "无权使用该存储")
		return
	}
	if pol.ReadOnly {
		dto.Fail(c, 403, "内置资源库为只读，不可修改")
		return
	}
	d, err := h.Fs.DriverFor(&pol, x.user)
	if err != nil {
		dto.Fail(c, 500, "驱动错误")
		return
	}
	ld := fscore.LocalRoot(d, in.Path)
	if ld == nil {
		dto.Fail(c, 400, "仅本地存储支持版本恢复")
		return
	}
	physTarget, err := ld.Physical(in.Path)
	if err != nil {
		dto.Fail(c, 400, "路径错误")
		return
	}
	// 备份当前文件为新版本
	fscore.SaveVersion(in.PolicyID, x.user.ID, in.Path, physTarget)
	// 恢复指定版本
	if ver.PhysicalPath == "" {
		dto.Fail(c, 500, "版本物理路径缺失")
		return
	}
	if err := os.MkdirAll(filepath.Dir(physTarget), 0o755); err != nil {
		dto.Fail(c, 500, "目录创建失败")
		return
	}
	// 优先硬链接（借鉴 Cloudreve「副本 = 引用共享」）：与版本原件共享 inode，零磁盘重复。
	// 安全前提：系统内任何覆盖都会先 SaveVersion 把当前文件改名归档（目录项替换），
	// 且 CreateFile 已改为 rename-in 原子替换——不存在就地截断写，链接不会被就地改坏。
	if err := os.Link(ver.PhysicalPath, physTarget); err != nil {
		if t1, e1 := os.Stat(ver.PhysicalPath); e1 == nil {
			if t2, e2 := os.Stat(physTarget); e2 == nil && os.SameFile(t1, t2) {
				// 极端情形（归档改名失败）目标已与版本原件同 inode：内容已在位，补登记即可
				fscore.HashPathCopied(ver.PhysicalPath, physTarget)
				dto.OK(c, gin.H{"version": ver.Version, "path": in.Path})
				return
			}
		}
		// 链接失败（跨设备等）回退字节拷贝
		src, err := os.Open(ver.PhysicalPath)
		if err != nil {
			dto.Fail(c, 500, "源文件已丢失")
			return
		}
		defer src.Close()
		dst, err := os.Create(physTarget)
		if err != nil {
			dto.Fail(c, 500, "目标创建失败")
			return
		}
		defer dst.Close()
		if _, err := io.Copy(dst, src); err != nil {
			dto.Fail(c, 500, "恢复失败："+err.Error())
			return
		}
	}
	// 版本恢复产生新物理副本：登记之（版本原件仍是另一份存活副本）
	fscore.HashPathCopied(ver.PhysicalPath, physTarget)
	emitFileEvent(middleware.CurrentUser(c), "file.restore", in.PolicyID, in.Path, webhookBase(in.Path), map[string]interface{}{"version": ver.Version})
	dto.OK(c, gin.H{"version": ver.Version, "path": in.Path})
}

// FileVersionDownload 下载指定历史版本
func (h *SiteHandler) FileVersionDownload(c *gin.Context) {
	x := ctxOf(c)
	var in struct {
		PolicyID uint   `form:"policyId" binding:"required"`
		Path     string `form:"path" binding:"required"`
		Version  int    `form:"version" binding:"required"`
	}
	if err := c.ShouldBindQuery(&in); err != nil || in.Path == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var ver model.FileVersion
	if err := model.DB.Where("version=? AND path=? AND policy_id=? AND user_id=?", in.Version, in.Path, in.PolicyID, x.user.ID).First(&ver).Error; err != nil {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	if ver.PhysicalPath == "" {
		dto.Fail(c, 500, "版本物理路径缺失")
		return
	}
	f, err := os.Open(ver.PhysicalPath)
	if err != nil {
		dto.Fail(c, 404, "版本文件已丢失")
		return
	}
	defer f.Close()
	name := baseOf(in.Path)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, urlEscape(name)))
	rc := wrapThrottle(f, x.group.DownloadSpeedKB)
	http.ServeContent(c.Writer, c.Request, name, ver.CreatedAt, rc)
}

func parentOf(p string) string {
	if p == "/" || p == "" {
		return "/"
	}
	i := len(p)
	if idx := lastIndexByte(p, '/'); idx > 0 {
		i = idx
		return p[:idx]
	}
	_ = i
	return "/"
}

func baseOf(p string) string {
	if p == "/" {
		return "/"
	}
	if idx := lastIndexByte(p, '/'); idx >= 0 {
		return p[idx+1:]
	}
	return p
}

func existingSize(d fscore.Driver, vp string) int64 {
	if e, err := d.Stat(vp); err == nil && !e.IsDir {
		return e.Size
	}
	return 0
}

func modTimeOf(rc fscore.ReadSeekCloser) time.Time {
	type fmter interface{ Stat() (os.FileInfo, error) }
	if s, ok := rc.(fmter); ok {
		if fi, err := s.Stat(); err == nil {
			return fi.ModTime()
		}
	}
	return time.Now()
}

// ---- 用户设置 KV（播放列表/观看进度等 JSON 存储）----
