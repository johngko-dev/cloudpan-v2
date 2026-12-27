package handler

import (
	"path"
	"strings"

	"cloudpan/internal/model"
)

// syncPathReferences 在文件/目录重命名或移动成功后同步所有按虚拟路径关联的业务记录，
// 保证分享、标签、收藏、最近访问与历史版本展示不会因路径变化而“断链”。
// 仅更新同一存储策略内、以 oldVP 为根（含其子路径）的记录。
func syncPathReferences(policyID uint, oldVP, newVP string) {
	oldVP = path.Clean("/" + strings.TrimPrefix(oldVP, "/"))
	newVP = path.Clean("/" + strings.TrimPrefix(newVP, "/"))
	if oldVP == "/" || oldVP == newVP {
		return
	}
	prefix := oldVP + "/"
	mapPath := func(p string) string {
		if p == oldVP {
			return newVP
		}
		if strings.HasPrefix(p, prefix) {
			return newVP + "/" + strings.TrimPrefix(p, prefix)
		}
		return p
	}
	updateWithName := func(table string, rows []struct {
		ID   uint
		Path string
	}) {
		for _, r := range rows {
			np := mapPath(r.Path)
			if np == r.Path {
				continue
			}
			model.DB.Table(table).Where("id = ?", r.ID).Updates(map[string]interface{}{
				"path": np, "name": path.Base(np),
			})
		}
	}
	for _, table := range []string{"shares", "user_shares", "file_taggings", "user_stars"} {
		var rows []struct {
			ID   uint
			Path string
		}
		model.DB.Table(table).Select("id, path").
			Where("policy_id = ? AND (path = ? OR path LIKE ?)", policyID, oldVP, prefix+"%").
			Find(&rows)
		updateWithName(table, rows)
	}
	// 最近打开：路径有 (user_id, policy_id, path) 唯一键，若新路径已有记录直接删除旧记录避免冲突。
	var recent []struct {
		ID     uint
		UserID uint
		Path   string
	}
	model.DB.Table("recent_opens").Select("id, user_id, path").
		Where("policy_id = ? AND (path = ? OR path LIKE ?)", policyID, oldVP, prefix+"%").
		Find(&recent)
	for _, r := range recent {
		np := mapPath(r.Path)
		var n int64
		model.DB.Table("recent_opens").Where("user_id = ? AND policy_id = ? AND path = ? AND id <> ?", r.UserID, policyID, np, r.ID).Count(&n)
		if n > 0 {
			model.DB.Table("recent_opens").Where("id = ?", r.ID).Delete(nil)
			continue
		}
		model.DB.Table("recent_opens").Where("id = ?", r.ID).Updates(map[string]interface{}{
			"path": np, "name": path.Base(np),
		})
	}
	// 历史版本展示路径同步（版本实际按 node_id 关联，不依赖路径取数据）。
	var vers []model.FileVersion
	model.DB.Select("id", "path").Where("policy_id = ? AND (path = ? OR path LIKE ?)", policyID, oldVP, prefix+"%").
		Find(&vers)
	for _, v := range vers {
		np := mapPath(v.Path)
		if np != v.Path {
			model.DB.Model(&model.FileVersion{}).Where("id = ?", v.ID).Update("path", np)
		}
	}
}
