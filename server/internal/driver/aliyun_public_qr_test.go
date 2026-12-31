package driver

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type aliyunQRMockTransport struct {
	t        *testing.T
	pollStep int
}

func (m *aliyunQRMockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.t.Helper()
	reply := func(code int, body string, setCookies ...string) (*http.Response, error) {
		h := make(http.Header)
		for _, c := range setCookies {
			h.Add("Set-Cookie", c)
		}
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}
	switch req.URL.Path {
	case "/alicloud/requests":
		q := req.URL.Query()
		if q.Get("driver") != "alicloud" || q.Get("driver_txt") != "alicloud_qr" || q.Get("server_use") != "true" {
			m.t.Errorf("unexpected requests query: %v", q)
		}
		return reply(200, `{"text":"https://openapi.alipan.com/oauth/qrcode/sid-1","sid":"sid-1"}`,
			"driver_txt=alicloud_qr; Path=/",
			"server_use=true; Path=/")
	case "/alicloud/callback":
		q := req.URL.Query()
		if q.Get("driver") != "alicloud" || q.Get("driver_txt") != "alicloud_qr" || q.Get("code") != "sid-1" || q.Get("grant_type") != "authorization_code" {
			m.t.Errorf("unexpected callback query: %v", q)
		}
		ck := req.Header.Get("Cookie")
		if !strings.Contains(ck, "driver_txt=alicloud_qr") || !strings.Contains(ck, "server_use=true") {
			m.t.Errorf("callback missing cookie: %q", ck)
		}
		m.pollStep++
		switch m.pollStep {
		case 1:
			return reply(401, `{"text":"Login failed:WaitLogin"}`)
		case 2:
			return reply(401, `{"text":"Login failed:ScanSuccess"}`)
		default:
			return reply(200, `{"access_token":"at-1","refresh_token":"rt-1","expires_in":7200}`)
		}
	default:
		m.t.Errorf("unexpected request: %s", req.URL.String())
		return reply(404, `{}`)
	}
}

func TestAliyunPublicQRStartAndPoll(t *testing.T) {
	oldClient, oldBase := aliClient, openListBase
	defer func() { aliClient, openListBase = oldClient, oldBase }()
	mock := &aliyunQRMockTransport{t: t}
	aliClient = &http.Client{Transport: mock}
	openListBase = "https://api.oplist.test"

	qrURL, sid, cookie, err := AliyunPublicQRStart()
	if err != nil {
		t.Fatalf("start failed: %v", err)
	}
	if qrURL != "https://openapi.alipan.com/oauth/qrcode/sid-1" || sid != "sid-1" {
		t.Fatalf("unexpected start result: url=%q sid=%q", qrURL, sid)
	}
	if !strings.Contains(cookie, "driver_txt=alicloud_qr") || !strings.Contains(cookie, "server_use=true") {
		t.Fatalf("unexpected cookie: %q", cookie)
	}

	state, rt, msg, err := AliyunPublicQRPoll(sid, cookie)
	if err != nil || state != "pending" || rt != "" || !strings.Contains(msg, "等待") {
		t.Fatalf("poll1 = (%q,%q,%q,%v)", state, rt, msg, err)
	}
	state, rt, msg, err = AliyunPublicQRPoll(sid, cookie)
	if err != nil || state != "pending" || rt != "" || !strings.Contains(msg, "已扫码") {
		t.Fatalf("poll2 = (%q,%q,%q,%v)", state, rt, msg, err)
	}
	state, rt, msg, err = AliyunPublicQRPoll(sid, cookie)
	if err != nil || state != "confirmed" || rt != "rt-1" {
		t.Fatalf("poll3 = (%q,%q,%q,%v)", state, rt, msg, err)
	}
}

type aliyunQRExpiredTransport struct{}

func (aliyunQRExpiredTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/alicloud/requests" {
		return &http.Response{StatusCode: 500, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"text":"upstream unavailable"}`)), Request: req}, nil
	}
	return &http.Response{StatusCode: 401, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"text":"Login failed:QRCodeExpired"}`)), Request: req}, nil
}

func TestAliyunPublicQRErrors(t *testing.T) {
	oldClient, oldBase := aliClient, openListBase
	defer func() { aliClient, openListBase = oldClient, oldBase }()
	aliClient = &http.Client{Transport: aliyunQRExpiredTransport{}}
	openListBase = "https://api.oplist.test"

	if _, _, _, err := AliyunPublicQRStart(); err == nil || !strings.Contains(err.Error(), "获取扫码授权二维码失败") {
		t.Fatalf("expected start error, got %v", err)
	}
	state, rt, msg, err := AliyunPublicQRPoll("sid-x", "driver_txt=alicloud_qr; server_use=true")
	if err != nil || state != "expired" || rt != "" || !strings.Contains(msg, "过期") {
		t.Fatalf("expired poll = (%q,%q,%q,%v)", state, rt, msg, err)
	}
}
