package fscore

import (
	"log"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"cloudpan/internal/model"
)

// SweepGuestPolicyData 清理游客在本地策略上的过期活动节点（按节点 ModTime 判定）。
// 目录在子项清空后自底向上移除；删除节点子树会同步清理其版本与 Blob 引用。
func SweepGuestPolicyData(policyID, ownerID uint, cutoff time.Time) (freed int64, removed int) {
	lock := PolicyLock(policyID)
	lock.Lock()
	defer lock.Unlock()
	d := &MetaDriver{PolicyID: policyID}
	_ = model.DB.Transaction(func(tx *gorm.DB) error {
		var nodes []model.FsNode
		if err := tx.Where("policy_id=? AND owner_id=? AND trashed_at IS NULL AND is_dir=?", policyID, ownerID, false).Find(&nodes).Error; err != nil {
			return err
		}
		for i := range nodes {
			if !nodes[i].ModTime.Before(cutoff) {
				continue
			}
			// 重新读取确保节点仍活动（可能随父目录被前序清理）
			var n model.FsNode
			if err := tx.Where("id=? AND trashed_at IS NULL", nodes[i].ID).First(&n).Error; err != nil {
				continue
			}
			if err := deleteSubtreeTx(tx, d, &n, true); err != nil {
				continue
			}
			freed += n.Size
			removed++
		}
		// 自底向上移除活动空目录
		for round := 0; round < 64; round++ {
			var dirs []model.FsNode
			tx.Where("policy_id=? AND owner_id=? AND trashed_at IS NULL AND is_dir=?", policyID, ownerID, true).Find(&dirs)
			progressed := false
			for i := range dirs {
				var children int64
				tx.Model(&model.FsNode{}).Where("policy_id=? AND parent_id=? AND trashed_at IS NULL", policyID, dirs[i].ID).Count(&children)
				if children == 0 {
					if err := deleteSubtreeTx(tx, d, &dirs[i], true); err == nil {
						removed++
						progressed = true
					}
				}
			}
			if !progressed {
				break
			}
		}
		return nil
	})
	return
}

// ReconcileLocalPoliciesAndUsers 从元数据重建本地策略分盘台账（PolicyUsage）与用户汇总字段。
// 外挂云盘的分盘台账由正常记账及远端目录对账维护，这里不覆盖。
func ReconcileLocalPoliciesAndUsers() error {
	var pols []model.Policy
	if err := model.DB.Where("type = ?", "local").Find(&pols).Error; err != nil {
		return err
	}
	now := time.Now()
	for i := range pols {
		total, physical, perUser, err := ReconcileLocalPolicyUsage(&pols[i])
		if err != nil {
			return err
		}
		// 先归零该本地策略下本次未出现的旧台账行，再 upsert 最新值。
		userIDs := make([]uint, 0, len(perUser))
		for uid := range perUser {
			if uid == 0 {
				continue
			}
			userIDs = append(userIDs, uid)
		}
		q := model.DB.Model(&model.PolicyUsage{}).Where("policy_id = ?", pols[i].ID)
		if len(userIDs) > 0 {
			q = q.Where("user_id NOT IN ?", userIDs)
		}
		if err := q.UpdateColumn("used_bytes", 0).Error; err != nil {
			return err
		}
		for _, uid := range userIDs {
			used := perUser[uid]
			if err := model.DB.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}, {Name: "policy_id"}},
				DoUpdates: clause.Assignments(map[string]interface{}{"used_bytes": used, "updated_at": now}),
			}).Create(&model.PolicyUsage{UserID: uid, PolicyID: pols[i].ID, UsedBytes: used, UpdatedAt: now}).Error; err != nil {
				return err
			}
		}
		if err := model.DB.Model(&model.Policy{}).Where("id = ?", pols[i].ID).UpdateColumn("usage_bytes", total).Error; err != nil {
			return err
		}
		if total != pols[i].UsageBytes {
			log.Printf("[quota] 本地策略 %s(%d) 逻辑占用对账: %d -> %d（物理对象 %d 字节）",
				pols[i].Name, pols[i].ID, pols[i].UsageBytes, total, physical)
		}
	}
	localSet := map[uint]bool{}
	for _, p := range pols {
		localSet[p.ID] = true
	}
	var users []model.User
	model.DB.Find(&users)
	for i := range users {
		u := &users[i]
		var rows []model.PolicyUsage
		if err := model.DB.Where("user_id = ?", u.ID).Find(&rows).Error; err != nil {
			return err
		}
		var target, cloud int64
		for _, r := range rows {
			target += r.UsedBytes
			if !localSet[r.PolicyID] {
				cloud += r.UsedBytes
			}
		}
		if target != u.UsedBytes || cloud != u.CloudUsedBytes {
			if err := model.DB.Model(&model.User{}).Where("id = ?", u.ID).
				UpdateColumns(map[string]interface{}{"used_bytes": target, "cloud_used_bytes": cloud}).Error; err != nil {
				return err
			}
			if target != u.UsedBytes {
				log.Printf("[quota] 对账校正 user=%s(%d): %d -> %d（分盘台账合计，云盘 %d）",
					u.Username, u.ID, u.UsedBytes, target, cloud)
			}
		}
	}
	return nil
}

// SweepLocalPolicyGCAll 对所有本地策略执行一次 Blob 延迟回收（仅删除无引用且过宽限期的对象）。
func SweepLocalPolicyGCAll() (count int, freed int64) {
	var pols []model.Policy
	model.DB.Where("type = ?", "local").Find(&pols)
	for i := range pols {
		c, f := SweepPolicyBlobGC(&pols[i])
		count += c
		freed += f
	}
	if count > 0 {
		log.Printf("[blob-gc] 回收无引用对象 %d 个，释放 %d 字节", count, freed)
	}
	return
}

// PurgeVersionRow 按版本行 ID 清理单条历史版本记录及其 Blob 引用。
func PurgeVersionRow(id uint) error {
	var v model.FileVersion
	if err := model.DB.First(&v, id).Error; err != nil {
		return nil
	}
	lock := PolicyLock(v.PolicyID)
	lock.Lock()
	defer lock.Unlock()
	return model.DB.Transaction(func(tx *gorm.DB) error {
		if err := BlobRefRemoveTx(tx, "version", v.ID); err != nil {
			return err
		}
		return tx.Delete(&model.FileVersion{}, v.ID).Error
	})
}
