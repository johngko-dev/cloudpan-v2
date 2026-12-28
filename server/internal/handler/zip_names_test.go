package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWantsLegacyWindowsZipNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		ua   string
		lang string
		want bool
	}{
		{"win-edge-zh", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/140 Safari/537.36 Edg/140", "zh-CN,zh;q=0.9,en;q=0.8", true},
		{"win-chrome-zh-hans", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/140", "zh-Hans-CN,zh;q=0.9", true},
		{"win-en", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/140", "en-US,en;q=0.9", false},
		{"win-zh-q0", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/140", "zh-CN;q=0,en;q=0.9", false},
		{"mac-zh", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605", "zh-CN,zh;q=0.9", false},
		{"linux-zh", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140", "zh-CN", false},
		{"android-zh", "Mozilla/5.0 (Linux; Android 15; Pixel 9) Chrome/140 Mobile Safari/537.36", "zh-CN,zh;q=0.9", false},
		{"ios-zh", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Mobile/15E148 Safari/604.1", "zh-CN,zh;q=0.9", false},
		{"empty", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/api/fs/download", nil)
			if tc.ua != "" {
				c.Request.Header.Set("User-Agent", tc.ua)
			}
			if tc.lang != "" {
				c.Request.Header.Set("Accept-Language", tc.lang)
			}
			if got := wantsLegacyWindowsZipNames(c); got != tc.want {
				t.Errorf("wantsLegacyWindowsZipNames = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCompressTaskPropsLegacyChineseNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		ua   string
		lang string
		want bool
	}{
		{"win-zh", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Edg/140", "zh-CN,zh;q=0.9", true},
		{"win-en", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/140", "en-US,en;q=0.9", false},
		{"mac-zh", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605", "zh-CN,zh;q=0.9", false},
		{"linux-zh", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140", "zh-CN", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/api/fs/archive", nil)
			c.Request.Header.Set("User-Agent", tc.ua)
			c.Request.Header.Set("Accept-Language", tc.lang)
			raw := compressTaskProps(c, 7, []string{"/我的文档"}, "out.zip")
			var props struct {
				PolicyID           uint     `json:"policyId"`
				Paths              []string `json:"paths"`
				Name               string   `json:"name"`
				LegacyChineseNames bool     `json:"legacyChineseNames"`
			}
			if err := json.Unmarshal([]byte(raw), &props); err != nil {
				t.Fatalf("unmarshal props: %v", err)
			}
			if props.PolicyID != 7 || len(props.Paths) != 1 || props.Paths[0] != "/我的文档" || props.Name != "out.zip" {
				t.Fatalf("unexpected props: %s", raw)
			}
			if props.LegacyChineseNames != tc.want {
				t.Errorf("legacyChineseNames = %v, want %v; props=%s", props.LegacyChineseNames, tc.want, raw)
			}
		})
	}
}
