package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/config"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
)

type aliQRHandlerTransport struct {
	calls atomic.Int32
}

func (m *aliQRHandlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	reply := func(code int, body string, cookies ...string) (*http.Response, error) {
		h := make(http.Header)
		for _, c := range cookies {
			h.Add("Set-Cookie", c)
		}
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}
	switch {
	case req.URL.Host == "openapi.alipan.com" && strings.HasPrefix(req.URL.Path, "/oauth/qrcode/"):
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader([]byte{0xff, 0xd8, 0xff, 0xd9})), Request: req}, nil
	case req.URL.Path == "/alicloud/requests":
		return reply(200, `{"text":"https://openapi.alipan.com/oauth/qrcode/sid-h","sid":"sid-h"}`,
			"driver_txt=alicloud_qr; Path=/", "server_use=true; Path=/")
	case req.URL.Path == "/alicloud/callback":
		if !strings.Contains(req.Header.Get("Cookie"), "driver_txt=alicloud_qr") {
			m.calls.Add(10)
			return reply(401, `{"text":"No Cookies"}`)
		}
		if m.calls.Add(1) == 1 {
			return reply(401, `{"text":"Login failed:WaitLogin"}`)
		}
		return reply(200, `{"access_token":"at-h","refresh_token":"rt-handler-ok","expires_in":7200}`)
	default:
		return reply(404, `{}`)
	}
}

func readJSONData(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var resp struct {
		Code int                    `json:"code"`
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid response %s: %v", w.Body.String(), err)
	}
	if resp.Code != 0 {
		t.Fatalf("unexpected code=%d body=%s", resp.Code, w.Body.String())
	}
	return resp.Data
}

func TestAliyunPublicQRAuthFlowWritesRefreshToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(t.TempDir())

	p := model.Policy{Name: "aliyun-qr-test", Letter: "Z", Type: "aliyun", RootPath: "/", Options: `{"auth_mode":"public"}`, Status: "active"}
	if err := model.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	mock := &aliQRHandlerTransport{}
	oldTransport := http.DefaultTransport
	http.DefaultTransport = mock
	defer func() { http.DefaultTransport = oldTransport }()

	h := &CloudAuth{Site: &SiteHandler{Cfg: &config.Config{Secret: []byte("qr-test-secret")}, Fs: &fscore.Service{}}}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", fmt.Sprintf("/api/cloud/auth-url?policyId=%d", p.ID), nil)
	h.AuthURL(c)
	if w.Code != 200 {
		t.Fatalf("auth-url status=%d body=%s", w.Code, w.Body.String())
	}
	urlData := readJSONData(t, w)
	if urlData["mode"] != "qr" || !strings.HasPrefix(urlData["url"].(string), "https://openapi.alipan.com/oauth/qrcode/") {
		t.Fatalf("unexpected auth-url data: %v", urlData)
	}
	if qrImage, _ := urlData["qrImage"].(string); !strings.HasPrefix(qrImage, "data:image/jpeg;base64,") {
		t.Fatalf("qrImage must be inline JPEG data URL, got %v", urlData["qrImage"])
	}
	state, _ := urlData["state"].(string)
	if state == "" {
		t.Fatal("missing state")
	}

	poll := func() map[string]interface{} {
		ww := httptest.NewRecorder()
		cc, _ := gin.CreateTestContext(ww)
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/cloud/auth-status?policyId=%d&state=%s", p.ID, state), nil)
		cc.Request = req
		h.AuthStatus(cc)
		if ww.Code != 200 {
			t.Fatalf("auth-status status=%d body=%s", ww.Code, ww.Body.String())
		}
		return readJSONData(t, ww)
	}
	d1 := poll()
	if d1["pending"] != true || d1["ok"] != false {
		t.Fatalf("expected pending, got %v", d1)
	}
	d2 := poll()
	if d2["ok"] != true || d2["pending"] != false {
		t.Fatalf("expected confirmed, got %v", d2)
	}
	if mock.calls.Load() != 2 {
		t.Fatalf("expected 2 callback polls, got %d", mock.calls.Load())
	}
	var got model.Policy
	if err := model.DB.First(&got, p.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Options, `"refresh_token":"rt-handler-ok"`) {
		t.Fatalf("refresh_token not saved: %s", got.Options)
	}
}
