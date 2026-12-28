package middleware

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 安全关键纯函数：日志脱敏与 CSP/frame 例外清单——回归即凭据泄露/点击劫持面扩大
func TestRedactQueryValues(t *testing.T) {
	set := map[string]struct{}{"t": {}, "token": {}, "st": {}, "pt": {}}
	cases := []struct{ in, want string }{
		{"/api/fs/raw?path=a&t=eyJhbGci&x=1", "/api/fs/raw?path=a&t=***&x=1"},
		{"/api/fs/raw?t=abc", "/api/fs/raw?t=***"},             // 单参数
		{"/api/fs/raw?x=1", "/api/fs/raw?x=1"},                 // 非敏感参数不动
		{"/api/fs/raw", "/api/fs/raw"},                         // 无 query 原样
		{"/api/fs/raw?t=", "/api/fs/raw?t=***"},                // 空值也打码
		{"/api/fs/raw?pt=1&st=2", "/api/fs/raw?pt=***&st=***"}, // 多敏感参数
	}
	for _, c := range cases {
		if got := redactQueryValues(c.in, set); got != c.want {
			t.Errorf("redactQueryValues(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// 脱敏后不得残留原始凭据
	if strings.Contains(redactQueryValues("/x?t=SECRETJWT", set), "SECRETJWT") {
		t.Fatal("脱敏后仍残留凭据")
	}
}

func TestRedactShareToken(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/api/s/TOKEN123/fs/list?p=1", "/api/s/***/fs/list?p=1"},
		{"/api/s/TOKEN", "/api/s/***"},
		{"/api/fs/raw", "/api/fs/raw"}, // 非分享路径原样
	}
	for _, c := range cases {
		if got := redactShareToken(c.in); got != c.want {
			t.Errorf("redactShareToken(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if strings.Contains(redactShareToken("/api/s/TOKEN"), "TOKEN") {
		t.Fatal("分享令牌未打码")
	}
}

func TestFrameableVendorPath(t *testing.T) {
	yes := []string{"/vendor/mindmap/index.html", "/vendor/pdfjs/web/viewer.html", "/vendor/drawio/embed.html", "/webapps/cad/index.html"}
	no := []string{"/vendor/other/x.html", "/api/fs/raw", "/index.html", "/vendor/mindmapX/y"}
	for _, p := range yes {
		if !frameableVendorPath(p) {
			t.Errorf("frameableVendorPath(%q) 应为 true", p)
		}
	}
	for _, p := range no {
		if frameableVendorPath(p) {
			t.Errorf("frameableVendorPath(%q) 应为 false", p)
		}
	}
}

func TestGuestWriteAllowlist(t *testing.T) {
	yes := []string{"/api/fs/mkdir", "/api/fs/delete", "/api/upload/chunk/9/3", "/api/upload/complete/9"}
	no := []string{"/api/settings", "/api/shares", "/api/auth/login", "/api/uploadx/9"} // 前缀白名单不得被相似路径绕过
	for _, p := range yes {
		if !guestWriteAllowed(p) {
			t.Errorf("guestWriteAllowed(%q) 应为 true", p)
		}
	}
	for _, p := range no {
		if guestWriteAllowed(p) {
			t.Errorf("guestWriteAllowed(%q) 应为 false（default-deny）", p)
		}
	}
}

// 回归：归档密码参数即使未在 main.go 显式列出，AccessLogger 也必须默认脱敏。
func TestAccessLoggerRedactsPasswordByDefault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	old := gin.DefaultWriter
	gin.DefaultWriter = &buf
	defer func() { gin.DefaultWriter = old }()
	r := gin.New()
	r.Use(AccessLogger("t"))
	r.GET("/api/fs/archive/list", func(c *gin.Context) { c.String(200, "ok") })
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/fs/archive/list?path=/a.zip&password=SuperSecret123&t=JWT", nil)
	r.ServeHTTP(w, req)
	out := buf.String()
	if strings.Contains(out, "SuperSecret123") || strings.Contains(out, "JWT") {
		t.Fatalf("访问日志泄漏密码/令牌: %s", out)
	}
	if !strings.Contains(out, "password=***") {
		t.Fatalf("访问日志未打码 password: %s", out)
	}
}
