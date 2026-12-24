package handler

import (
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/model"
)

const activityLogLimit = 20000

type adminActivityDay struct {
	Date        string `json:"date"`
	Operations  int    `json:"operations"`
	ActiveUsers int    `json:"activeUsers"`
	NewUsers    int    `json:"newUsers"`
}

// buildActivityDays 在 Go 中按服务器本地日期聚合，避免 MySQL / SQLite 日期函数差异。
// 返回始终包含连续 7 天；没有任何操作的日期也保留 0 值，前端折线不会断档。
func buildActivityDays(logs []model.AuditLog, users []model.User, now time.Time) []adminActivityDay {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := today.AddDate(0, 0, -6)
	type bucket struct {
		operations int
		newUsers   int
		userIDs    map[uint]struct{}
	}
	buckets := make(map[string]*bucket, 7)
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i).Format("2006-01-02")
		buckets[d] = &bucket{userIDs: make(map[uint]struct{})}
	}
	for _, entry := range logs {
		key := entry.CreatedAt.In(now.Location()).Format("2006-01-02")
		if b := buckets[key]; b != nil {
			b.operations++
			if entry.UserID > 0 {
				b.userIDs[entry.UserID] = struct{}{}
			}
		}
	}
	for _, u := range users {
		key := u.CreatedAt.In(now.Location()).Format("2006-01-02")
		if b := buckets[key]; b != nil {
			b.newUsers++
		}
	}
	out := make([]adminActivityDay, 0, 7)
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i)
		key := d.Format("2006-01-02")
		b := buckets[key]
		out = append(out, adminActivityDay{
			Date: key, Operations: b.operations, ActiveUsers: len(b.userIDs), NewUsers: b.newUsers,
		})
	}
	return out
}

// Activity 管理后台近 7 天活跃趋势。只输出聚合计数，不暴露日志详情或 IP。
func (h *AdminHandler) Activity(c *gin.Context) {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -6)
	var logs []model.AuditLog
	if err := model.DB.Select("id", "user_id", "created_at").Where("created_at >= ?", start).
		Order("id DESC").Limit(activityLogLimit).Find(&logs).Error; err != nil {
		dto.Fail(c, 500, "活跃趋势读取失败")
		return
	}
	var users []model.User
	if err := model.DB.Select("id", "created_at").Where("created_at >= ?", start).Find(&users).Error; err != nil {
		dto.Fail(c, 500, "用户趋势读取失败")
		return
	}
	dto.OK(c, gin.H{
		"days":      buildActivityDays(logs, users, now),
		"truncated": len(logs) >= activityLogLimit,
	})
}
