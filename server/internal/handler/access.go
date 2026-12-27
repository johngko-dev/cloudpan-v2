package handler

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/apps"
	"cloudpan/internal/appstore"
	"cloudpan/internal/authz"
	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// AccessMe GET /api/access/me —— 当前用户统一有效权限（前端与后端共用同一份判定结果）。
func (h *SiteHandler) AccessMe(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	out := authz.AccessOf(u)
	dto.OK(c, out)
}

// SetMyAppDenied POST /api/me/apps/deny —— 普通用户仅在“组已授权/管理员已授权”范围内禁用或恢复应用。
func (h *SiteHandler) SetMyAppDenied(c *gin.Context) {
	u := middleware.CurrentUser(c)
	var in struct {
		AppID  string `json:"appId"`
		Denied bool   `json:"denied"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.AppID) == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	aid := strings.TrimSpace(in.AppID)
	kind := "plugin"
	key := aid
	if strings.HasPrefix(aid, "core:") {
		kind = "core"
		key = strings.TrimPrefix(aid, "core:")
		if apps.Find(key) == nil {
			dto.Fail(c, 400, "功能不存在")
			return
		}
	} else if _, err := appstore.DefaultGetInstalled(aid); err != nil {
		dto.Fail(c, 400, "应用不存在")
		return
	}
	if in.Denied {
		// 仅当组授权或管理员单独授权时才能个人禁用；本来就无权时直接拒绝。
		var ex model.UserAppException
		hasGrant := false
		if model.DB.Where("user_id = ? AND app_id = ? AND allow = ?", u.ID, aid, true).First(&ex).Error == nil {
			hasGrant = true
		}
		if !hasGrant && u.GroupID > 0 {
			var n int64
			model.DB.Model(&model.GroupAppAccess{}).Where("group_id = ? AND app_id = ? AND kind = ? AND allow = ?", u.GroupID, aid, kind, true).Count(&n)
			hasGrant = n > 0
		}
		if !hasGrant {
			dto.Fail(c, 403, "你当前没有该应用权限，无法再禁用")
			return
		}
	}
	if err := model.SetSelfAppDenied(u.ID, aid, in.Denied); err != nil {
		dto.Fail(c, 500, "保存失败")
		return
	}
	model.BumpUserPermVersion(u.ID)
	model.BumpAccessVersion()
	middleware.Audit(c, "access_self_deny", aid)
	dto.OK(c, authz.AccessOf(u))
}

func (h *AdminHandler) AccessMatrix(c *gin.Context) {
	core := make([]gin.H, 0, len(apps.Manifest))
	for _, def := range apps.Manifest {
		if _, mapped := model.LegacyPluginID(def.Key); mapped {
			continue // 已迁移为应用中心插件，不再在核心功能里重复出现
		}
		var row model.SystemApp
		on := def.DefaultEnabled
		if model.DB.Where("`key` = ?", def.Key).First(&row).Error == nil {
			on = row.Enabled
		}
		core = append(core, gin.H{"key": def.Key, "name": def.Name, "icon": def.Icon, "desc": def.Desc, "version": def.Version, "enabled": on})
	}
	installed, _ := appstore.Default.ListInstalled(false)
	instByID := map[string]appstore.InstalledView{}
	for _, it := range installed {
		instByID[it.AppID] = it
	}
	seenPlugin := map[string]bool{}
	plugins := make([]gin.H, 0)
	addPlugin := func(m appstore.Manifest) {
		if m.ID == "" || seenPlugin[m.ID] {
			return
		}
		seenPlugin[m.ID] = true
		it, installedOK := instByID[m.ID]
		st, msg := appstore.PluginNotInstalled, ""
		enabled := false
		if installedOK {
			st, msg = appstore.Default.PluginStatus(m.ID)
			enabled = it.Enabled
		}
		plugins = append(plugins, gin.H{"appId": m.ID, "name": m.Name, "summary": m.Summary, "icon": m.IconKey, "iconUrl": m.Icon,
			"version": m.Version, "installed": installedOK, "installedVersion": it.Version, "enabled": enabled,
			"status": st, "statusMessage": msg, "ready": st == appstore.PluginReady, "permissions": m.Permissions,
			"featureKey": m.FeatureKey, "devices": m.Devices, "mobilePortrait": m.MobilePortrait})
	}
	if appstore.Default != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		if cat, _, err := appstore.Default.FetchCatalog(ctx, false); err == nil {
			for _, e := range cat.Apps {
				addPlugin(e.Manifest())
			}
		}
		cancel()
	}
	for _, it := range installed {
		addPlugin(it.Manifest)
	}
	var policies []model.Policy
	model.DB.Order("letter").Find(&policies)
	polOut := make([]gin.H, 0, len(policies))
	for _, p := range policies {
		polOut = append(polOut, gin.H{"id": p.ID, "name": p.Name, "letter": p.Letter, "type": p.Type,
			"status": p.Status, "readOnly": p.ReadOnly, "isolated": p.Type != "local" && p.Type != "builtin"})
	}
	var groups []model.UserGroup
	model.DB.Order("id").Find(&groups)
	grpOut := make([]gin.H, 0, len(groups))
	for _, g := range groups {
		snap := model.AccessSnapshotOfGroup(g.ID)
		coreKeys := make([]string, 0, len(snap.Core))
		for _, k := range snap.Core {
			coreKeys = append(coreKeys, strings.TrimPrefix(k, "core:"))
		}
		grpOut = append(grpOut, gin.H{"id": g.ID, "name": g.Name, "isDefault": g.IsDefault, "remark": g.Remark,
			"core": coreKeys, "plugins": snap.Plugins, "policyIds": snap.PolicyIDs, "policyQuotas": model.GroupPolicyQuotasOf(g.ID)})
	}
	var users []model.User
	model.DB.Order("id").Find(&users)
	userOuts := make([]authz.UserAccessDetail, 0, len(users))
	for i := range users {
		userOuts = append(userOuts, authz.DetailOfUser(&users[i]))
	}
	dto.OK(c, gin.H{"core": core, "plugins": plugins, "policies": polOut, "groups": grpOut, "users": userOuts})
}

type groupAccessIn struct {
	Core         []string                 `json:"core"`
	Plugins      []string                 `json:"plugins"`
	PolicyIDs    []uint                   `json:"policyIds"`
	PolicyQuotas []model.GroupPolicyQuota `json:"policyQuotas"`
}

func (h *AdminHandler) GroupAccessSave(c *gin.Context) {
	var g model.UserGroup
	if err := model.DB.First(&g, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "用户组不存在")
		return
	}
	var in groupAccessIn
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	coreSeen := map[string]bool{}
	coreList := make([]string, 0, len(in.Core))
	for _, k := range in.Core {
		k = strings.TrimSpace(strings.TrimPrefix(k, "core:"))
		if k == "" || coreSeen[k] {
			continue
		}
		if apps.Find(k) == nil {
			dto.Fail(c, 400, "未知核心功能："+k)
			return
		}
		if _, mapped := model.LegacyPluginID(k); mapped {
			dto.Fail(c, 400, "核心功能 "+k+" 已迁移为应用中心插件，请改选插件授权")
			return
		}
		coreSeen[k] = true
		coreList = append(coreList, k)
	}
	pluginSeen := map[string]bool{}
	pluginList := make([]string, 0, len(in.Plugins))
	for _, pid := range in.Plugins {
		pid = strings.TrimSpace(pid)
		if pid == "" || pluginSeen[pid] {
			continue
		}
		var inst model.AppInstallation
		if err := model.DB.Where("app_id = ?", pid).First(&inst).Error; err != nil {
			dto.Fail(c, 400, "应用 "+pid+" 尚未安装，请先在应用中心安装后再授权")
			return
		}
		pluginSeen[pid] = true
		pluginList = append(pluginList, pid)
	}
	polSeen := map[uint]bool{}
	polList := make([]uint, 0, len(in.PolicyIDs))
	for _, pid := range in.PolicyIDs {
		if pid == 0 || polSeen[pid] {
			continue
		}
		var p model.Policy
		if err := model.DB.First(&p, pid).Error; err != nil {
			dto.Fail(c, 400, "存储策略不存在")
			return
		}
		polSeen[pid] = true
		polList = append(polList, pid)
	}
	// 分盘额度：兼容旧客户端（未传 policyQuotas 时保留该盘原有配置）；新客户端显式提交则校验并覆盖。
	oldQuotas := model.GroupPolicyQuotasOf(g.ID)
	oldMap := map[uint]model.GroupPolicyQuota{}
	for _, q := range oldQuotas {
		oldMap[q.PolicyID] = q
	}
	newMap := map[uint]model.GroupPolicyQuota{}
	if in.PolicyQuotas != nil {
		for _, q := range in.PolicyQuotas {
			if !polSeen[q.PolicyID] {
				dto.Fail(c, 400, "分盘额度对应的存储策略未授权")
				return
			}
			mode, bytes, ok := model.NormalizeGroupQuotaMode(q.Mode, q.Bytes)
			if !ok {
				dto.Fail(c, 400, "分盘额度无效（自定义上限必须大于 0）")
				return
			}
			newMap[q.PolicyID] = model.GroupPolicyQuota{PolicyID: q.PolicyID, Mode: mode, Bytes: bytes}
		}
	}
	quotaList := make([]model.GroupPolicyQuota, 0, len(polList))
	for _, pid := range polList {
		if q, ok := newMap[pid]; ok {
			quotaList = append(quotaList, q)
		} else if q, ok := oldMap[pid]; ok {
			quotaList = append(quotaList, q)
		} else {
			quotaList = append(quotaList, model.GroupPolicyQuota{PolicyID: pid, Mode: "default"})
		}
	}
	if err := model.SaveGroupAccessWithQuotas(g.ID, coreList, pluginList, quotaList); err != nil {
		dto.Fail(c, 500, "保存权限失败")
		return
	}
	model.BumpGroupUsersPermVersion(g.ID)
	model.BumpAccessVersion()
	middleware.InvalidateGroupCache()
	middleware.Audit(c, "group_access", g.Name)
	dto.OK(c, gin.H{"groupId": g.ID, "core": coreList, "plugins": pluginList, "policyIds": polList, "policyQuotas": quotaList, "permVersion": model.AccessPermVersion(nil)})
}

func validateAccessAppID(aid string) (kind string, ok bool) {
	if strings.HasPrefix(aid, "core:") {
		key := strings.TrimPrefix(aid, "core:")
		if apps.Find(key) == nil {
			return "", false
		}
		if _, mapped := model.LegacyPluginID(key); mapped {
			return "", false
		}
		return "core", true
	}
	var inst model.AppInstallation
	if err := model.DB.Where("app_id = ?", aid).First(&inst).Error; err != nil {
		return "", false
	}
	return "plugin", true
}

// UserAccessSave PUT /api/admin/users/:id/access —— 管理员保存个人禁用/单独允许例外。
func (h *AdminHandler) UserAccessSave(c *gin.Context) {
	var u model.User
	if err := model.DB.First(&u, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "用户不存在")
		return
	}
	var in struct {
		Grants []string `json:"grants"`
		Denies []string `json:"denies"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	norm := func(list []string) ([]string, bool) {
		out := make([]string, 0, len(list))
		seen := map[string]bool{}
		for _, raw := range list {
			aid := strings.TrimSpace(raw)
			if !strings.HasPrefix(aid, "core:") {
				if _, err := appstore.DefaultGetInstalled(aid); err != nil {
					return nil, false
				}
			}
			if !strings.HasPrefix(aid, "core:") {
				aid = aid
			}
			if _, ok := validateAccessAppID(aid); !ok || seen[aid] {
				continue
			}
			seen[aid] = true
			out = append(out, aid)
		}
		return out, true
	}
	grants, ok1 := norm(in.Grants)
	denies, ok2 := norm(in.Denies)
	if !ok1 || !ok2 {
		dto.Fail(c, 400, "应用尚未安装或不存在，无法设置例外")
		return
	}
	gset := map[string]bool{}
	for _, x := range grants {
		gset[x] = true
	}
	for _, x := range denies {
		if gset[x] {
			dto.Fail(c, 400, "同一应用不能同时允许和禁用")
			return
		}
	}
	if err := model.SaveUserAccess(u.ID, grants, denies); err != nil {
		dto.Fail(c, 500, "保存用户权限失败")
		return
	}
	model.BumpUserPermVersion(u.ID)
	model.BumpAccessVersion()
	middleware.Audit(c, "user_access", u.Username)
	dto.OK(c, authz.DetailOfUser(&u))
}

func (h *AdminHandler) UserAccessDetail(c *gin.Context) {
	var u model.User
	if err := model.DB.First(&u, c.Param("id")).Error; err != nil {
		dto.Fail(c, 404, "用户不存在")
		return
	}
	dto.OK(c, authz.DetailOfUser(&u))
}
