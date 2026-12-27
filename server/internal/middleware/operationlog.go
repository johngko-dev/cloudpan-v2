package middleware

import (
	"bytes"
	"cloudpan/internal/model"
	"cloudpan/internal/oplog"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// OperationLog 将全部登录态写操作与关键读操作统一落入操作记录（成功/失败/耗时/路径/策略）。
// 业务 handler 无需逐个调用；Action 由路由 + 请求体推导，返回体 code/msg 判定成功失败。
func OperationLog() gin.HandlerFunc {
	var dedup sync.Map // key -> time.Time，读类操作 2 秒内去重（视频 Range / 重复预览）
	return func(c *gin.Context) {
		c.Set("op_mw_active", true)
		method := c.Request.Method
		fp := c.FullPath()
		if fp == "" {
			fp = c.Request.URL.Path
		}
		// 跳过静态资源/流式/高频心跳与分片，避免日志爆炸
		if shouldSkipOperation(fp, method, c.Request.URL.RawQuery) {
			c.Next()
			return
		}
		// 仅对 JSON 且较小的写请求体做结构化提取（上传二进制流不读）
		var rawBody []byte
		if c.Request.Body != nil && method != http.MethodGet && method != http.MethodHead {
			ct := strings.ToLower(c.GetHeader("Content-Type"))
			if strings.Contains(ct, "application/json") && c.Request.ContentLength <= 1<<20 {
				rawBody, _ = io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
				c.Request.Body = io.NopCloser(bytes.NewReader(rawBody))
			}
		}
		start := time.Now()
		ow := &opRespWriter{ResponseWriter: c.Writer, limit: 4096}
		c.Writer = ow
		defer func() { c.Writer = ow.ResponseWriter }()
		c.Next()
		elapsed := time.Since(start).Milliseconds()
		u := CurrentUser(c)
		if u == nil {
			return // 登录失败/匿名访问由 auth 处理器自行记录登录结果
		}
		var body map[string]interface{}
		if len(rawBody) > 0 {
			_ = json.Unmarshal(rawBody, &body)
		}
		category, action, targetType := mapOperation(method, fp, body)
		if action == "" {
			return
		}
		status := "success"
		errMsg := ""
		if ow.status >= 400 {
			status = "failed"
			errMsg = fmt.Sprintf("HTTP %d", ow.status)
		}
		if len(ow.buf.Bytes()) > 0 {
			var r struct {
				Code int    `json:"code"`
				Msg  string `json:"msg"`
			}
			if json.Unmarshal(ow.buf.Bytes(), &r) == nil {
				if r.Code != 0 {
					status = "failed"
					errMsg = r.Msg
				} else if errMsg == "" && status == "success" {
					status = "success"
				}
			}
		}
		if errMsg == "" && len(c.Errors) > 0 {
			errMsg = c.Errors.String()
		}
		evt := buildOperationEvent(c, u, method, fp, category, action, targetType, body, status, errMsg, elapsed)
		// 同用户+动作+路径 2 秒内去重（主要针对下载 Range / 预览重复请求）
		key := fmt.Sprintf("%d|%s|%d|%s", u.ID, evt.Action, evt.PolicyID, evt.Path)
		now := time.Now()
		if method == http.MethodGet {
			if v, ok := dedup.Load(key); ok {
				if t, _ := v.(time.Time); now.Sub(t) < 2*time.Second {
					return
				}
			}
			dedup.Store(key, now)
		}
		oplog.Record(evt)
	}
}

type opRespWriter struct {
	gin.ResponseWriter
	buf    bytes.Buffer
	limit  int
	status int
}

func (w *opRespWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
func (w *opRespWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = w.ResponseWriter.Status()
	}
	if w.buf.Len() < w.limit {
		remain := w.limit - w.buf.Len()
		if len(b) > remain {
			w.buf.Write(b[:remain])
		} else {
			w.buf.Write(b)
		}
	}
	return w.ResponseWriter.Write(b)
}
func (w *opRespWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func shouldSkipOperation(fp, method, rawQuery string) bool {
	switch {
	case method == http.MethodPost && (fp == "/api/fs/jobs" || fp == "/api/operations/event"):
		// 文件任务由 fs_jobs 自己写入 running 记录并由 FinishTask 更新终态；UI 事件由 OperationEvent 自行落库，避免中间件重复记一条
		return true
	case strings.Contains(fp, "/auth/refresh"), strings.Contains(fp, "/office/status"), strings.Contains(fp, "/office/callback-status"):
		return true
	case strings.Contains(fp, "/upload/chunk/"), strings.HasPrefix(fp, "/api/upload/chunk"):
		return true
	case strings.Contains(fp, "/appstore/content"), strings.Contains(fp, "/browser/"):
		return true
	case strings.Contains(fp, "/notify/read"), strings.Contains(fp, "/notify/clear"), strings.Contains(fp, "/push/"):
		return true
	case strings.Contains(fp, "/recent") && method == http.MethodPost:
		return true
	case strings.Contains(fp, "/terminal/ws"):
		return true
	case method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions:
		// 关键读操作才在后端记录；打开目录/打开文件/应用启动由前端事件记录，避免列表轮询刷屏
		switch fp {
		case "/api/fs/download", "/api/fs/text", "/api/shared/:id/download":
			return false
		}
		return true
	}
	// 大文件上传原始流
	if method == http.MethodPost && (strings.HasSuffix(fp, "/upload") && strings.Contains(fp, "/shared/")) {
		return true
	}
	return false
}

func mapOperation(method, fp string, body map[string]interface{}) (category, action, targetType string) {
	cat := func(c, a, t string) (string, string, string) { return c, a, t }
	switch {
	case fp == "/api/fs/mkdir" || strings.HasSuffix(fp, "/mkdir"):
		return cat("file", "file.mkdir", "folder")
	case fp == "/api/fs/rename":
		return cat("file", "file.rename", "file")
	case fp == "/api/fs/move":
		return cat("file", "file.move", "file")
	case fp == "/api/fs/copy":
		return cat("file", "file.copy", "file")
	case fp == "/api/fs/cross-copy":
		return cat("file", "file.copy", "file")
	case fp == "/api/fs/cross-move":
		return cat("file", "file.move", "file")
	case fp == "/api/fs/jobs/:id/cancel":
		return cat("file", "file.job_cancel", "task")
	case fp == "/api/fs/delete" || strings.HasSuffix(fp, "/delete"):
		return cat("file", "file.delete", "file")
	case fp == "/api/fs/jobs":
		op, _ := body["op"].(string)
		if op == "move" {
			return cat("file", "file.move_job", "task")
		}
		return cat("file", "file.copy_job", "task")
	case strings.HasPrefix(fp, "/api/fs/jobs/") && strings.HasSuffix(fp, "/cancel"):
		return cat("file", "file.task_cancel", "task")
	case fp == "/api/fs/text" && method == http.MethodPost:
		return cat("file", "file.edit", "file")
	case fp == "/api/fs/text" && method == http.MethodGet:
		return cat("open", "file.open", "file")
	case fp == "/api/fs/download" || strings.HasSuffix(fp, "/download"):
		return cat("open", "file.download", "file")
	case fp == "/api/fs/archive":
		return cat("file", "file.archive", "file")
	case fp == "/api/fs/preview" || fp == "/api/fs/ocr":
		return cat("open", "file.preview", "file")
	case fp == "/api/clip":
		return cat("open", "file.preview", "file")
	case fp == "/api/fs/dup-purge":
		return cat("file", "file.purge", "file")
	case strings.HasPrefix(fp, "/api/fs/pdf/"):
		return cat("file", "file.pdf", "file")
	case fp == "/api/fileversions/restore":
		return cat("file", "file.version_restore", "file")
	case strings.HasPrefix(fp, "/api/upload"):
		if method == http.MethodDelete {
			return cat("file", "file.upload_cancel", "file")
		}
		return cat("file", "file.upload", "file")
	case fp == "/api/recycle/restore":
		return cat("file", "file.recycle_restore", "file")
	case fp == "/api/recycle/purge":
		return cat("file", "file.recycle_purge", "file")
	case fp == "/api/stars":
		return cat("file", "file.star", "file")
	case strings.HasPrefix(fp, "/api/tags"):
		return cat("file", "file.tag", "file")
	case fp == "/api/shares" && method == http.MethodPost:
		return cat("share", "share.create", "share")
	case strings.HasPrefix(fp, "/api/shares/") && method == http.MethodDelete:
		return cat("share", "share.cancel", "share")
	case strings.HasPrefix(fp, "/api/usershares") && method == http.MethodPost:
		return cat("share", "share.create", "share")
	case strings.HasPrefix(fp, "/api/usershares/") && method == http.MethodDelete:
		return cat("share", "share.cancel", "share")
	case strings.HasPrefix(fp, "/api/s/") && strings.HasSuffix(fp, "/save"):
		return cat("share", "share.save", "share")
	case strings.HasPrefix(fp, "/api/offline"):
		if method == http.MethodDelete {
			return cat("file", "file.offline_cancel", "task")
		}
		return cat("file", "file.offline", "task")
	case fp == "/api/users/me" || strings.HasPrefix(fp, "/api/users/me/"):
		return cat("settings", "user.update", "setting")
	case fp == "/api/settings":
		return cat("settings", "settings.update", "setting")
	case strings.HasPrefix(fp, "/api/me/") || strings.HasPrefix(fp, "/api/tokens"):
		return cat("settings", "settings.update", "setting")
	case strings.HasPrefix(fp, "/api/terminal/"):
		if strings.Contains(fp, "/fs/") {
			return cat("file", "file.terminal", "file")
		}
		return cat("settings", "settings.terminal", "setting")
	case fp == "/api/appstore/apps/:id/session":
		return cat("app", "app.open", "app")
	case strings.HasPrefix(fp, "/api/appstore/session/settings"):
		return cat("settings", "settings.update", "setting")
	case strings.HasPrefix(fp, "/api/webhooks"):
		return cat("settings", "settings.webhook", "setting")
	case strings.HasPrefix(fp, "/api/cloud/"):
		return cat("admin", "admin.cloud", "policy")
	case strings.HasPrefix(fp, "/api/admin/users"):
		return cat("admin", "admin.user", "user")
	case strings.HasPrefix(fp, "/api/admin/groups"):
		return cat("admin", "admin.group", "user")
	case strings.HasPrefix(fp, "/api/admin/policies"):
		return cat("admin", "admin.policy", "policy")
	case strings.HasPrefix(fp, "/api/admin/settings"):
		return cat("admin", "admin.settings", "setting")
	case strings.HasPrefix(fp, "/api/admin/apps"), strings.HasPrefix(fp, "/api/admin/appstore"):
		return cat("admin", "admin.app", "app")
	case strings.HasPrefix(fp, "/api/admin/update"):
		return cat("admin", "admin.update", "system")
	case strings.HasPrefix(fp, "/api/admin/"):
		return cat("admin", "admin."+strings.Trim(strings.Split(strings.TrimPrefix(fp, "/api/admin/"), "/")[0], "s"), "admin")
	case strings.HasPrefix(fp, "/api/auth/logout"):
		return cat("auth", "auth.logout", "user")
	}
	return "system", "api." + strings.ToLower(method), "api"
}

func bodyUint(m map[string]interface{}, k string) uint {
	if v, ok := m[k]; ok {
		switch n := v.(type) {
		case float64:
			if n > 0 {
				return uint(n)
			}
		case string:
			if x, err := strconv.ParseUint(n, 10, 64); err == nil {
				return uint(x)
			}
		}
	}
	return 0
}
func bodyStr(m map[string]interface{}, k string) string {
	if v, ok := m[k]; ok {
		if s, ok2 := v.(string); ok2 {
			return s
		}
	}
	return ""
}
func bodyStrList(m map[string]interface{}, k string) []string {
	var out []string
	if arr, ok := m[k].([]interface{}); ok {
		for _, v := range arr {
			if s, ok2 := v.(string); ok2 {
				out = append(out, s)
			}
		}
	}
	return out
}
func policyNameByID(id uint) string {
	if id == 0 {
		return ""
	}
	var p model.Policy
	if err := model.DB.Select("name").First(&p, id).Error; err == nil {
		return p.Name
	}
	return ""
}

func buildOperationEvent(c *gin.Context, u *model.User, method, fp, category, action, targetType string, body map[string]interface{}, status, errMsg string, elapsed int64) model.AuditLog {
	if body == nil {
		body = map[string]interface{}{}
	}
	evt := model.AuditLog{
		UserID: u.ID, Username: u.Username, Category: category, Action: action, TargetType: targetType,
		Status: status, Error: errMsg, DurationMs: elapsed, Source: "web", IP: c.ClientIP(),
		PolicyID: bodyUint(body, "policyId"), DestPolicyID: bodyUint(body, "dstPolicyId"),
		Path: bodyStr(body, "path"), DestPath: bodyStr(body, "dstDir"),
	}
	paths := bodyStrList(body, "paths")
	if len(paths) > 0 && evt.Path == "" {
		evt.Path = paths[0]
		evt.ItemCount = len(paths)
	}
	if items, ok := body["items"].([]interface{}); ok && len(items) > 0 {
		evt.ItemCount = len(items)
		if first, ok2 := items[0].(map[string]interface{}); ok2 {
			if evt.PolicyID == 0 {
				evt.PolicyID = bodyUint(first, "policyId")
			}
			if evt.Path == "" {
				evt.Path = bodyStr(first, "path")
			}
		}
	}
	if name := bodyStr(body, "name"); name != "" && evt.Path != "" && action == "file.mkdir" {
		if evt.Path == "/" {
			evt.Path = "/" + name
		} else {
			evt.Path = strings.TrimSuffix(evt.Path, "/") + "/" + name
		}
	}
	if evt.Path == "" && method == http.MethodGet {
		evt.Path = c.Query("path")
		if evt.PolicyID == 0 {
			if n, err := strconv.ParseUint(c.Query("policyId"), 10, 64); err == nil {
				evt.PolicyID = uint(n)
			}
		}
	}
	if evt.ItemCount == 0 && evt.Path != "" {
		evt.ItemCount = 1
	}
	if evt.PolicyID == 0 {
		evt.PolicyID = bodyUint(body, "policyId")
	}
	evt.PolicyName = policyNameByID(evt.PolicyID)
	evt.DestPolicyName = policyNameByID(evt.DestPolicyID)
	if action == "file.rename" {
		if nn := bodyStr(body, "newName"); nn != "" {
			evt.Detail = fmt.Sprintf("重命名 %s → %s", evt.Path, nn)
			if mb, err := json.Marshal(map[string]string{"newName": nn}); err == nil {
				evt.Meta = string(mb)
			}
		}
	} else {
		label := oplog.ActionLabel(action)
		if evt.DestPath != "" {
			if evt.DestPolicyName != "" {
				evt.Detail = fmt.Sprintf("%s → %s:%s", label, evt.DestPolicyName, evt.DestPath)
			} else {
				evt.Detail = fmt.Sprintf("%s → %s", label, evt.DestPath)
			}
		} else if evt.Path != "" {
			evt.Detail = strings.TrimSpace(label + " " + evt.Path)
		} else {
			evt.Detail = label
		}
	}
	if status != "success" && errMsg != "" {
		evt.Error = errMsg
	}
	return evt
}
