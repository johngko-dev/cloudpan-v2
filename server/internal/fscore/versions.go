package fscore

import (
	"fmt"
	"sync"
	"time"

	"gorm.io/gorm"

	"cloudpan/internal/model"
)

// ---- 文件版本管理 ----
// 版本按元数据节点 ID 关联，重命名/移动自动跟随；内容以 Blob 引用保存（零字节复制）。
// 版本保留策略来自节点属主所属用户组：KeepVersions（保留最近 N 版，-1 不限）、VersionRetentionDays（保留天数，0 永久）。

// versionAllocMu 版本号分配互斥（与策略锁配合，避免并发覆盖同一文件产生相同版本号）。
var versionAllocMu sync.Mutex

// PruneAll 周期清理：按各用户组的版本保留天数删除过期版本（释放 Blob 引用）。
func PruneAll() {
	var groups []model.UserGroup
	model.DB.Find(&groups)
	gm := map[uint]model.UserGroup{}
	for _, g := range groups {
		gm[g.ID] = g
	}
	var users []model.User
	model.DB.Select("id", "group_id").Find(&users)
	for _, u := range users {
		g, ok := gm[u.GroupID]
		if !ok || g.VersionRetentionDays <= 0 {
			continue
		}
		cutoff := time.Now().AddDate(0, 0, -g.VersionRetentionDays)
		var vers []model.FileVersion
		model.DB.Where("user_id = ? AND created_at < ?", u.ID, cutoff).Find(&vers)
		for _, v := range vers {
			polID := v.PolicyID
			_ = func() error {
				lock := PolicyLock(polID)
				lock.Lock()
				defer lock.Unlock()
				return model.DB.Transaction(func(tx *gorm.DB) error {
					if err := BlobRefRemoveTx(tx, "version", v.ID); err != nil {
						return err
					}
					return tx.Delete(&model.FileVersion{}, v.ID).Error
				})
			}()
		}
	}
}

func versionPolicyOf(userID uint) (keep, days int) {
	keep, days = 10, 0
	var u model.User
	if err := model.DB.Select("group_id").First(&u, userID).Error; err != nil {
		return
	}
	var g model.UserGroup
	if err := model.DB.Select("keep_versions", "version_retention_days").First(&g, u.GroupID).Error; err != nil {
		return
	}
	if g.KeepVersions != 0 {
		keep = g.KeepVersions
	}
	days = g.VersionRetentionDays
	return
}

func userName(uid uint) string {
	var u model.User
	if err := model.DB.Select("username").First(&u, uid).Error; err != nil {
		return fmt.Sprint(uid)
	}
	return u.Username
}
