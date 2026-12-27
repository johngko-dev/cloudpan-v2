package model

import (
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 统一权限模型（v2.6.7）：
//   - GroupPolicyAccess：用户组显式可访问的存储策略；无记录 = 无权限（不再有空=全部）
//   - GroupAppAccess：用户组显式允许的应用；Kind=core（AppID 为 core:<key>）或 plugin（AppID 为应用中心 appId）
//   - UserAppException：个人例外；Allow=false 表示个人禁用（只可收紧），Allow=true 表示管理员单独授权
// 旧 users.app_perms / user_groups.app_perms / user_groups.allowed_policy_ids 仅由迁移读取，迁移验收后删除。

type GroupPolicyAccess struct {
	GroupID  uint `gorm:"primaryKey" json:"groupId"`
	PolicyID uint `gorm:"primaryKey" json:"policyId"`
}

type GroupAppAccess struct {
	GroupID uint   `gorm:"primaryKey" json:"groupId"`
	AppID   string `gorm:"size:96;primaryKey" json:"appId"`
	Kind    string `gorm:"size:16;primaryKey" json:"kind"` // core | plugin
	Allow   bool   `gorm:"default:false" json:"allow"`
}

type UserAppException struct {
	UserID uint   `gorm:"primaryKey" json:"userId"`
	AppID  string `gorm:"size:96;primaryKey" json:"appId"`
	Kind   string `gorm:"size:16;primaryKey" json:"kind"` // core | plugin
	Allow  bool   `gorm:"default:false" json:"allow"`     // false=个人禁用，true=管理员单独允许
}

// legacyFeaturePlugins 历史系统功能 key -> 应用中心插件 appId 的唯一兼容映射。
var legacyFeaturePlugins = map[string]string{
	"office": "officeeditor", "whiteboard": "whiteboard", "mindmap": "mindmap", "flowchart": "flowchart",
	"image_editor": "imageeditor", "cad_viewer": "cadviewer", "svg_editor": "svgeditor",
	"code_editor": "codeeditor", "pdf_reader": "pdfreader", "pdf_toolbox": "pdfbox", "archive_view": "archiveviewer",
	"epub_reader": "epubreader", "eml_viewer": "emlviewer", "music_player": "musicplayer", "picasa": "picasa",
	"speedtest": "speedtest", "storage_analysis": "storage_analysis", "wallpapers": "wallpapers",
	"browser": "browser", "terminal": "terminal",
}

func LegacyPluginID(feature string) (string, bool) {
	id, ok := legacyFeaturePlugins[feature]
	return id, ok
}

// CoreAppID 把核心功能 key 规范化为统一存储标识。
func CoreAppID(key string) string { return "core:" + key }

// AccessPermVersion 当前用户权限版本号：全局 version + 用户自身 version。
// 组/策略/插件/用户权限任一变更都会递增相应版本，前端据此重新拉取 /api/access/me。
func AccessPermVersion(u *User) string {
	global := uint64(0)
	if DB != nil {
		var row SiteSetting
		if err := DB.Where("`key` = ?", "access_version").First(&row).Error; err == nil {
			global, _ = strconv.ParseUint(row.Value, 10, 64)
		}
	}
	var uv uint = 0
	if u != nil {
		uv = u.PermVersion
	}
	return strconv.FormatUint(global, 10) + "." + strconv.FormatUint(uint64(uv), 10)
}

// BumpAccessVersion 递增全局权限版本（权限/安装态/策略状态变更时调用）。
func BumpAccessVersion() {
	if DB == nil {
		return
	}
	var row SiteSetting
	if err := DB.Where("`key` = ?", "access_version").First(&row).Error; err != nil {
		DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&SiteSetting{Key: "access_version", Value: "1"})
		return
	}
	n, _ := strconv.ParseUint(row.Value, 10, 64)
	DB.Model(&SiteSetting{}).Where("`key` = ?", "access_version").UpdateColumn("value", strconv.FormatUint(n+1, 10))
}

// BumpUserPermVersion 递增指定用户权限版本并失效其插件会话（权限变更立即生效）。
func BumpUserPermVersion(uid uint) {
	if DB == nil || uid == 0 {
		return
	}
	DB.Model(&User{}).Where("id = ?", uid).UpdateColumn("perm_version", gorm.Expr("perm_version + 1"))
	DB.Where("user_id = ?", uid).Delete(&AppSession{})
}

// BumpGroupUsersPermVersion 用户组权限变化：失效该组全部成员版本与会话。
func BumpGroupUsersPermVersion(gid uint) {
	if DB == nil || gid == 0 {
		return
	}
	var ids []uint
	DB.Model(&User{}).Where("group_id = ?", gid).Pluck("id", &ids)
	for _, id := range ids {
		BumpUserPermVersion(id)
	}
}

// SaveGroupAccess 原子保存用户组权限（存储策略 + 核心功能 + 应用中心插件），并立即失效成员缓存/会话。
func SaveGroupAccess(gid uint, coreKeys []string, pluginIDs []string, policyIDs []uint) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("group_id = ?", gid).Delete(&GroupPolicyAccess{}).Error; err != nil {
			return err
		}
		seenP := map[uint]bool{}
		for _, pid := range policyIDs {
			if pid == 0 || seenP[pid] {
				continue
			}
			seenP[pid] = true
			if err := tx.Create(&GroupPolicyAccess{GroupID: gid, PolicyID: pid}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("group_id = ?", gid).Delete(&GroupAppAccess{}).Error; err != nil {
			return err
		}
		seenA := map[string]bool{}
		for _, key := range coreKeys {
			aid := CoreAppID(key)
			if seenA[aid] {
				continue
			}
			seenA[aid] = true
			if err := tx.Create(&GroupAppAccess{GroupID: gid, AppID: aid, Kind: "core", Allow: true}).Error; err != nil {
				return err
			}
		}
		for _, id := range pluginIDs {
			if id == "" || seenA[id] {
				continue
			}
			seenA[id] = true
			if err := tx.Create(&GroupAppAccess{GroupID: gid, AppID: id, Kind: "plugin", Allow: true}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SaveUserAccess 保存管理员对用户的单独特例（allow=true 单独授权；allow=false 个人禁用不可由用户自设 true）。
func SaveUserAccess(uid uint, grants []string, denies []string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", uid).Delete(&UserAppException{}).Error; err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, aid := range grants {
			kind := "plugin"
			if len(aid) > 7 && aid[:7] == "core:" {
				kind = "core"
			}
			key := aid + "|g"
			if seen[key] {
				continue
			}
			seen[key] = true
			if err := tx.Create(&UserAppException{UserID: uid, AppID: aid, Kind: kind, Allow: true}).Error; err != nil {
				return err
			}
		}
		for _, aid := range denies {
			kind := "plugin"
			if len(aid) > 7 && aid[:7] == "core:" {
				kind = "core"
			}
			key := aid + "|d"
			if seen[key] {
				continue
			}
			seen[key] = true
			if err := tx.Create(&UserAppException{UserID: uid, AppID: aid, Kind: kind, Allow: false}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SetSelfAppDenied 普通用户个人禁用/恢复（仅允许 deny=false 删除个人禁用标记；不得写入 allow=true 的单独授权）。
func SetSelfAppDenied(uid uint, appID string, denied bool) error {
	kind := "plugin"
	if len(appID) > 7 && appID[:7] == "core:" {
		kind = "core"
	}
	if denied {
		var n int64
		DB.Model(&UserAppException{}).Where("user_id = ? AND app_id = ?", uid, appID).Count(&n)
		if n > 0 {
			return DB.Model(&UserAppException{}).Where("user_id = ? AND app_id = ?", uid, appID).Update("allow", false).Error
		}
		return DB.Create(&UserAppException{UserID: uid, AppID: appID, Kind: kind, Allow: false}).Error
	}
	return DB.Where("user_id = ? AND app_id = ? AND allow = ?", uid, appID, false).Delete(&UserAppException{}).Error
}

// AccessEffectiveSnapshot 用于迁移报告/管理端权限预览。
type AccessSnapshot struct {
	GroupID    uint     `json:"groupId"`
	GroupName  string   `json:"groupName"`
	Core       []string `json:"core"`
	Plugins    []string `json:"plugins"`
	PolicyIDs  []uint   `json:"policyIds"`
	UserDenies []string `json:"userDenies,omitempty"`
}

func AccessSnapshotOfGroup(gid uint) AccessSnapshot {
	snap := AccessSnapshot{GroupID: gid, Core: []string{}, Plugins: []string{}, PolicyIDs: []uint{}}
	var g UserGroup
	DB.First(&g, gid)
	snap.GroupName = g.Name
	var apps []GroupAppAccess
	DB.Where("group_id = ? AND allow = ?", gid, true).Order("app_id").Find(&apps)
	for _, a := range apps {
		if a.Kind == "core" {
			snap.Core = append(snap.Core, a.AppID)
		} else {
			snap.Plugins = append(snap.Plugins, a.AppID)
		}
	}
	DB.Model(&GroupPolicyAccess{}).Where("group_id = ?", gid).Order("policy_id").Pluck("policy_id", &snap.PolicyIDs)
	return snap
}

var _ = time.Now
