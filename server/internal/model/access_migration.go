package model

import (
	"encoding/json"
	"log"
	"strings"
)

const (
	accessMigratedKey      = "access_migrated_v267"
	tasksAccessMigratedKey = "tasks_access_v1"
)

type legacyGroupRow struct {
	ID               uint
	Name             string
	IsDefault        bool
	AllowedPolicyIDs string
	AppPerms         string
}

// MigrateAccess 一次性把旧权限（空=全部策略、默认允许的 AppPerms）迁移到新的显式授权表，
// 迁移完成后删除废弃的 users.app_perms / user_groups.app_perms / user_groups.allowed_policy_ids 列。
// 原则：旧“空=全部”只保留本地盘；所有远程云盘一律不授权普通组，必须管理员重新勾选。
// 迁移后的默认拒绝语义由 authz 包统一执行。
func MigrateAccess(dataDir string) {
	if DB == nil {
		return
	}
	var marker SiteSetting
	if err := DB.Where("`key` = ?", accessMigratedKey).First(&marker).Error; err == nil && marker.Key != "" {
		return
	}
	hasUserPerm := DB.Migrator().HasColumn("users", "app_perms")
	hasGroupPerm := DB.Migrator().HasColumn("user_groups", "app_perms")
	hasGroupPolicy := DB.Migrator().HasColumn("user_groups", "allowed_policy_ids")

	var groups []legacyGroupRow
	if hasGroupPerm || hasGroupPolicy {
		cols := "id, name, is_default"
		if hasGroupPolicy {
			cols += ", allowed_policy_ids"
		}
		if hasGroupPerm {
			cols += ", app_perms"
		}
		if err := DB.Raw("SELECT " + cols + " FROM user_groups ORDER BY id").Scan(&groups).Error; err != nil {
			log.Printf("[CloudPan] 读取旧用户组权限失败，跳过迁移: %v", err)
			return
		}
	} else {
		DB.Table("user_groups").Select("id, name, is_default").Order("id").Scan(&groups)
	}

	// 现有存储策略：仅本地盘参与旧权限迁移；云盘（baidu/aliyun/pan123/tianyi/builtin）一律收回。
	var policies []Policy
	DB.Find(&policies)
	localIDs := []uint{}
	policyIsLocal := map[uint]bool{}
	for _, p := range policies {
		if p.Type == "local" {
			localIDs = append(localIDs, p.ID)
			policyIsLocal[p.ID] = true
		}
	}
	var installed []AppInstallation
	DB.Find(&installed)
	installedMap := map[string]bool{}
	for _, it := range installed {
		installedMap[it.AppID] = true
	}
	type acc struct {
		appID string
		kind  string
	}
	freshSchema := !hasUserPerm && !hasGroupPerm && !hasGroupPolicy
	coreDefs := append([]struct {
		Key            string
		DefaultEnabled bool
	}{}, nil...)
	_ = coreDefs
	// 必须保持与 apps.Manifest 同步：这里无法 import apps（apps 不依赖 model，但 appstore/model 关系需保持单向）。
	// 使用 coreFeatureDefaults 列表描述当前核心功能（排除已迁移到应用中心的 feature key）。
	for _, g := range groups {
		var coreAllow []string
		var pluginAllow []string
		perms := map[string]bool{}
		if hasGroupPerm && strings.TrimSpace(g.AppPerms) != "" {
			_ = json.Unmarshal([]byte(g.AppPerms), &perms)
		}
		for _, def := range coreFeatureCatalog {
			if _, isPlugin := LegacyPluginID(def.Key); isPlugin {
				continue
			}
			// 存量/新库默认组：旧语义缺省允许，显式 false 才禁止；访客组画像里显式配置优先。
			allowed := def.DefaultEnabled
			if hasGroupPerm {
				// 旧 AppAllowed 对未登记的键默认允许，但终端是显式禁止项；新库默认组保持同样边界。
				if v, ok := perms[def.Key]; ok {
					allowed = v
				} else if freshSchema {
					allowed = def.Key != "terminal"
				} else {
					allowed = def.Key != "terminal" && def.DefaultEnabled
				}
			} else {
				// 全新 schema：默认组允许基础核心功能（不含终端），访客组仅离线下载核心入口。
				isVisitor := g.Name == "访客"
				if isVisitor {
					allowed = def.Key == "offline_http"
				} else if g.IsDefault {
					allowed = def.DefaultEnabled && def.Key != "terminal"
				} else {
					allowed = false
				}
			}
			if allowed {
				coreAllow = append(coreAllow, def.Key)
			}
		}
		if hasGroupPerm {
			for key, val := range perms {
				if !val {
					continue
				}
				if pid, ok := LegacyPluginID(key); ok && installedMap[pid] {
					pluginAllow = append(pluginAllow, pid)
				}
			}
		}
		// 策略：空=全部 -> 只给本地盘；显式列表 -> 只保留其中的本地盘；云盘永不自动授权。
		var allowPolicies []uint
		if hasGroupPolicy && strings.TrimSpace(g.AllowedPolicyIDs) != "" {
			var ids []uint
			_ = json.Unmarshal([]byte(g.AllowedPolicyIDs), &ids)
			for _, id := range ids {
				if policyIsLocal[id] {
					allowPolicies = append(allowPolicies, id)
				}
			}
		} else {
			allowPolicies = append(allowPolicies, localIDs...)
		}
		seen := map[acc]bool{}
		for _, k := range coreAllow {
			a := acc{CoreAppID(k), "core"}
			if seen[a] {
				continue
			}
			seen[a] = true
			DB.Where("group_id = ? AND app_id = ? AND kind = ?", g.ID, a.appID, a.kind).Delete(&GroupAppAccess{})
			DB.Create(&GroupAppAccess{GroupID: g.ID, AppID: a.appID, Kind: a.kind, Allow: true})
		}
		for _, id := range pluginAllow {
			a := acc{id, "plugin"}
			if seen[a] {
				continue
			}
			seen[a] = true
			DB.Where("group_id = ? AND app_id = ? AND kind = ?", g.ID, a.appID, a.kind).Delete(&GroupAppAccess{})
			DB.Create(&GroupAppAccess{GroupID: g.ID, AppID: a.appID, Kind: a.kind, Allow: true})
		}
		DB.Where("group_id = ?", g.ID).Delete(&GroupPolicyAccess{})
		for _, pid := range allowPolicies {
			DB.Create(&GroupPolicyAccess{GroupID: g.ID, PolicyID: pid})
		}
	}

	// 个人旧 app_perms：true 迁移为管理员单独授权（旧接口只有管理员能写入），false 迁移为个人禁用。
	if hasUserPerm {
		var urows []struct {
			ID       uint
			AppPerms string
		}
		if err := DB.Raw("SELECT id, app_perms FROM users").Scan(&urows).Error; err == nil {
			for _, ur := range urows {
				m := map[string]bool{}
				if strings.TrimSpace(ur.AppPerms) != "" {
					_ = json.Unmarshal([]byte(ur.AppPerms), &m)
				}
				for key, val := range m {
					aid, kind := "", ""
					if pid, ok := LegacyPluginID(key); ok {
						if !installedMap[pid] {
							continue
						}
						aid, kind = pid, "plugin"
					} else if coreKnown(key) {
						aid, kind = CoreAppID(key), "core"
					} else {
						continue
					}
					DB.Where("user_id = ? AND app_id = ? AND kind = ?", ur.ID, aid, kind).Delete(&UserAppException{})
					DB.Create(&UserAppException{UserID: ur.ID, AppID: aid, Kind: kind, Allow: val})
				}
			}
		}
	}

	// 清理废弃列（迁移完成后再删；新 schema 本来就没有这些列）。
	if hasUserPerm {
		dropLegacyColumn("users", "app_perms")
	}
	if hasGroupPerm {
		dropLegacyColumn("user_groups", "app_perms")
	}
	if hasGroupPolicy {
		dropLegacyColumn("user_groups", "allowed_policy_ids")
	}
	DB.Where("`key` = ?", accessMigratedKey).Delete(&SiteSetting{})
	DB.Create(&SiteSetting{Key: accessMigratedKey, Value: "1"})
	log.Printf("[CloudPan] 权限迁移完成（%d 个用户组）：默认拒绝 + 云盘仅管理员显式授权；已清理旧权限字段", len(groups))
}

func dropLegacyColumn(table, col string) {
	if !DB.Migrator().HasColumn(table, col) {
		return
	}
	dial := DB.Dialector.Name()
	var err error
	if dial == "mysql" {
		err = DB.Exec("ALTER TABLE `" + table + "` DROP COLUMN `" + col + "`").Error
	} else {
		err = DB.Exec("ALTER TABLE `" + table + "` DROP COLUMN `" + col + "`").Error
	}
	if err != nil {
		log.Printf("[CloudPan] 清理旧字段 %s.%s 失败: %v", table, col, err)
	}
}

type coreFeatureDefault struct {
	Key            string
	DefaultEnabled bool
}

// coreFeatureCatalog 与 internal/apps/manifest.go 对齐（仅核心功能；已映射插件的 key 自动跳过）。
var coreFeatureCatalog = []coreFeatureDefault{
	{"app_center", true}, {"offline_http", true}, {"bt", true}, {"tasks", true}, {"webdav", true}, {"office", true},
	{"archive_view", true}, {"mindmap", true}, {"whiteboard", true}, {"flowchart", true}, {"image_editor", true},
	{"pdf_reader", true}, {"pdf_toolbox", true}, {"thumbnail", true}, {"version", true}, {"notify", true},
	{"global_search", true}, {"storage_analysis", true}, {"share", true}, {"usershare", true}, {"browser", true},
	{"system_monitor", true}, {"terminal", false}, {"speedtest", true}, {"music_player", true}, {"picasa", true},
	{"epub_reader", true}, {"code_editor", true}, {"svg_editor", true}, {"eml_viewer", true}, {"cad_viewer", true},
	{"totp", true}, {"push", true}, {"preview", true}, {"ocr", true}, {"clip", true}, {"webhook", true},
}

func coreKnown(key string) bool {
	for _, d := range coreFeatureCatalog {
		if d.Key == key {
			return true
		}
	}
	return false
}

// MigrateTasksAccess 任务中心纳入核心功能后的一次性兼容迁移：
// 存量非访客用户组保留原本可直接访问任务中心的状态（补 core:tasks）；访客组不授予；
// 不触碰任何 UserAppException（管理员已有的个人单独授权/禁用保持原样）。
// 之后新建的用户组默认不勾选任务中心，需管理员显式授权。
func MigrateTasksAccess() {
	if DB == nil {
		return
	}
	var marker SiteSetting
	if err := DB.Where("`key` = ?", tasksAccessMigratedKey).First(&marker).Error; err == nil && marker.Key != "" {
		return
	}
	visitorID := visitorGroupID()
	var groups []UserGroup
	if err := DB.Find(&groups).Error; err != nil {
		log.Printf("[CloudPan] 读取用户组失败，跳过任务中心权限迁移: %v", err)
		return
	}
	appID := CoreAppID("tasks")
	for _, g := range groups {
		if g.ID == visitorID {
			continue
		}
		var cnt int64
		DB.Model(&GroupAppAccess{}).
			Where("group_id = ? AND app_id = ? AND kind = ? AND allow = ?", g.ID, appID, "core", true).
			Count(&cnt)
		if cnt > 0 {
			continue
		}
		if err := DB.Create(&GroupAppAccess{GroupID: g.ID, AppID: appID, Kind: "core", Allow: true}).Error; err != nil {
			log.Printf("[CloudPan] 迁移任务中心权限失败(group=%d): %v", g.ID, err)
			return
		}
	}
	if err := DB.Where("`key` = ?", tasksAccessMigratedKey).Delete(&SiteSetting{}).Error; err != nil {
		log.Printf("[CloudPan] 写入任务中心权限迁移标记失败: %v", err)
		return
	}
	DB.Create(&SiteSetting{Key: tasksAccessMigratedKey, Value: "1"})
	BumpAccessVersion()
}
