package handler

import (
	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"cloudpan/internal/oplog"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

var opEventAllowed = map[string]bool{
	"file.open_dir": true, "file.open": true, "file.preview": true, "file.download": true,
	"file.clipboard_copy": true, "file.clipboard_cut": true,
	"app.open": true, "app.close": true, "plugin.open": true, "plugin.save": true, "plugin.export": true,
	"settings.open": true, "task.open": true, "share.open": true,
}

var opEventDedup sync.Map

type operationEventIn struct {
	Action       string                 `json:"action"`
	PolicyID     uint                   `json:"policyId"`
	Path         string                 `json:"path"`
	DestPolicyID uint                   `json:"destPolicyId"`
	DestPath     string                 `json:"destPath"`
	TargetType   string                 `json:"targetType"`
	ItemCount    int                    `json:"itemCount"`
	SizeBytes    int64                  `json:"sizeBytes"`
	Detail       string                 `json:"detail"`
	Source       string                 `json:"source"`
	Meta         map[string]interface{} `json:"meta"`
	TaskID       string                 `json:"taskId"`
}

// OperationEvent 前端 UI 动作上报（进入目录/打开文件/剪贴板复制剪切/启动应用/插件保存导出等）。
// 服务端校验动作白名单 + 策略访问权限，严格绑定当前登录用户，2 秒内同动作同路径去重。
func (h *AuthHandler) OperationEvent(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, http.StatusUnauthorized, "未登录")
		return
	}
	var in operationEventIn
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	in.Action = strings.TrimSpace(in.Action)
	if !opEventAllowed[in.Action] {
		dto.Fail(c, 400, "不支持的操作动作")
		return
	}
	x := ctxOf(c)
	policyName := ""
	if in.PolicyID > 0 {
		var p model.Policy
		if err := model.DB.First(&p, in.PolicyID).Error; err != nil {
			dto.Fail(c, 404, "存储策略不存在")
			return
		}
		if !policyUsable(u, x.group, &p) {
			dto.Fail(c, 403, "无权访问该存储")
			return
		}
		vn, err := fscore.Clean(in.Path)
		if err != nil {
			dto.Fail(c, 400, "路径非法")
			return
		}
		in.Path = vn
		policyName = p.Name
	} else if in.Path != "" {
		if vn, err := fscore.Clean(in.Path); err == nil {
			in.Path = vn
		}
	}
	destName := ""
	if in.DestPolicyID > 0 {
		var dp model.Policy
		if err := model.DB.First(&dp, in.DestPolicyID).Error; err == nil && policyUsable(u, x.group, &dp) {
			destName = dp.Name
			if vn, err := fscore.Clean(in.DestPath); err == nil {
				in.DestPath = vn
			}
		} else {
			in.DestPolicyID, in.DestPath = 0, ""
		}
	}
	key := fmt.Sprintf("%d|%s|%d|%s|%s", u.ID, in.Action, in.PolicyID, in.Path, in.DestPath)
	now := time.Now()
	if v, ok := opEventDedup.Load(key); ok {
		if t, _ := v.(time.Time); now.Sub(t) < 2*time.Second {
			dto.OK(c, gin.H{"deduped": true})
			return
		}
	}
	opEventDedup.Store(key, now)
	// 清理过期去重键
	if len(in.Action) > 0 && now.Unix()%60 == 0 {
		opEventDedup.Range(func(k, v interface{}) bool {
			if t, ok := v.(time.Time); ok && now.Sub(t) > 10*time.Second {
				opEventDedup.Delete(k)
			}
			return true
		})
	}
	source := strings.TrimSpace(in.Source)
	switch source {
	case "desktop", "mobile", "plugin", "web":
	default:
		source = "web"
	}
	targetType := in.TargetType
	if targetType == "" {
		switch {
		case in.Action == "app.open" || in.Action == "app.close":
			targetType = "app"
		case strings.HasPrefix(in.Action, "plugin."):
			targetType = "file"
		case in.Action == "settings.open":
			targetType = "setting"
		case in.Action == "task.open":
			targetType = "task"
		case in.Action == "share.open":
			targetType = "share"
		default:
			targetType = "file"
		}
	}
	cat := oplog.CategoryOf(in.Action)
	if in.Action == "file.open_dir" || in.Action == "file.open" || in.Action == "file.preview" || in.Action == "file.download" {
		cat = "open"
	}
	count := in.ItemCount
	if count <= 0 && in.Path != "" {
		count = 1
	}
	detail := strings.TrimSpace(in.Detail)
	if detail == "" {
		label := oplog.ActionLabel(in.Action)
		if in.Path != "" {
			detail = label + " " + in.Path
		} else {
			detail = label
		}
	}
	metaStr := ""
	if len(in.Meta) > 0 {
		clean := map[string]interface{}{}
		for k, v := range in.Meta {
			lk := strings.ToLower(k)
			if strings.Contains(lk, "token") || strings.Contains(lk, "password") || strings.Contains(lk, "secret") || strings.Contains(lk, "code") {
				continue
			}
			clean[k] = v
		}
		if b, err := json.Marshal(clean); err == nil {
			metaStr = string(b)
		}
	}
	oplog.Record(model.AuditLog{
		UserID: u.ID, Username: u.Username, Category: cat, Action: in.Action, Detail: detail,
		TargetType: targetType, PolicyID: in.PolicyID, PolicyName: policyName, Path: in.Path,
		DestPolicyID: in.DestPolicyID, DestPolicyName: destName, DestPath: in.DestPath,
		ItemCount: count, SizeBytes: in.SizeBytes, Status: "success", TaskID: in.TaskID,
		Source: source, Meta: metaStr, IP: c.ClientIP(),
	})
	dto.OK(c, gin.H{"ok": true})
}

// queryAuditLogs 统一操作记录查询（严格限定 userID 可选；普通用户永远带本人 ID）。
func queryAuditLogs(c *gin.Context, userID *uint, excludeAdmin bool) (int64, []model.AuditLog) {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("size"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 50
	}
	q := model.DB.Model(&model.AuditLog{})
	if userID != nil {
		q = q.Where("user_id = ?", *userID)
	}
	if excludeAdmin {
		q = q.Where("category <> ?", "admin")
	}
	keyword := strings.TrimSpace(c.Query("keyword"))
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("action LIKE ? OR detail LIKE ? OR path LIKE ? OR dest_path LIKE ? OR policy_name LIKE ? OR error LIKE ? OR task_id LIKE ? OR username LIKE ?",
			like, like, like, like, like, like, like, like)
	}
	if cat := strings.TrimSpace(c.Query("category")); cat != "" && cat != "all" {
		q = q.Where("category = ?", cat)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" && status != "all" {
		q = q.Where("status = ?", status)
	}
	if actions := strings.TrimSpace(c.Query("actions")); actions != "" {
		parts := []string{}
		for _, a := range strings.Split(actions, ",") {
			if a = strings.TrimSpace(a); a != "" {
				parts = append(parts, a)
			}
		}
		if len(parts) > 0 {
			q = q.Where("action IN ?", parts)
		}
	}
	if pid, err := strconv.ParseUint(c.Query("policyId"), 10, 64); err == nil && pid > 0 {
		q = q.Where("policy_id = ? OR dest_policy_id = ?", uint(pid), uint(pid))
	}
	if from := strings.TrimSpace(c.Query("from")); from != "" {
		if t, err := parseDateFilter(from, false); err == nil {
			q = q.Where("created_at >= ?", t)
		}
	}
	if to := strings.TrimSpace(c.Query("to")); to != "" {
		if t, err := parseDateFilter(to, true); err == nil {
			q = q.Where("created_at <= ?", t)
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return 0, nil
	}
	var items []model.AuditLog
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&items).Error; err != nil {
		return 0, nil
	}
	return total, items
}

func parseDateFilter(s string, endOfDay bool) (time.Time, error) {
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			if layout == "2006-01-02" && endOfDay {
				t = t.Add(24*time.Hour - time.Second)
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("bad date")
}
