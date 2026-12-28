package handler

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/config"
	"cloudpan/internal/model"
)

// 回归：Web Push 推送端点必须经过 SSRF 校验，内网/环回/元数据地址直接拒绝。
func TestPushEndpointSSRFRejected(t *testing.T) {
	bad := []string{
		"http://example.com/push",        // 必须 https
		"https://127.0.0.1/push",         // 环回
		"https://10.0.0.5/push",          // 私网
		"https://169.254.169.254/latest", // 云元数据
		"https://localhost/push",         // 保留主机名
	}
	for _, ep := range bad {
		if err := pushOne(model.PushSub{Endpoint: ep}, []byte("x")); err == nil {
			t.Errorf("pushOne(%q) 应被拒绝", ep)
		}
	}
}

// 回归：浏览器代理绝不允许顶层文档导航打开（仅允许插件 iframe 内加载）。
func TestBrowserProxyRejectsTopLevelNavigation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &BrowserHandler{}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest("GET", "/api/browser/proxy/aHR0cHM6Ly9leGFtcGxlLmNvbQ", nil)
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	c.Request = req
	h.Proxy(c)
	if w.Code != 403 {
		t.Fatalf("顶层打开代理页应返回 403，实际 %d body=%s", w.Code, w.Body.String())
	}
}

// 回归：直链每次访问都必须重新校验属主状态、策略状态和用户组权限，不能只验签名。
func TestDlinkServeRejectsRevokedOwnerOrPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)

	var p model.Policy
	if err := model.DB.Where("letter = ?", "C").First(&p).Error; err != nil {
		t.Fatal(err)
	}
	var admin model.User
	if err := model.DB.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatal(err)
	}
	h := &DLHandler{Site: &SiteHandler{Cfg: &config.Config{Secret: []byte("dlink-test-secret")}}}
	serve := func(uid uint) int {
		tok := h.sign(officeTarget{PolicyID: p.ID, UID: uid, Path: "/x.txt"}, time.Hour)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/dl?token="+tok, nil)
		h.Serve(c)
		return w.Code
	}

	// 1) 属主被禁用
	model.DB.Model(&model.User{}).Where("id = ?", admin.ID).Update("disabled", true)
	if got := serve(admin.ID); got != 403 {
		t.Errorf("禁用属主的直链应 403，实际 %d", got)
	}
	model.DB.Model(&model.User{}).Where("id = ?", admin.ID).Update("disabled", false)

	// 2) 策略被停用
	model.DB.Model(&model.Policy{}).Where("id = ?", p.ID).Update("status", "disabled")
	if got := serve(admin.ID); got != 403 {
		t.Errorf("策略停用后的直链应 403，实际 %d", got)
	}
	model.DB.Model(&model.Policy{}).Where("id = ?", p.ID).Update("status", "active")

	// 3) 普通用户被移出有权访问该策略的用户组
	bob := model.User{Username: "dlink-bob", PasswordHash: "x", Role: "user", GroupID: 9999}
	if err := model.DB.Create(&bob).Error; err != nil {
		t.Fatal(err)
	}
	if got := serve(bob.ID); got != 403 {
		t.Errorf("无策略权限用户的直链应 403，实际 %d", got)
	}
}
