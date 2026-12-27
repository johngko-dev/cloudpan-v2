// Package authz 是 CloudPan 唯一权限判定入口（v2.6.7）：
//   - 实例可用态：全局系统开关 / 插件安装、启用、配置就绪
//   - 用户与用户组授权：显式允许才可用（默认拒绝，无“空=全部”）
//   - 插件技术能力：由 manifest.permissions + 应用会话白名单在运行时校验
package authz

import (
	"sort"
	"strings"

	"cloudpan/internal/apps"
	"cloudpan/internal/appstore"
	"cloudpan/internal/model"
)

// PluginStatusFn 可在测试中注入；生产默认调用 appstore.Default.PluginStatus。
var PluginStatusFn func(id string) (status, msg string)

func pluginStatus(id string) (string, string) {
	if PluginStatusFn != nil {
		return PluginStatusFn(id)
	}
	if appstore.Default == nil {
		return appstore.PluginNotInstalled, ""
	}
	return appstore.Default.PluginStatus(id)
}

func IsAdmin(u *model.User) bool { return u != nil && u.Role == "admin" }

// CanUseApp 唯一插件使用判定：已安装+启用+就绪，且（管理员 或 组显式允许/管理员单独授权 且未被个人禁用）。
func CanUseApp(u *model.User, appID string) bool {
	if u == nil || strings.TrimSpace(appID) == "" || model.DB == nil {
		return false
	}
	var inst model.AppInstallation
	if err := model.DB.Where("app_id = ?", appID).First(&inst).Error; err != nil || !inst.Enabled {
		return false
	}
	if st, _ := pluginStatus(appID); st != appstore.PluginReady {
		return false
	}
	if IsAdmin(u) {
		return true
	}
	// 个人禁用优先（只可收紧）
	var ex model.UserAppException
	if err := model.DB.Where("user_id = ? AND app_id = ? AND kind = ?", u.ID, appID, "plugin").First(&ex).Error; err == nil {
		if !ex.Allow {
			return false
		}
		return true // 管理员单独授权例外（可覆盖组未授权）
	}
	if u.GroupID == 0 {
		return false
	}
	var n int64
	model.DB.Model(&model.GroupAppAccess{}).
		Where("group_id = ? AND app_id = ? AND kind = ? AND allow = ?", u.GroupID, appID, "plugin", true).Count(&n)
	return n > 0
}

// CanUseCore 唯一核心功能判定（Key 必须存在于 apps.Manifest 且非插件旧别名）。
func CanUseCore(u *model.User, key string) bool {
	if key == "" || apps.Find(key) == nil {
		return false
	}
	if p, ok := model.LegacyPluginID(key); ok {
		return CanUseApp(u, p)
	}
	// 管理员全通：不受全局开关、用户组授权或个人禁用限制；必须早于 AppEnabled 检查。
	if IsAdmin(u) {
		return true
	}
	if !model.AppEnabled(key) {
		return false
	}
	if u == nil {
		// 公开分享等匿名入口只受全局开关约束
		return true
	}
	aid := model.CoreAppID(key)
	var ex model.UserAppException
	if err := model.DB.Where("user_id = ? AND app_id = ? AND kind = ?", u.ID, aid, "core").First(&ex).Error; err == nil {
		if !ex.Allow {
			return false
		}
		return true
	}
	if u.GroupID == 0 {
		return false
	}
	var n int64
	model.DB.Model(&model.GroupAppAccess{}).
		Where("group_id = ? AND app_id = ? AND kind = ? AND allow = ?", u.GroupID, aid, "core", true).Count(&n)
	return n > 0
}

// CanLegacyFeature 兼容旧 AppGate/旧 /api/apps：有插件映射的走插件授权，否则走核心功能授权。
func CanLegacyFeature(u *model.User, key string) bool {
	if pid, ok := model.LegacyPluginID(key); ok {
		return CanUseApp(u, pid)
	}
	return CanUseCore(u, key)
}

// CanUsePolicy 存储策略判定：管理员全通；普通用户必须由用户组显式授权；游客仅本地盘。
func CanUsePolicy(u *model.User, p *model.Policy) bool {
	if u == nil || p == nil || p.Status == "disabled" {
		return false
	}
	if IsAdmin(u) {
		return true
	}
	if model.IsGuestUser(u) && p.Type != "local" {
		return false
	}
	if u.GroupID == 0 || model.DB == nil {
		return false
	}
	var n int64
	model.DB.Model(&model.GroupPolicyAccess{}).
		Where("group_id = ? AND policy_id = ?", u.GroupID, p.ID).Count(&n)
	return n > 0
}

func CanUsePolicyID(u *model.User, pid uint) bool {
	if pid == 0 || model.DB == nil {
		return false
	}
	var p model.Policy
	if err := model.DB.First(&p, pid).Error; err != nil {
		return false
	}
	return CanUsePolicy(u, &p)
}

// AllowedAccess 前端 /api/access/me 的一次性有效权限快照。
type AllowedAccess struct {
	Core        []string `json:"coreFeatures"`
	Plugins     []string `json:"allowedApps"`
	PolicyIDs   []uint   `json:"allowedPolicies"`
	PermVersion string   `json:"permVersion"`
	IsAdmin     bool     `json:"isAdmin"`
}

// AccessOf 计算用户当前全部有效权限（后端强过滤与前端显隐共用同一结果）。
func AccessOf(u *model.User) AllowedAccess {
	out := AllowedAccess{Core: []string{}, Plugins: []string{}, PolicyIDs: []uint{}, IsAdmin: IsAdmin(u)}
	out.PermVersion = model.AccessPermVersion(u)
	if u == nil {
		return out
	}
	var allPolicies []model.Policy
	model.DB.Find(&allPolicies)
	for i := range allPolicies {
		if CanUsePolicy(u, &allPolicies[i]) {
			out.PolicyIDs = append(out.PolicyIDs, allPolicies[i].ID)
		}
	}
	coreSeen := map[string]bool{}
	for _, def := range apps.Manifest {
		if _, mapped := model.LegacyPluginID(def.Key); mapped {
			continue
		}
		if CanUseCore(u, def.Key) && !coreSeen[def.Key] {
			coreSeen[def.Key] = true
			out.Core = append(out.Core, def.Key)
		}
	}
	var insts []model.AppInstallation
	model.DB.Where("enabled = ?", true).Find(&insts)
	for _, it := range insts {
		if CanUseApp(u, it.AppID) {
			out.Plugins = append(out.Plugins, it.AppID)
		}
	}
	sort.Strings(out.Core)
	sort.Strings(out.Plugins)
	return out
}

// UserAccessDetail 管理员权限预览：有效项及来源。
type UserAccessDetail struct {
	UserID      uint          `json:"userId"`
	Username    string        `json:"username"`
	GroupID     uint          `json:"groupId"`
	Role        string        `json:"role"`
	GroupCore   []string      `json:"groupCore"`
	GroupApps   []string      `json:"groupApps"`
	GroupPolicy []uint        `json:"groupPolicyIds"`
	Denies      []string      `json:"denies"`
	Grants      []string      `json:"grants"`
	Effective   AllowedAccess `json:"effective"`
}

func DetailOfUser(u *model.User) UserAccessDetail {
	d := UserAccessDetail{UserID: u.ID, Username: u.Username, GroupID: u.GroupID, Role: u.Role,
		GroupCore: []string{}, GroupApps: []string{}, GroupPolicy: []uint{}, Denies: []string{}, Grants: []string{},
		Effective: AccessOf(u)}
	if u.GroupID > 0 {
		snap := model.AccessSnapshotOfGroup(u.GroupID)
		for _, x := range snap.Core {
			d.GroupCore = append(d.GroupCore, strings.TrimPrefix(x, "core:"))
		}
		d.GroupApps = snap.Plugins
		d.GroupPolicy = snap.PolicyIDs
	}
	var exs []model.UserAppException
	model.DB.Where("user_id = ?", u.ID).Order("app_id").Find(&exs)
	for _, ex := range exs {
		aid := ex.AppID
		if ex.Kind == "core" {
			aid = strings.TrimPrefix(aid, "core:")
		}
		if ex.Allow {
			d.Grants = append(d.Grants, aid)
		} else {
			d.Denies = append(d.Denies, aid)
		}
	}
	return d
}
