package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/appstore"
)

// 公开回调路由（ONLYOFFICE Document Server 拉文件/保存回调、公开分享在线编辑）
// 没有登录用户，AppGate 会因 CanUseApp(nil) 拒绝；AppReadyGate 只校验插件实例级就绪。
func TestAppReadyGateAllowsAnonymousWhenPluginReady(t *testing.T) {
	old := appReadyStatus
	defer func() { appReadyStatus = old }()
	appReadyStatus = func(pluginID string) (string, string, bool) {
		if pluginID != "officeeditor" {
			t.Errorf("unexpected plugin id: %s", pluginID)
		}
		return appstore.PluginReady, "", true
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/office/file", AppReadyGate("office"), func(c *gin.Context) {
		c.String(http.StatusOK, "file-ok")
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/office/file?token=ft", nil))
	if w.Code != http.StatusOK || w.Body.String() != "file-ok" {
		t.Fatalf("ready plugin should pass anonymous signed-token request: code=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAppReadyGateRejectsWhenPluginNotReady(t *testing.T) {
	old := appReadyStatus
	defer func() { appReadyStatus = old }()
	appReadyStatus = func(pluginID string) (string, string, bool) {
		return appstore.PluginDisabled, "", true
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/office/file", AppReadyGate("office"), func(c *gin.Context) {
		t.Fatal("handler must not run when plugin is disabled")
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/office/file?token=ft", nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v body=%s", err, w.Body.String())
	}
	if body["code"] != float64(403) || body["msg"] != "该应用已被管理员停用" {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestAppReadyGatePluginRuntimeMissing(t *testing.T) {
	old := appReadyStatus
	defer func() { appReadyStatus = old }()
	appReadyStatus = func(pluginID string) (string, string, bool) {
		return "", "", false
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/office/callback", AppReadyGate("office"), func(c *gin.Context) {
		t.Fatal("handler must not run when plugin runtime is unavailable")
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/office/callback?token=ft", nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v body=%s", err, w.Body.String())
	}
	if body["code"] != float64(503) {
		t.Fatalf("unexpected body: %v", body)
	}
}
