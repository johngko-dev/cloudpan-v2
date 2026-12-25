package handler

import (
	"fmt"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/fscore"
	"cloudpan/internal/middleware"
)

// ---- Office 编辑器 2.1：文档服务诊断与保存回调可视 ----

type officeServerView struct {
	Name      string `json:"name"`
	Healthy   bool   `json:"healthy"`
	LatencyMs int    `json:"latencyMs"`
	Active    bool   `json:"active"`
	Priority  int    `json:"priority"`
	Message   string `json:"message"`
	URL       string `json:"url,omitempty"`
}

// OfficeServers 登录用户查看 Document Server 健康状态：
// 默认返回缓存（超过 30s 或 ?refresh=1 时并发探测一次，单台 4s 超时）；
// 普通用户隐藏备用 DS 地址，管理员可见，绝不返回 JWT 密钥。
func (h *OfficeHandler) OfficeServers(c *gin.Context) {
	list := dsList()
	if len(list) == 0 {
		dto.OK(c, gin.H{
			"configured": false, "servers": []officeServerView{}, "activeIndex": -1,
			"activeName": "", "activeHealthy": false, "activeMessage": "",
			"jwtEnabled": false, "lastCheck": int64(0), "checkedAt": time.Now().Unix(), "total": 0,
		})
		return
	}
	dsHealth.Lock()
	last := dsHealth.LastCheck
	_, hasFirst := dsHealth.Healthy[keyOf(list[0])]
	dsHealth.Unlock()
	if c.Query("refresh") == "1" || !hasFirst || time.Now().Unix()-last > 30 {
		probeDSAll(list, 4*time.Second)
	}
	dsHealth.Lock()
	healthy := make(map[string]bool, len(list))
	lat := make(map[string]int, len(list))
	msgs := make(map[string]string, len(list))
	last = dsHealth.LastCheck
	for _, d := range list {
		k := keyOf(d)
		healthy[k] = dsHealth.Healthy[k]
		lat[k] = dsHealth.LatencyMs[k]
		msgs[k] = dsHealth.Messages[k]
	}
	dsHealth.Unlock()

	// 与 activeDSWithIndex 一致：健康者优先，全不健康回退第一台
	actIdx := 0
	for i, d := range list {
		if healthy[keyOf(d)] {
			actIdx = i
			break
		}
	}
	isAdmin := false
	if u := middleware.CurrentUser(c); u != nil && u.Role == "admin" {
		isAdmin = true
	}
	out := make([]officeServerView, 0, len(list))
	for i, d := range list {
		k := keyOf(d)
		msg := msgs[k]
		if msg == "" {
			if healthy[k] {
				msg = "正常"
			} else {
				msg = "尚未检测"
			}
		}
		v := officeServerView{
			Name: d.Name, Healthy: healthy[k], LatencyMs: lat[k], Priority: d.Priority,
			Active: i == actIdx, Message: msg,
		}
		if isAdmin {
			v.URL = d.URL
		}
		out = append(out, v)
	}
	dto.OK(c, gin.H{
		"configured": true, "servers": out, "activeIndex": actIdx,
		"activeName": list[actIdx].Name, "activeHealthy": healthy[keyOf(list[actIdx])],
		"activeMessage": out[actIdx].Message, "jwtEnabled": list[actIdx].JWT != "",
		"lastCheck": last, "checkedAt": time.Now().Unix(), "total": len(list),
	})
}

// officeCallbackEvent 一次 DS 回调状态（内存保留最近 12 条/文件，重启清空，仅作可视化提示）
type officeCallbackEvent struct {
	At     int64  `json:"at"`
	Status int    `json:"status"`
	Event  string `json:"event"`
	Text   string `json:"text"`
	OK     bool   `json:"ok"`
	Bytes  int64  `json:"bytes,omitempty"`
	Key    string `json:"key,omitempty"` // DS 回调里的 docKey 前 8 位，仅用于关联提示
}

var officeCallbackLog = struct {
	sync.Mutex
	m map[string][]officeCallbackEvent
}{m: map[string][]officeCallbackEvent{}}

func cbKeyLocal(policyID uint, p string) string {
	return fmt.Sprintf("p:%d:%s", policyID, strings.TrimPrefix(path.Clean("/"+p), "/"))
}

func cbKeyShared(shareID uint, rel string) string {
	return fmt.Sprintf("sh:%d:%s", shareID, strings.TrimPrefix(strings.TrimSpace(rel), "/"))
}

func cbKeyPub(token, rel string) string {
	return fmt.Sprintf("pub:%s:%s", token, strings.TrimPrefix(strings.TrimSpace(rel), "/"))
}

func recordOfficeCallback(key string, ev officeCallbackEvent) {
	if key == "" {
		return
	}
	if ev.At == 0 {
		ev.At = time.Now().Unix()
	}
	if len(ev.Text) > 160 {
		ev.Text = ev.Text[:160] + "…"
	}
	officeCallbackLog.Lock()
	defer officeCallbackLog.Unlock()
	list := append([]officeCallbackEvent{ev}, officeCallbackLog.m[key]...)
	if len(list) > 12 {
		list = list[:12]
	}
	officeCallbackLog.m[key] = list
	// 顺手清理长期无活动的键，避免内存无限增长
	if len(officeCallbackLog.m) > 256 {
		cutoff := time.Now().Add(-6 * time.Hour).Unix()
		for k, evs := range officeCallbackLog.m {
			if len(evs) == 0 || evs[0].At < cutoff {
				delete(officeCallbackLog.m, k)
			}
		}
	}
}

func callbackStatusDefaults(status int) (event, text string, ok bool) {
	switch status {
	case 1:
		return "editing", "文档正在编辑", true
	case 2:
		return "save", "收到保存回调，正在写回", false
	case 3:
		return "save_error", "Document Server 报告保存出错（status=3）", false
	case 4:
		return "closed", "文档已关闭，无待保存内容", true
	case 6:
		return "forcesave", "收到强制保存回调，正在写回", false
	case 7:
		return "force_save_error", "Document Server 报告强制保存出错（status=7）", false
	default:
		return "callback", fmt.Sprintf("收到回调状态 %d", status), true
	}
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

// OfficeCallbackStatus 登录用户查看某文档最近收到的 Document Server 回调（保存结果）
// 本地盘：?policyId=&path=；共享盘：?shareId=&rel=
func (h *OfficeHandler) OfficeCallbackStatus(c *gin.Context) {
	u := middleware.CurrentUser(c)
	x := ctxOf(c)
	shareID := parseUintQuery(c, "shareId")
	policyID := parseUintQuery(c, "policyId")
	if shareID == 0 && policyID == 0 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	var key string
	if shareID != 0 {
		if h.LoadShare == nil {
			dto.Fail(c, 500, "共享服务不可用")
			return
		}
		sh, dd, ok := h.LoadShare(c, shareID)
		if !ok {
			return
		}
		full, ok := userShareFull(sh, c.Query("rel"))
		if !ok {
			dto.Fail(c, 403, "路径越界")
			return
		}
		if _, err := dd.Stat(full); err != nil {
			dto.Fail(c, 404, "文件不存在")
			return
		}
		key = cbKeyShared(shareID, c.Query("rel"))
	} else {
		v, err := fscore.Clean(c.Query("path"))
		if err != nil {
			dto.Fail(c, 400, "参数错误")
			return
		}
		_, dd, err := h.Site.Fs.Resolve(u, x.group, policyID)
		if err != nil {
			dto.Fail(c, 403, err.Error())
			return
		}
		if _, err := dd.Stat(v); err != nil {
			dto.Fail(c, 404, "文件不存在")
			return
		}
		key = cbKeyLocal(policyID, v)
	}
	officeCallbackLog.Lock()
	src := officeCallbackLog.m[key]
	events := make([]officeCallbackEvent, len(src))
	copy(events, src)
	officeCallbackLog.Unlock()
	if events == nil {
		events = []officeCallbackEvent{}
	}
	dto.OK(c, gin.H{"events": events})
}
