package handler

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/authz"
	"cloudpan/internal/config"
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

type AdminHandler struct{ Site *SiteHandler }

// ---- 仪表盘 ----

func (h *AdminHandler) Dashboard(c *gin.Context) {
	var users, shares, policies, recycle int64
	model.DB.Model(&model.User{}).Count(&users)
	model.DB.Model(&model.Share{}).Count(&shares)
	model.DB.Model(&model.Policy{}).Count(&policies)
	model.DB.Model(&model.RecycleItem{}).Count(&recycle)
	// 全站用量按已挂载存储的真实占用汇总，不再读取 users.used_bytes：
	// used_bytes 是用于用户个人配额记账的增量字段，管理员上传/历史文件以及存在活跃云盘策略时
	// 可能与实际磁盘占用不一致（例如管理员的 C 盘实际 107GB，used_bytes 仍为 1.4GB）。
	var pols []model.Policy
	model.DB.Order("letter").Find(&pols)
	var localLogical, physicalSum, cloudUsed int64
	for i := range pols {
		used, _ := policyUsageSnapshot(h.Site, &pols[i], false)
		if pols[i].Type == "local" {
			localLogical += used
			physicalSum += fscore.PhysicalUsageWithStaging(&pols[i])
		} else {
			cloudUsed += used
		}
	}
	usedSum := localLogical + cloudUsed
	// 最近 7 天新增用户
	var weekUsers int64
	model.DB.Model(&model.User{}).Where("created_at >= ?", time.Now().AddDate(0, 0, -7)).Count(&weekUsers)
	edition := "community"
	if h.Site != nil && h.Site.Cfg != nil && h.Site.Cfg.Edition != "" {
		edition = h.Site.Cfg.Edition
	}
	dto.OK(c, gin.H{
		"users": users, "shares": shares, "policies": policies, "recycle": recycle,
		"usedBytes": usedSum, "logicalBytes": localLogical, "physicalBytes": physicalSum,
		"cloudBytes": cloudUsed, "weekUsers": weekUsers, "serverTime": nowUnix(),
		"edition": edition, "version": Version,
	})
}

// ---- 用户管理 ----

// userOut 用户管理输出：附带新权限表来源（denies=个人禁用，grants=管理员单独授权）与最终有效权限。
type userOut struct {
	model.User
	Denies    []string            `json:"denies"`
	Grants    []string            `json:"grants"`
	Effective authz.AllowedAccess `json:"effective"`
}

func wrapUserOut(u model.User) userOut {
	d := authz.DetailOfUser(&u)
	return userOut{User: u, Denies: d.Denies, Grants: d.Grants, Effective: d.Effective}
}

func (h *AdminHandler) UserList(c *gin.Context) {
	var in dto.PageIn
	_ = c.ShouldBindQuery(&in)
	offset, limit := in.Normalize()
	q := model.DB.Model(&model.User{})
	if in.Keyword != "" {
		q = q.Where("username LIKE ? OR nickname LIKE ? OR email LIKE ?", "%"+in.Keyword+"%", "%"+in.Keyword+"%", "%"+in.Keyword+"%")
	}
	var total int64
	q.Count(&total)
	var items []model.User
	q.Order("id").Offset(offset).Limit(limit).Find(&items)
	out := make([]userOut, 0, len(items))
	for _, u := range items {
		out = append(out, wrapUserOut(u))
	}
	dto.OK(c, dto.PageOut{Total: total, Items: out})
}

func (h *AdminHandler) UserCreate(c *gin.Context) {
	var in struct {
		Username string `json:"username" binding:"required,min=2,max=32"`
		Password string `json:"password" binding:"required,min=6,max=64"`
		Nickname string `json:"nickname"`
		Role     string `json:"role"`
		GroupID  uint   `json:"groupId"`
		QuotaMB  int64  `json:"quotaMB"` // <0=随组（默认） 0=不限量 >0=专属上限(MB)
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if msg := validNewUsername(in.Username); msg != "" {
		dto.Fail(c, 400, msg)
		return
	}
	var n int64
	model.DB.Model(&model.User{}).Where("username = ?", in.Username).Count(&n)
	if n > 0 {
		dto.Fail(c, 400, "用户名已存在")
		return
	}
	if in.Role != "admin" && in.Role != "user" {
		in.Role = "user"
	}
	if in.GroupID == 0 {
		var g model.UserGroup
		model.DB.Where("is_default = ?", true).First(&g)
		in.GroupID = g.ID
	}
	quotaMB := normalizeQuotaMB(in.QuotaMB)
	u := model.User{Username: in.Username, PasswordHash: hashPassword(in.Password),
		Nickname: orDefault(in.Nickname, in.Username), Role: in.Role, GroupID: in.GroupID, QuotaMB: quotaMB}
	if err := model.DB.Create(&u).Error; err != nil {
		dto.Fail(c, 500, "创建失败")
		return
	}
	middleware.Audit(c, "admin", "创建用户 "+in.Username)
	dto.OK(c, wrapUserOut(u))
}

func (h *AdminHandler) UserUpdate(c *gin.Context) {
	var in struct {
		Nickname *string `json:"nickname"`
		Role     *string `json:"role"`
		GroupID  *uint   `json:"groupId"`
		Disabled *bool   `json:"disabled"`
		QuotaMB  *int64  `json:"quotaMB"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var u model.User
	if err := model.DB.First(&u, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "用户不存在")
		return
	}
	// 自我保护：管理员不能修改自己的角色/禁用状态（对齐 UserDelete 的「不能删除自己」）。
	// 唯一的 admin 把自己降权或禁用后，管理台将无人可进、无人能改回；
	// 昵称/用户组/配额/应用权限不构成锁死风险，仍允许自改。
	if u.ID == middleware.CurrentUser(c).ID {
		if (in.Role != nil && *in.Role != "admin") || (in.Disabled != nil && *in.Disabled) {
			dto.Fail(c, 400, "不能修改自己的角色或禁用状态（请由其他管理员操作）")
			return
		}
	}
	up := map[string]interface{}{}
	if in.Nickname != nil {
		up["nickname"] = *in.Nickname
	}
	if in.Role != nil && (*in.Role == "admin" || *in.Role == "user") {
		up["role"] = *in.Role
	}
	if in.GroupID != nil {
		up["group_id"] = *in.GroupID
	}
	if in.Disabled != nil {
		up["disabled"] = *in.Disabled
	}
	if in.QuotaMB != nil {
		up["quota_mb"] = normalizeQuotaMB(*in.QuotaMB)
	}
	if len(up) > 0 {
		model.DB.Model(&u).Updates(up)
		model.DB.First(&u, c.Param("id"))
	}
	middleware.Audit(c, "admin", "更新用户 "+u.Username)
	dto.OK(c, wrapUserOut(u))
}

func (h *AdminHandler) UserResetPassword(c *gin.Context) {
	var in struct {
		Password string `json:"password" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var u model.User
	if err := model.DB.First(&u, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "用户不存在")
		return
	}
	// 令牌版本自增：重置密码后该用户全部旧 JWT 立即失效
	model.DB.Model(&u).Updates(map[string]interface{}{
		"password_hash": hashPassword(in.Password),
		"token_ver":     u.TokenVer + 1,
	})
	middleware.Audit(c, "admin", "重置用户密码 "+u.Username)
	dto.OK(c, nil)
}

func (h *AdminHandler) UserDelete(c *gin.Context) {
	me := middleware.CurrentUser(c)
	id, _ := strconv.Atoi(c.Param("id"))
	if uint(id) == me.ID {
		dto.Fail(c, 400, "不能删除自己")
		return
	}
	var u model.User
	if err := model.DB.First(&u, id).Error; err != nil {
		dto.Fail(c, 404, "用户不存在")
		return
	}
	if u.Role == "admin" {
		dto.Fail(c, 400, "不能删除管理员账号")
		return
	}
	// 先清理该用户全部文件（本地隔离目录、云盘个人隔离目录、回收站、上传临时文件等），
	// 清理失败则不删除账号，避免产生“账号已删但文件残留”或误删
	if err := h.purgeUserAccountData(&u); err != nil {
		dto.Fail(c, 500, "清理用户文件失败，账号未删除："+err.Error())
		return
	}
	middleware.Audit(c, "admin", "删除用户 "+u.Username+" 并清理其全部文件")
	dto.OK(c, nil)
}

// ---- 用户组 ----

// groupOut 用户组管理输出：权限来自显式授权表（core/plugins/policyIds）。
type groupOut struct {
	model.UserGroup
	Core         []string                 `json:"core"`
	Plugins      []string                 `json:"plugins"`
	PolicyIDs    []uint                   `json:"policyIds"`
	PolicyQuotas []model.GroupPolicyQuota `json:"policyQuotas"`
}

func wrapGroupOut(g model.UserGroup) groupOut {
	snap := model.AccessSnapshotOfGroup(g.ID)
	core := make([]string, 0, len(snap.Core))
	for _, k := range snap.Core {
		core = append(core, strings.TrimPrefix(k, "core:"))
	}
	return groupOut{UserGroup: g, Core: core, Plugins: snap.Plugins, PolicyIDs: snap.PolicyIDs, PolicyQuotas: model.GroupPolicyQuotasOf(g.ID)}
}

func (h *AdminHandler) GroupList(c *gin.Context) {
	var items []model.UserGroup
	model.DB.Order("id").Find(&items)
	out := make([]groupOut, 0, len(items))
	for _, g := range items {
		out = append(out, wrapGroupOut(g))
	}
	dto.OK(c, out)
}

func (h *AdminHandler) GroupSave(c *gin.Context) {
	var in struct {
		ID                   uint   `json:"id"`
		Name                 string `json:"name" binding:"required"`
		QuotaMB              int64  `json:"quotaMB"`
		AllowShare           bool   `json:"allowShare"`
		AllowWebdav          bool   `json:"allowWebdav"`
		AllowArchive         bool   `json:"allowArchive"`
		AllowOffline         bool   `json:"allowOffline"`
		ShareAllowDownload   bool   `json:"shareAllowDownload"`
		ReadOnly             bool   `json:"readOnly"`
		DownloadSpeedKB      int64  `json:"downloadSpeedKB"`
		RecycleRetentionDays int    `json:"recycleRetentionDays"`
		KeepVersions         int    `json:"keepVersions"`
		VersionRetentionDays int    `json:"versionRetentionDays"`
		IsDefault            bool   `json:"isDefault"`
		Remark               string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if in.ID == 0 {
		g := model.UserGroup{Name: in.Name, QuotaMB: in.QuotaMB, AllowShare: in.AllowShare,
			AllowWebdav: in.AllowWebdav, AllowArchive: in.AllowArchive, AllowOffline: in.AllowOffline,
			ShareAllowDownload: in.ShareAllowDownload, ReadOnly: in.ReadOnly, DownloadSpeedKB: in.DownloadSpeedKB,
			RecycleRetentionDays: in.RecycleRetentionDays, KeepVersions: in.KeepVersions,
			VersionRetentionDays: in.VersionRetentionDays, IsDefault: in.IsDefault, Remark: in.Remark}
		if err := model.DB.Create(&g).Error; err != nil {
			dto.Fail(c, 400, "名称重复或参数错误")
			return
		}
		// 新用户组默认没有任何存储/应用权限，必须管理员在权限矩阵显式勾选。
		model.BumpAccessVersion()
		middleware.Audit(c, "admin", "保存用户组 "+in.Name)
		middleware.InvalidateGroupCache()
		dto.OK(c, wrapGroupOut(g))
		return
	}
	if err := model.DB.Model(&model.UserGroup{}).Where("id = ?", in.ID).Updates(map[string]interface{}{
		"name": in.Name, "quota_mb": in.QuotaMB, "allow_share": in.AllowShare,
		"allow_webdav": in.AllowWebdav, "allow_archive": in.AllowArchive, "allow_offline": in.AllowOffline,
		"share_allow_download": in.ShareAllowDownload, "read_only": in.ReadOnly, "download_speed_kb": in.DownloadSpeedKB,
		"recycle_retention_days": in.RecycleRetentionDays,
		"keep_versions":          in.KeepVersions, "version_retention_days": in.VersionRetentionDays,
		"is_default": in.IsDefault, "remark": in.Remark,
	}).Error; err != nil {
		log.Printf("[CloudPan] 保存用户组 %s(id=%d) 失败: %v", in.Name, in.ID, err)
		dto.Fail(c, 400, "保存失败")
		return
	}
	model.BumpGroupUsersPermVersion(in.ID)
	model.BumpAccessVersion()
	middleware.InvalidateGroupCache()
	middleware.Audit(c, "admin", "保存用户组 "+in.Name)
	var g model.UserGroup
	model.DB.First(&g, in.ID)
	dto.OK(c, wrapGroupOut(g))
}

func (h *AdminHandler) GroupDelete(c *gin.Context) {
	var n int64
	model.DB.Model(&model.User{}).Where("group_id = ?", c.Param("id")).Count(&n)
	if n > 0 {
		dto.Fail(c, 400, "仍有用户属于该组")
		return
	}
	var gid uint
	_, _ = fmt.Sscanf(c.Param("id"), "%d", &gid)
	model.DB.Delete(&model.UserGroup{}, c.Param("id"))
	model.DB.Where("group_id = ?", gid).Delete(&model.GroupAppAccess{})
	model.DB.Where("group_id = ?", gid).Delete(&model.GroupPolicyAccess{})
	model.BumpAccessVersion()
	middleware.InvalidateGroupCache()
	dto.OK(c, nil)
}

// ---- 存储策略 ----

type policyIn struct {
	Name     string            `json:"name" binding:"required"`
	Letter   string            `json:"letter" binding:"required"`
	Type     string            `json:"type" binding:"required"`
	RootPath string            `json:"rootPath"`
	Options  map[string]string `json:"options"`
	// QuotaGB 分区标称大小（GB）：0=自动（本地盘取根目录所在分区真实大小）
	QuotaGB int64 `json:"quotaGB"`
}

// 云盘策略的敏感选项：只写不回显，管理端列表仅返回是否已设置（secretOptions）
var policySecretOptionKeys = map[string]bool{
	"client_secret": true, "refresh_token": true, "access_token": true, "cookie": true,
}

func splitPolicyOptions(opts map[string]string) (map[string]string, []string) {
	pub := map[string]string{}
	set := []string{}
	for k, v := range opts {
		if policySecretOptionKeys[k] {
			if strings.TrimSpace(v) != "" {
				set = append(set, k)
			}
			continue
		}
		pub[k] = v
	}
	sort.Strings(set)
	return pub, set
}

// mergePolicyOptions 合并策略选项：敏感项留空/缺省表示保持原值，非敏感项按提交覆盖。
func mergePolicyOptions(existing, incoming map[string]string) map[string]string {
	out := make(map[string]string, len(existing)+len(incoming))
	for k, v := range existing {
		out[k] = v
	}
	for k, v := range incoming {
		if policySecretOptionKeys[k] {
			if strings.TrimSpace(v) != "" {
				out[k] = v
			}
			continue
		}
		out[k] = v
	}
	return out
}

// policyUsageSnapshot 返回单个存储策略当前的真实已用/总容量。
// 本地盘按根目录实际文件重算（默认 10 分钟缓存，仍由文件变更 touch 主动失效）；
// 云盘调用驱动 Quota() 取整盘用量，接口失败时回退到最近一次落库值，避免仪表盘整体失败。
// 仪表盘“全站用量”和存储概览必须共用此口径，避免两处数字不一致。
func policyUsageSnapshot(site *SiteHandler, p *model.Policy, forceRefresh bool) (used, total int64) {
	if p == nil {
		return 0, 0
	}
	if p.Type == "local" {
		if forceRefresh || p.UsageAt == nil || time.Since(*p.UsageAt) > 10*time.Minute {
			if site != nil && site.Fs != nil {
				_ = recalcLocalPolicyUsage(site.Fs, p)
			}
		}
		if p.QuotaBytes > 0 {
			total = p.QuotaBytes
		} else {
			total = fscore.StatfsTotalBytes(p.RootPath)
		}
		return p.UsageBytes, total
	}
	if site != nil && site.Fs != nil {
		if d, err := site.Fs.DriverFor(p, nil); err == nil {
			if u, t, qerr := d.Quota(); qerr == nil {
				return u, t
			}
		}
	}
	return p.UsageBytes, p.QuotaBytes
}

func (h *AdminHandler) PolicyList(c *gin.Context) {
	var items []model.Policy
	model.DB.Order("letter").Find(&items)
	forceRefresh := c.Query("refresh") == "1" || c.Query("refresh") == "true"
	// admin 专用 DTO：options 只含非敏感字段，敏感项仅给 secretOptions 标记
	out := make([]gin.H, 0, len(items))
	for i := range items {
		p := &items[i]
		used, total := policyUsageSnapshot(h.Site, p, forceRefresh)
		var physical int64
		if p.Type == "local" {
			physical = fscore.PhysicalUsageWithStaging(p)
		}

		pubOpts, secretSet := splitPolicyOptions(map[string]string(p.Opts()))
		out = append(out, gin.H{
			"id": p.ID, "name": p.Name, "letter": p.Letter, "type": p.Type,
			"rootPath": p.RootPath, "options": pubOpts, "secretOptions": secretSet, "status": p.Status,
			"statusMsg": p.StatusMsg, "usageBytes": used, "physicalBytes": physical,
			"quotaBytes": p.QuotaBytes, "totalBytes": total, "createdAt": p.CreatedAt,
		})
	}
	dto.OK(c, out)
}

func validatePolicyConfig(pType, optsJSON string) error {
	if pType != "aliyun" {
		return nil
	}
	o := map[string]string{}
	if strings.TrimSpace(optsJSON) != "" {
		_ = json.Unmarshal([]byte(optsJSON), &o)
	}
	mode := strings.ToLower(strings.TrimSpace(o["auth_mode"]))
	if mode == "" {
		if strings.TrimSpace(o["client_id"]) != "" && strings.TrimSpace(o["client_secret"]) != "" {
			mode = "direct"
		} else {
			mode = "public"
		}
	}
	if mode == "direct" {
		if strings.TrimSpace(o["client_id"]) == "" || strings.TrimSpace(o["client_secret"]) == "" {
			return fmt.Errorf("阿里云盘「自建应用直连」模式需要填写 ClientID 和 ClientSecret")
		}
		if strings.TrimSpace(o["refresh_token"]) == "" {
			return fmt.Errorf("阿里云盘直连模式需要先完成扫码授权或粘贴 refresh_token")
		}
		return nil
	}
	if strings.TrimSpace(o["refresh_token"]) == "" {
		return fmt.Errorf("阿里云盘「公共授权」模式需要填写 refresh_token（可用 AList/OpenList 扫码授权获取）")
	}
	return nil
}

func (h *AdminHandler) PolicyCreate(c *gin.Context) {
	var in policyIn
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if in.Type == "builtin" {
		dto.Fail(c, 400, "内置存储类型由系统管理，不可手工创建")
		return
	}
	u := middleware.CurrentUser(c)
	opts := "{}"
	if in.Options != nil {
		opts = marshalOpts(mergePolicyOptions(nil, in.Options))
	}
	if err := validatePolicyConfig(in.Type, opts); err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	rootPath := strings.TrimSpace(in.RootPath)
	if in.Type == "local" {
		dataDir := h.adminDataDir()
		if rootPath == "" {
			// 不填写时使用项目根目录 storage 下的默认绝对路径
			rootPath = config.DefaultLocalDiskRoot(dataDir, sanitizeStorageLetter(in.Letter))
		}
		cleaned, verr := validateLocalRootPath(rootPath, dataDir, 0)
		if verr != nil {
			dto.Fail(c, 400, verr.Error())
			return
		}
		rootPath = cleaned
	}
	p := model.Policy{Name: in.Name, Letter: in.Letter, Type: in.Type, RootPath: rootPath, Options: opts, CreatedBy: u.ID, QuotaBytes: quotaBytesFromGB(in.QuotaGB)}
	if err := model.DB.Create(&p).Error; err != nil {
		// 唯一约束冲突（盘符重复）给出友好提示，避免把原始 SQLite 报错直接抛给前端
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "constraint") {
			dto.Fail(c, 400, "虚拟盘符已被占用，请更换")
			return
		}
		dto.Fail(c, 400, "创建存储策略失败："+err.Error())
		return
	}
	middleware.Audit(c, "admin", "挂载存储 "+p.Name)
	dto.OK(c, p)
}

func (h *AdminHandler) PolicyUpdate(c *gin.Context) {
	var p model.Policy
	if err := model.DB.First(&p, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "策略不存在")
		return
	}
	if p.Type == "builtin" {
		dto.Fail(c, 400, "内置策略由系统管理，不可修改")
		return
	}
	var in policyIn
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	opts := p.Options
	if in.Options != nil {
		existing := map[string]string{}
		if len(p.Options) > 0 {
			_ = json.Unmarshal([]byte(p.Options), &existing)
		}
		opts = marshalOpts(mergePolicyOptions(existing, in.Options))
	}
	if err := validatePolicyConfig(p.Type, opts); err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	updates := map[string]interface{}{
		"name": in.Name, "letter": in.Letter, "options": opts,
		"status":      orDefault(c.Query("status"), p.Status),
		"quota_bytes": quotaBytesFromGB(in.QuotaGB),
	}
	if p.Type == "local" {
		dataDir := h.adminDataDir()
		newRoot := strings.TrimSpace(in.RootPath)
		if newRoot == "" {
			newRoot = p.RootPath
		}
		cleaned, verr := validateLocalRootPath(newRoot, dataDir, p.ID)
		if verr != nil {
			dto.Fail(c, 400, verr.Error())
			return
		}
		oldRoot := filepath.Clean(p.RootPath)
		if rv, e := resolveStoragePath(oldRoot); e == nil {
			oldRoot = rv
		}
		if !sameStoragePath(oldRoot, cleaned) {
			var nodeCnt, blobCnt int64
			model.DB.Model(&model.FsNode{}).Where("policy_id = ?", p.ID).Count(&nodeCnt)
			model.DB.Model(&model.BlobObject{}).Where("policy_id = ?", p.ID).Count(&blobCnt)
			if nodeCnt > 0 || blobCnt > 0 {
				dto.Fail(c, 400, "该本地存储已有数据，不能直接修改根目录；请新建存储策略并迁移数据，避免原有文件失联")
				return
			}
			updates["root_path"] = cleaned
		}
	}
	model.DB.Model(&p).Updates(updates)
	h.Site.Fs.Invalidate(p.ID)
	_ = model.DB.First(&p, c.Param("id")).Error
	dto.OK(c, p)
}

func (h *AdminHandler) PolicyToggle(c *gin.Context) {
	var p model.Policy
	if err := model.DB.First(&p, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "策略不存在")
		return
	}
	if p.Type == "builtin" {
		dto.Fail(c, 400, "内置策略由系统管理，不可停用")
		return
	}
	var in struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	// status 只接受人工可设置的两个值：error 是探测写入的系统状态，
	// 手动置成 error/其它值会污染探测语义（探测循环按 status 判活）
	if in.Status != "active" && in.Status != "disabled" {
		dto.Fail(c, 400, "status 仅支持 active/disabled（error 为系统探测状态，不可手动设置）")
		return
	}
	model.DB.Model(&p).UpdateColumn("status", in.Status)
	h.Site.Fs.Invalidate(p.ID)
	dto.OK(c, p)
}

func (h *AdminHandler) PolicyDelete(c *gin.Context) {
	var p model.Policy
	if err := model.DB.First(&p, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "策略不存在")
		return
	}
	if p.Type == "builtin" {
		dto.Fail(c, 400, "内置策略由系统管理，不可删除")
		return
	}
	var n int64
	model.DB.Model(&model.Share{}).Where("policy_id = ?", p.ID).Count(&n)
	if n > 0 {
		dto.Fail(c, 400, "存在关联分享，请先取消")
		return
	}
	// 用户共享（UserShare）也引用 policy_id：删除前一并检查，避免留下悬空引用
	var un int64
	model.DB.Model(&model.UserShare{}).Where("policy_id = ?", p.ID).Count(&un)
	if un > 0 {
		dto.Fail(c, 400, "存在关联的用户共享，请先取消")
		return
	}
	model.DB.Where("policy_id = ?", p.ID).Delete(&model.PolicyUsage{})
	model.DB.Where("policy_id = ?", p.ID).Delete(&model.GroupPolicyAccess{})
	model.DB.Delete(&p)
	if h.Site != nil && h.Site.Fs != nil {
		h.Site.Fs.Invalidate(p.ID)
	}
	middleware.Audit(c, "admin", "卸载存储 "+p.Name)
	dto.OK(c, nil)
}

// ---- 站点设置 ----

// AdminSettingsView 管理端设置视图：只返回公开可编辑项；敏感项只告诉前端是否已设置，
// 永不把明文/密文/内部键（VAPID 私钥、旧 ONLYOFFICE 密钥等）下发浏览器。
type AdminSettingsView struct {
	Values  map[string]string `json:"values"`
	Secrets map[string]bool   `json:"secrets"`
}

// siteSettingKeys 允许通过管理接口写入的公开站点设置键白名单（敏感键单列）。
// 不再包含旧 ONLYOFFICE 设置与更新仓库/直链配置：前者已迁移到 Office 编辑器插件配置，
// 后者由公开版更新器固定读取公开 GitHub 仓库。
var siteSettingKeys = map[string]bool{
	"site_name": true, "announcement": true, "site_theme": true, "public_url": true,
	"register_open": true, "register_invite_code": true, "guest_login": true,
	"register_email_verify": true, "email_2fa_enabled": true,
	"demo_share": true, "standalone_apps": true, "wallpaper_catalog": true, "brand_logo": true,
	"video_transcode": true, "webdav_enabled": true, "totp_enforce": true, "s3_enabled": true,
	"notify_webhook_url":   true,
	"notify_email_enabled": true, "notify_email_host": true, "notify_email_port": true,
	"notify_email_user": true, "notify_email_from": true, "notify_email_to": true,
}

// 敏感设置：只写不回显；前端提交非空值表示覆盖，提交空串表示清除。
var siteSettingSecretKeys = map[string]bool{
	"notify_webhook_token": true,
	"notify_email_pass":    true,
	// 更新下载代理前缀可能包含 http://user:pass@example.com 凭据：按敏感项加密保存、不回显
	"update_proxy": true,
}

func buildAdminSettingsView() AdminSettingsView {
	all := GetSiteSettings()
	v := AdminSettingsView{Values: map[string]string{}, Secrets: map[string]bool{}}
	for k := range siteSettingKeys {
		if siteSettingSecretKeys[k] {
			continue
		}
		if x, ok := all[k]; ok {
			v.Values[k] = x
		}
	}
	for k := range siteSettingSecretKeys {
		v.Secrets[k] = strings.TrimSpace(all[k]) != ""
	}
	return v
}

func (h *AdminHandler) SettingsGet(c *gin.Context) {
	dto.OK(c, buildAdminSettingsView())
}

func (h *AdminHandler) SettingsSet(c *gin.Context) {
	var in map[string]string
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	// 先整批校验再落库：命中未知键时不做任何写入，避免半批生效
	for k := range in {
		if !siteSettingKeys[k] && !siteSettingSecretKeys[k] {
			dto.Fail(c, 400, "不支持的设置项: "+k)
			return
		}
	}
	// 开启依赖邮件的功能前先做整批预检（包含同批提交的 SMTP 授权码），避免开关已开但无法发信。
	prospective := GetSiteSettings()
	for k, v := range in {
		if siteSettingSecretKeys[k] {
			if v == "" {
				prospective[k] = ""
			} else {
				prospective[k] = v
			}
		} else {
			prospective[k] = v
		}
	}
	if (prospective["register_email_verify"] == "true" || prospective["email_2fa_enabled"] == "true") && !smtpConfigured(prospective) {
		dto.Fail(c, 400, "开启邮箱验证注册或邮箱二次认证前，请先填写并保存完整的 SMTP 服务器、账号和授权码")
		return
	}
	for k, v := range in {
		if siteSettingSecretKeys[k] {
			// 空串 = 清除；非空值落库前统一密封（密文幂等透传）
			if v == "" {
				model.DB.Save(&model.SiteSetting{Key: k, Value: ""})
				continue
			}
			v = sealSecret(v)
			if v == "" {
				dto.Fail(c, 500, "敏感设置加密失败，未保存")
				return
			}
		}
		model.DB.Save(&model.SiteSetting{Key: k, Value: v})
	}
	middleware.Audit(c, "admin", "更新站点设置")
	InvalidateSiteSettings() // 立即失效读缓存，保证返回与下次读取都是新值
	dto.OK(c, buildAdminSettingsView())
}

// ---- 审计日志 / 任务 ----

func (h *AdminHandler) LogList(c *gin.Context) {
	total, items := queryAuditLogs(c, nil, false)
	dto.OK(c, dto.PageOut{Total: total, Items: items})
}

// NotificationRecord 通知记录（含软清除），供管理员审计
type NotificationRecord struct {
	ID        uint      `json:"id"`
	UserID    uint      `json:"userId"`
	Username  string    `json:"username"`
	Audience  string    `json:"audience"` // user=仅接收者本人可见 | admin=管理员专属
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Read      bool      `json:"read"`
	Cleared   bool      `json:"cleared"`
	CreatedAt time.Time `json:"createdAt"`
}

// NotificationList 全站通知记录（含已软清除的，审计用）；keyword 匹配类型/标题/内容/用户名
// 注意：不用 JOIN+Select(*, users.username) 扫进内嵌 struct——实测该写法会把 cleared 列误映射为 true。
// 改为直接查通知（扫描可靠，同 /api/notify），再批量取用户名在 Go 里拼装。
func (h *AdminHandler) NotificationList(c *gin.Context) {
	var in dto.PageIn
	_ = c.ShouldBindQuery(&in)
	offset, limit := in.Normalize()
	kw := in.Keyword
	q := model.DB.Model(&model.Notification{})
	if kw != "" {
		// 用户名匹配：先查出命中的用户 ID，再并入通知字段 LIKE 条件
		var uids []uint
		model.DB.Model(&model.User{}).Where("username LIKE ?", "%"+kw+"%").Pluck("id", &uids)
		if len(uids) == 0 {
			uids = []uint{0} // 空集占位，使 IN 恒假
		}
		q = q.Where("(type LIKE ? OR title LIKE ? OR content LIKE ? OR user_id IN ?)",
			"%"+kw+"%", "%"+kw+"%", "%"+kw+"%", uids)
	}
	if c.Query("cleared") == "true" {
		q = q.Where("cleared = ?", true)
	}
	if audience := strings.TrimSpace(c.Query("audience")); audience == model.NotificationAudienceUser || audience == model.NotificationAudienceAdmin {
		q = q.Where("COALESCE(NULLIF(audience, ''), ?) = ?", model.NotificationAudienceUser, audience)
	}
	var total int64
	q.Count(&total)
	var items []model.Notification
	q.Order("id DESC").Offset(offset).Limit(limit).Find(&items)
	// 批量取本页涉及的用户名
	uidSet := map[uint]struct{}{}
	for _, n := range items {
		uidSet[n.UserID] = struct{}{}
	}
	userMap := map[uint]string{}
	if len(uidSet) > 0 {
		uidSlice := make([]uint, 0, len(uidSet))
		for id := range uidSet {
			uidSlice = append(uidSlice, id)
		}
		var users []model.User
		model.DB.Where("id IN ?", uidSlice).Find(&users)
		for _, u := range users {
			userMap[u.ID] = u.Username
		}
	}
	out := make([]NotificationRecord, 0, len(items))
	for _, n := range items {
		out = append(out, NotificationRecord{
			ID: n.ID, UserID: n.UserID, Username: userMap[n.UserID], Audience: notificationAudience(&n), Type: n.Type, Title: n.Title,
			Content: n.Content, Read: n.Read, Cleared: n.Cleared, CreatedAt: n.CreatedAt,
		})
	}
	dto.OK(c, dto.PageOut{Total: total, Items: out})
}

// LogExport 审计日志 CSV 导出（流式，最多 20000 条；支持 keyword 过滤）
func (h *AdminHandler) LogExport(c *gin.Context) {
	keyword := c.Query("keyword")
	const maxRows = 20000
	q := model.DB.Model(&model.AuditLog{})
	if keyword != "" {
		q = q.Where("username LIKE ? OR action LIKE ? OR detail LIKE ?", "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="audit-logs-%s.csv"`, time.Now().Format("20060102-150405")))
	// UTF-8 BOM：Excel 直接打开不乱码
	c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"时间", "用户", "操作", "详情", "IP"})
	w.Flush()
	const batchSize = 500
	var written int
	for offset := 0; offset < maxRows; offset += batchSize {
		var items []model.AuditLog
		q.Order("id DESC").Offset(offset).Limit(batchSize).Find(&items)
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			_ = w.Write([]string{
				it.CreatedAt.Format("2006-01-02 15:04:05"),
				it.Username, it.Action, it.Detail, it.IP,
			})
			written++
		}
		w.Flush()
		if len(items) < batchSize {
			break
		}
	}
	w.Flush()
	middleware.Audit(c, "log_export", fmt.Sprintf("导出审计日志 %d 条（keyword=%q）", written, keyword))
}

// AdminTaskRecord 管理员全站任务记录：任务原始字段 + 归属用户名。
type AdminTaskRecord struct {
	model.Task
	Username string `json:"username"`
}

// TaskList GET /api/admin/tasks — 管理员全站最近 100 条任务（含所有用户），供管理台与任务中心全站视图使用。
func (h *AdminHandler) TaskList(c *gin.Context) {
	var items []model.Task
	model.DB.Order("id DESC").Limit(100).Find(&items)
	uidSet := map[uint]struct{}{}
	for _, t := range items {
		uidSet[t.UserID] = struct{}{}
	}
	userMap := map[uint]string{}
	if len(uidSet) > 0 {
		ids := make([]uint, 0, len(uidSet))
		for id := range uidSet {
			ids = append(ids, id)
		}
		var users []model.User
		model.DB.Where("id IN ?", ids).Find(&users)
		for _, u := range users {
			userMap[u.ID] = u.Username
		}
	}
	out := make([]AdminTaskRecord, 0, len(items))
	for _, t := range items {
		out = append(out, AdminTaskRecord{Task: t, Username: userMap[t.UserID]})
	}
	dto.OK(c, out)
}

// ShareAudit 全站分享审计
func (h *AdminHandler) ShareAudit(c *gin.Context) {
	var in dto.PageIn
	_ = c.ShouldBindQuery(&in)
	offset, limit := in.Normalize()
	q := model.DB.Model(&model.Share{})
	if in.Keyword != "" {
		q = q.Where("name LIKE ?", "%"+in.Keyword+"%")
	}
	var total int64
	q.Count(&total)
	var items []model.Share
	q.Order("id DESC").Offset(offset).Limit(limit).Find(&items)
	// 附上分享者用户名
	out := make([]gin.H, 0, len(items))
	for _, s := range items {
		var u model.User
		model.DB.Select("username", "nickname").First(&u, s.UserID)
		out = append(out, gin.H{
			"id": s.ID, "name": s.Name, "isDir": s.IsDir, "owner": u.Nickname, "ownerName": u.Username,
			"hasPassword": s.PasswordHash != "", "views": s.Views, "downloads": s.Downloads,
			"allowDownload": s.AllowDownload, "expiresAt": s.ExpiresAt, "createdAt": s.CreatedAt,
		})
	}
	dto.OK(c, dto.PageOut{Total: total, Items: out})
}

func (h *AdminHandler) ShareDelete(c *gin.Context) {
	var sh model.Share
	// 先取 token 以清理加密分享的密文目录（sharedata/<token>/）
	_ = model.DB.First(&sh, c.Param("id")).Error
	model.DB.Delete(&model.Share{}, c.Param("id"))
	if sh.Token != "" {
		_ = os.RemoveAll(filepath.Join(h.Site.Cfg.Sub("sharedata"), filepath.Base(sh.Token)))
	}
	middleware.Audit(c, "admin", "管理员取消分享 #"+c.Param("id"))
	dto.OK(c, nil)
}

// UserShareAudit 站内用户共享审计。
// 与外链「分享审计」区分：站内共享把目录直接授权给目标（用户/组/所有人），无链接/提取码，
// 目标方登录后即在「共享」中随时可见可下载——这里列出全部授权关系 + 访问计数，供管理员排查与回收。
func (h *AdminHandler) UserShareAudit(c *gin.Context) {
	var in dto.PageIn
	_ = c.ShouldBindQuery(&in)
	offset, limit := in.Normalize()
	q := model.DB.Model(&model.UserShare{})
	if in.Keyword != "" {
		kw := "%" + in.Keyword + "%"
		q = q.Where("name LIKE ? OR path LIKE ?", kw, kw)
	}
	var total int64
	q.Count(&total)
	var items []model.UserShare
	q.Order("id DESC").Offset(offset).Limit(limit).Find(&items)

	// 批量取 属主 / 目标(用户|组) / 策略名，避免 N+1
	ownerIDs, tUserIDs, tGroupIDs, pIDs := []uint{}, []uint{}, []uint{}, []uint{}
	for _, s := range items {
		ownerIDs = append(ownerIDs, s.OwnerID)
		pIDs = append(pIDs, s.PolicyID)
		tt := s.TargetType
		if tt == "" {
			tt = "user"
		}
		if tt == "user" {
			tUserIDs = append(tUserIDs, s.TargetID)
		} else if tt == "group" {
			tGroupIDs = append(tGroupIDs, s.TargetID)
		}
	}
	owners := map[uint]model.User{}
	if len(ownerIDs) > 0 {
		var us []model.User
		model.DB.Where("id IN ?", ownerIDs).Find(&us)
		for _, u := range us {
			owners[u.ID] = u
		}
	}
	tUsers := map[uint]string{}
	if len(tUserIDs) > 0 {
		var us []model.User
		model.DB.Where("id IN ?", tUserIDs).Find(&us)
		for _, u := range us {
			tUsers[u.ID] = u.Username
		}
	}
	tGroups := map[uint]string{}
	if len(tGroupIDs) > 0 {
		var gs []model.UserGroup
		model.DB.Where("id IN ?", tGroupIDs).Find(&gs)
		for _, g := range gs {
			tGroups[g.ID] = g.Name
		}
	}
	polNames := map[uint]string{}
	if len(pIDs) > 0 {
		var ps []model.Policy
		model.DB.Where("id IN ?", pIDs).Find(&ps)
		for _, p := range ps {
			polNames[p.ID] = p.Name
			if p.Letter != "" {
				polNames[p.ID] += " (" + p.Letter + ":)"
			}
		}
	}
	out := make([]gin.H, 0, len(items))
	for _, s := range items {
		tt := s.TargetType
		if tt == "" {
			tt = "user"
		}
		targetName := "所有人"
		if tt == "user" {
			targetName = tUsers[s.TargetID]
			if targetName == "" {
				targetName = "#" + fmt.Sprint(s.TargetID)
			}
		} else if tt == "group" {
			targetName = tGroups[s.TargetID]
			if targetName == "" {
				targetName = "组#" + fmt.Sprint(s.TargetID)
			}
		}
		o := owners[s.OwnerID]
		out = append(out, gin.H{
			"id": s.ID, "name": s.Name, "path": s.Path, "perm": s.Perm,
			"policy": polNames[s.PolicyID],
			"owner":  o.Nickname, "ownerName": o.Username,
			"targetType": tt, "targetName": targetName,
			"views": s.Views, "downloads": s.Downloads,
			"createdAt": s.CreatedAt,
		})
	}
	dto.OK(c, dto.PageOut{Total: total, Items: out})
}

// UserShareCancel 管理员取消站内共享（与分享审计的取消分享对应）
func (h *AdminHandler) UserShareCancel(c *gin.Context) {
	model.DB.Delete(&model.UserShare{}, c.Param("id"))
	middleware.Audit(c, "admin", "管理员取消站内共享 #"+c.Param("id"))
	dto.OK(c, nil)
}

// ---- 辅助 ----

// normalizeQuotaMB 归一化个人配额输入：<0 → -1（随组），0 → 0（不限量），>0 封顶 1PB
func normalizeQuotaMB(mb int64) int64 {
	if mb < 0 {
		return -1
	}
	if mb > 1024*1024 { // 1PB
		return 1024 * 1024
	}
	return mb
}

// quotaBytesFromGB 分区标称大小（GB → 字节）：<=0 → 0（自动，本地盘取真实分区大小）；>0 封顶 1PB
func quotaBytesFromGB(gb int64) int64 {
	if gb <= 0 {
		return 0
	}
	const maxGB = 1024 * 1024 // 1PB
	if gb > maxGB {
		gb = maxGB
	}
	return gb << 30
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func marshalOpts(m map[string]string) string {
	b, _ := jsonMarshal(m)
	return string(b)
}
