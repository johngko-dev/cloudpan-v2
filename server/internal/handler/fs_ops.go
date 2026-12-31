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
		// 应用级云盘隐藏回收目录不展示给用户（管理员全盘视图下也隐藏，避免绕过回收站误操作）
		if p.Type != "local" && (e.Name == fscore.CloudTrashDirName || e.Name == fscore.CloudVersionDirName) {
			continue
		}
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
	if oldVP, cerr := fscore.Clean(in.Path); cerr == nil {
		if newVP, jerr := fscore.Join(parentOf(oldVP), in.NewName); jerr == nil {
			syncPathReferences(p.ID, oldVP, newVP)
			cloudRenameVersionPaths(d, p, oldVP, newVP)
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
	md := fscore.MetaOf(d)
	for _, src := range in.Paths {
		srcClean, _ := fscore.Clean(src)
		// 原地移动 = 无操作
		if parentOf(src) == dst {
			continue
		}
		// 不能把目录移动到自身或自身的子目录内
		if dst == srcClean || strings.HasPrefix(dst+"/", srcClean+"/") {
			dto.Fail(c, 400, fmt.Sprintf("不能将 %s 移动到其自身内部", baseOf(srcClean)))
			return
		}
		if in.Overwrite {
			if tgtVP, jerr := fscore.Join(dst, baseOf(srcClean)); jerr == nil {
				if te, terr := d.Stat(tgtVP); terr == nil {
					if te.IsDir {
						dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: 目标已存在同名目录", baseOf(srcClean)))
						return
					}
					if md != nil && !te.IsDir {
						se, serr := d.Stat(srcClean)
						if serr != nil || se.IsDir {
							dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: 目标已存在同名目录", baseOf(srcClean)))
							return
						}
						if merr := md.MoveOverwrite(srcClean, dst, x.user.ID); merr != nil {
							dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: %s", src, merr.Error()))
							return
						}
						if nvp, jerr := fscore.Join(dst, baseOf(srcClean)); jerr == nil {
							syncPathReferences(p.ID, srcClean, nvp)
						}
						// 覆盖掉目标旧文件：逻辑用量净减少旧文件大小
						if te.Size > 0 {
							adjustPolicyUsage(x.user.ID, p.ID, -te.Size)
						}
						touchPolicyUsage(p.ID)
						emitFileEvent(middleware.CurrentUser(c), "file.move", p.ID, src, webhookBase(src), map[string]interface{}{"dst": dst})
						continue
					}
					if md != nil {
						dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: 目标已存在同名目录", baseOf(srcClean)))
						return
					}
					// 旧物理驱动兼容路径
					if derr := d.Delete(tgtVP); derr != nil {
						dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: 无法移除同名旧文件", baseOf(srcClean)))
						return
					}
					// 目标旧文件被覆盖：同步清理其云端历史版本（失败保留记录由巡检重试）
					cloudCleanupVersionsForPath(d, p, tgtVP, false)
				}
			}
		}
		if err := d.Move(srcClean, dst); err != nil {
			dto.Fail(c, 400, fmt.Sprintf("移动 %s 失败: %s", src, err.Error()))
			return
		}
		if nvp, jerr := fscore.Join(dst, baseOf(srcClean)); jerr == nil {
			syncPathReferences(p.ID, srcClean, nvp)
			cloudRenameVersionPaths(d, p, srcClean, nvp)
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
		srcClean, cerr := fscore.Clean(src)
		if cerr != nil {
			dto.Fail(c, 400, fmt.Sprintf("非法源路径 %s", src))
			return
		}
		if srcClean == "/" {
			dto.Fail(c, 400, "不能复制根目录或用户目录")
			return
		}
		if dst == srcClean || strings.HasPrefix(dst+"/", srcClean+"/") {
			dto.Fail(c, 400, fmt.Sprintf("不能将 %s 复制到其自身内部", src))
			return
		}
		sz, serr := entryBytes(d, srcClean)
		if serr != nil {
			dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
			return
		}
		add += sz
	}
	if !checkQuota(c, x, p.ID, add) {
		return
	}
	for _, src := range in.Paths {
		srcClean, _ := fscore.Clean(src)
		if err := d.Copy(srcClean, dst); err != nil {
			dto.Fail(c, 400, fmt.Sprintf("复制 %s 失败: %s", src, err.Error()))
			return
		}
	}
	addQuotaForPolicy(p.ID, x.user.ID, add)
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
		if src == "/" {
			dto.Fail(c, 400, "不能复制根目录或用户目录")
			return
		}
		if it.PolicyID == dp.ID && (dstDir == src || strings.HasPrefix(dstDir+"/", src+"/")) {
			dto.Fail(c, 400, fmt.Sprintf("不能将 %s 复制到其自身内部", it.Path))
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
	if !checkQuota(c, x, dp.ID, add) {
		return
	}
	for _, it := range items {
		if err := crossCopyEntry(it.sd, dd, it.src, dstDir); err != nil {
			dto.Fail(c, 400, err.Error())
			return
		}
	}
	addQuotaForPolicy(dp.ID, x.user.ID, add)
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
		sd    fscore.Driver
		src   string
		sp    *model.Policy
		size  int64
		isDir bool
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
		if src == "/" {
			dto.Fail(c, 400, "不能剪切根目录")
			return
		}
		if it.PolicyID == dp.ID && (dstDir == src || strings.HasPrefix(dstDir+"/", src+"/")) {
			dto.Fail(c, 400, fmt.Sprintf("不能将 %s 移动到其自身内部", it.Path))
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
		isDir := false
		if st, sterr := sd.Stat(src); sterr == nil && st != nil && st.IsDir {
			isDir = true
		}
		srcs = append(srcs, srcEntry{sd: sd, src: src, sp: &sp, size: sz, isDir: isDir})
		add += sz
	}
	x := ctxOf(c)
	if !checkQuota(c, x, dp.ID, add) {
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
		// 源文件已永久删除：清理源云盘的关联历史版本（失败保留记录由巡检重试）
		cloudCleanupVersionsForPath(s.sd, s.sp, s.src, s.isDir)
	}
	// 分盘台账按源盘减、目标盘加；同一用户总用量净变化为 0，云盘汇总由记账函数自动同步。
	for _, s := range srcs {
		adjustPolicyUsage(x.user.ID, s.sp.ID, -s.size)
		adjustPolicyUsage(x.user.ID, dp.ID, s.size)
	}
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

	// 外部云盘：优先移入应用级隐藏回收目录（保留配额直到恢复/清空），驱动不支持移动时再直接删除并退配额。
	if p.Type != "local" {
		var refund int64
		for _, src := range in.Paths {
			srcClean, cerr := fscore.Clean(src)
			if cerr != nil {
				dto.Fail(c, 400, cerr.Error())
				return
			}
			sz, serr := entryBytes(d, srcClean)
			if serr != nil {
				dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
				return
			}
			st, sterr := d.Stat(srcClean)
			if sterr != nil || st == nil {
				dto.Fail(c, 404, fmt.Sprintf("源 %s 不存在", src))
				return
			}
			if tp, terr := cloudTrashMove(d, p, srcClean); terr == nil {
				item := model.RecycleItem{UserID: x.user.ID, OwnerID: x.user.ID, PolicyID: p.ID,
					OrigPath: parentOf(srcClean), Name: baseOf(srcClean), IsDir: st.IsDir, Size: sz,
					RemotePath: tp, DeletedAt: time.Now()}
				if cerr := model.DB.Create(&item).Error; cerr != nil {
					_, _ = cloudTrashRestore(d, p, tp, item.OrigPath, item.Name) // 记录失败回滚，避免文件消失
					dto.Fail(c, 500, "写入回收站记录失败")
					return
				}
				// 移入回收站后清理该文件/目录的云端历史版本（远端删除失败保留记录由巡检重试）
				cloudCleanupVersionsForPath(d, p, srcClean, st.IsDir)
				continue
			}
			// 驱动不支持移入回收目录（如只支持直删的云盘）：退化为永久删除并立即退配额。
			if err := d.Delete(srcClean); err != nil {
				dto.Fail(c, 400, fmt.Sprintf("删除 %s 失败: %s", src, err.Error()))
				return
			}
			cloudCleanupVersionsForPath(d, p, srcClean, st.IsDir)
			refund += sz
		}
		if refund > 0 {
			adjustPolicyUsage(x.user.ID, p.ID, -refund)
		}
		touchPolicyUsage(p.ID)
		middleware.Audit(c, "delete", fmt.Sprintf("%s: %v", p.Name, in.Paths))
		for _, delp := range in.Paths {
			emitFileEvent(middleware.CurrentUser(c), "file.delete", p.ID, delp, webhookBase(delp), nil)
		}
		dto.OK(c, nil)
		return
	}

	// 本地存储：移入回收站（元数据软标记，保留 Blob 引用与用户配额）
	for _, src := range in.Paths {
		if msg, halt := trashMoveToRecycle(d, p, x.user.ID, "", src); halt {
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

// trashMoveToRecycle 把单个条目录入回收站。
// 新内核：节点软标记为已删除并生成 RecycleItem（Blob 引用与配额保留，清空/超期才释放）；
// 旧物理驱动仅作只读/兼容兜底，直接永久删除，不再维护旧回收目录。
func trashMoveToRecycle(d fscore.Driver, p *model.Policy, userID uint, recycleUserDir, src string) (string, bool) {
	if src == "/" {
		return "不能删除根目录", true
	}
	if md := fscore.MetaOf(d); md != nil {
		_, err := md.TrashEntry(src, userID)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "", false
			}
			return fmt.Sprintf("删除 %s 失败: %s", src, err.Error()), true
		}
		return "", false
	}
	if err := d.Delete(src); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Sprintf("删除 %s 失败: %s", src, err.Error()), true
	}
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
	_ = ctxOf(c)
	for _, src := range in.Paths {
		if msg, halt := trashMoveToRecycle(d, p, ctxOf(c).user.ID, "", src); halt {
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
	if !checkQuota(c, x, p.ID, add) {
		return
	}
	archivedCloud := cloudArchiveBeforeOverwrite(d, p, vp, x.user.ID, x.user.ID, x.user.Username, "text")
	if err := d.CreateFile(vp, strings.NewReader(in.Content)); err != nil {
		if archivedCloud != nil {
			cloudDiscardVersion(d, p, vp, archivedCloud)
		}
		dto.Fail(c, 400, "保存失败："+err.Error())
		return
	}
	emitFileEvent(middleware.CurrentUser(c), "file.write", p.ID, vp, webhookBase(vp), map[string]interface{}{"size": len(in.Content)})
	if add != 0 {
		addQuotaForPolicy(p.ID, x.user.ID, add)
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
					if it.Name == fscore.CloudTrashDirName || it.Name == fscore.CloudVersionDirName {
						continue
					}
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
		if md := fscore.MetaOf(d); md != nil {
			if hs, ok := md.HashForPath(vp); ok {
				out["sha256"] = hs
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
			rc = wrapThrottle(rc, ctxOf(c).group.DownloadSpeedKB)
			serveSafeContent(c, e.Name, time.UnixMilli(e.ModTime), rc, true)
			return
		}
	}
	// 多文件/目录 → zip。展示文件名按时间生成，但临时文件必须使用系统随机名：
	// 同一秒内的并发请求（双击、重试或分段下载）如果共用路径会互相截断，产出损坏的压缩包。
	zipName := fmt.Sprintf("%s_%s.zip", p.Letter, time.Now().Format("0102150405"))
	zipDir := h.ZipTmp
	if zipDir == "" {
		zipDir = os.TempDir()
	} else if err := os.MkdirAll(zipDir, 0o755); err != nil {
		dto.Fail(c, 500, "打包失败："+err.Error())
		return
	}
	tmp, err := os.CreateTemp(zipDir, "download-*.zip")
	if err != nil {
		dto.Fail(c, 500, "打包失败："+err.Error())
		return
	}
	tmpZip := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpZip)
	items := make([]fscore.ZipItem, len(paths))
	for i, pt := range paths {
		items[i] = fscore.ZipItem{Path: pt}
	}
	size, err := buildDownloadZip(c, h.Fs, d, items, tmpZip)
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
	t := &model.Task{UserID: x.user.ID, Type: "compress", Props: compressTaskProps(c, in.PolicyID, in.Paths, name)}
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
	ctype, disp := safeServeType(name, !previewInlineExts[ext])
	if !previewInlineExts[ext] {
		ctype = "application/octet-stream"
	}
	c.Header("Content-Type", ctype)
	c.Header("X-Content-Type-Options", "nosniff")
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
		if !policyUsable(x.user, x.group, &p) || p.ReadOnly {
			continue
		}
		if item.RemotePath != "" {
			if h.Fs == nil {
				continue
			}
			_, drv, rerr := h.Fs.Resolve(x.user, x.group, item.PolicyID)
			if rerr != nil {
				continue
			}
			if _, rerr := cloudTrashRestore(drv, &p, item.RemotePath, item.OrigPath, item.Name); rerr != nil {
				continue
			}
			model.DB.Delete(&model.RecycleItem{}, item.ID)
			restoredIDs = append(restoredIDs, p.ID)
			continue
		}
		if item.NodeID == 0 {
			model.DB.Delete(&item)
			continue
		}
		if err := fscore.RestoreRecycleItem(&item); err != nil {
			continue
		}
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
	for i := range items {
		item := items[i]
		if item.RemotePath != "" {
			var p model.Policy
			if err := model.DB.First(&p, item.PolicyID).Error; err != nil {
				dto.Fail(c, 500, "清空回收站失败：存储策略不存在")
				return
			}
			if h.Fs == nil {
				dto.Fail(c, 500, "文件服务未初始化")
				return
			}
			_, drv, rerr := h.Fs.Resolve(x.user, x.group, item.PolicyID)
			if rerr != nil {
				dto.Fail(c, 500, "清空回收站失败："+rerr.Error())
				return
			}
			if derr := cloudTrashDelete(drv, item.RemotePath); derr != nil {
				dto.Fail(c, 500, "清空回收站失败："+derr.Error())
				return
			}
		}
		if err := fscore.PurgeRecycleItem(&item); err != nil {
			dto.Fail(c, 500, "清空回收站失败："+err.Error())
			return
		}
		refundRecycleQuota(&item, item.Size)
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
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	var pol model.Policy
	if err := model.DB.First(&pol, in.PolicyID).Error; err != nil || !policyUsable(x.user, x.group, &pol) {
		dto.OK(c, []model.FileVersion{})
		return
	}
	d, derr := h.Fs.DriverFor(&pol, x.user)
	if derr != nil {
		dto.OK(c, []model.FileVersion{})
		return
	}
	md := fscore.MetaOf(d)
	if md == nil {
		if pol.Type == "local" || pol.Type == "builtin" {
			dto.OK(c, []model.FileVersion{})
			return
		}
		dto.OK(c, cloudVersionsForFile(d, pol.ID, vp))
		return
	}
	node, nerr := md.NodeAt(vp)
	if nerr != nil || node == nil || node.IsDir {
		dto.OK(c, []model.FileVersion{})
		return
	}
	var versions []model.FileVersion
	model.DB.Where("node_id = ? AND policy_id = ?", node.ID, in.PolicyID).Order("version DESC").Find(&versions)
	for i := range versions {
		versions[i].Path = vp
	}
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
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	// B13 协作硬锁：版本还原会覆盖当前文件，编辑中拒绝
	if rejectIfEditLocked(c, in.PolicyID, vp) {
		return
	}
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
	md := fscore.MetaOf(d)
	if md == nil {
		if pol.Type == "local" || pol.Type == "builtin" {
			dto.Fail(c, 400, "仅本地对象存储支持版本恢复")
			return
		}
		cloudRestoreFileVersion(c, x, &pol, d, vp, in.Version)
		return
	}
	node, err := md.NodeAt(vp)
	if err != nil || node == nil || node.IsDir {
		dto.Fail(c, 404, "文件不存在")
		return
	}
	var ver model.FileVersion
	if err := model.DB.Where("node_id = ? AND policy_id = ? AND version = ?", node.ID, pol.ID, in.Version).First(&ver).Error; err != nil {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	delta := ver.Size - node.Size
	if !checkQuota(c, x, pol.ID, delta) {
		return
	}
	// 恢复前禁止该文件旧编辑器的延迟保存回调覆盖恢复结果
	blockOfficeActiveKeys(cbKeyLocal(pol.ID, vp), docKeyFor(pol.ID, vp, node.ModTime.UnixMilli()))
	var beforeMax int
	model.DB.Model(&model.FileVersion{}).Select("COALESCE(MAX(version), 0)").
		Where("node_id = ? AND policy_id = ?", node.ID, pol.ID).Scan(&beforeMax)
	if err := md.RestoreVersionAt(vp, ver.BlobHash, ver.Size, x.user.ID); err != nil {
		dto.Fail(c, 400, "恢复失败："+err.Error())
		return
	}
	if delta != 0 {
		adjustPolicyUsage(x.user.ID, pol.ID, delta)
	}
	touchPolicyUsage(pol.ID)
	emitFileEvent(middleware.CurrentUser(c), "file.restore", in.PolicyID, vp, webhookBase(vp), map[string]interface{}{"version": ver.Version})
	var versions []model.FileVersion
	model.DB.Where("node_id = ? AND policy_id = ?", node.ID, pol.ID).Order("version DESC").Find(&versions)
	archivedVersion := 0
	for i := range versions {
		versions[i].Path = vp
		if i == 0 && versions[i].Version > beforeMax {
			archivedVersion = versions[i].Version
		}
	}
	dto.OK(c, gin.H{
		"version": ver.Version, "path": vp,
		"archivedVersion": archivedVersion,
		"latestVersion": func() int {
			if len(versions) > 0 {
				return versions[0].Version
			}
			return 0
		}(),
		"versions": versions,
	})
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
	vp, err := fscore.Clean(in.Path)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	var pol model.Policy
	if err := model.DB.First(&pol, in.PolicyID).Error; err != nil || !policyUsable(x.user, x.group, &pol) {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	d, derr := h.Fs.DriverFor(&pol, x.user)
	if derr != nil {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	md := fscore.MetaOf(d)
	if md == nil {
		if pol.Type == "local" || pol.Type == "builtin" {
			dto.Fail(c, 400, "版本下载仅支持本地对象存储")
			return
		}
		cloudDownloadFileVersion(c, x, &pol, d, vp, in.Version)
		return
	}
	node, nerr := md.NodeAt(vp)
	if nerr != nil || node == nil || node.IsDir {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	var ver model.FileVersion
	if err := model.DB.Where("node_id = ? AND policy_id = ? AND version = ?", node.ID, pol.ID, in.Version).First(&ver).Error; err != nil {
		dto.Fail(c, 404, "版本不存在")
		return
	}
	f, err := fscore.OpenBlob(pol.RootPath, ver.BlobHash)
	if err != nil {
		dto.Fail(c, 404, "版本文件已丢失")
		return
	}
	defer f.Close()
	name := baseOf(vp)
	rc := wrapThrottle(f, x.group.DownloadSpeedKB)
	serveSafeContent(c, name, ver.CreatedAt, rc, true)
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
