package handler

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// 回归：原始流不得依赖 MIME 嗅探把无扩展名/.xht/SVG 等主动内容当同源 HTML 内联执行。
func TestServeSafeContentHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	payload := []byte("<!doctype html><script>alert(1)</script>")
	cases := []struct {
		name, wantCT, wantDisp, wantPrefix string
	}{
		{"evil", "application/octet-stream", "attachment", "attachment;"},
		{"evil.xht", "application/octet-stream", "attachment", "attachment;"},
		{"evil.html", "application/octet-stream", "attachment", "attachment;"},
		{"evil.svg", "image/svg+xml", "attachment", "attachment;"},
		{"evil.svgz", "application/octet-stream", "attachment", "attachment;"},
		{"photo.png", "image/png", "inline", "inline;"},
		{"doc.pdf", "application/pdf", "inline", "inline;"},
		{"note.txt", "text/plain; charset=utf-8", "inline", "inline;"},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/x", nil)
		serveSafeContent(c, tc.name, time.Unix(100, 0), bytes.NewReader(payload), false)
		if got := w.Header().Get("Content-Type"); got != tc.wantCT {
			t.Errorf("%s Content-Type = %q, want %q", tc.name, got, tc.wantCT)
		}
		if got := w.Header().Get("Content-Disposition"); !strings.HasPrefix(got, tc.wantPrefix) {
			t.Errorf("%s Content-Disposition = %q, want prefix %q", tc.name, got, tc.wantPrefix)
		}
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s X-Content-Type-Options = %q", tc.name, got)
		}
	}
	// 强制附件场景：即使安全图片类型也必须 attachment
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/x", nil)
	serveSafeContent(c, "photo.png", time.Unix(100, 0), bytes.NewReader(payload), true)
	if got := w.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("强制附件 Content-Type = %q", got)
	}
	if got := w.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Errorf("强制附件 Content-Disposition = %q", got)
	}
}
