package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cloudpan/internal/config"

	jwt "github.com/golang-jwt/jwt/v5"
)

func testOfficeHandler() *OfficeHandler {
	return &OfficeHandler{Site: &SiteHandler{Cfg: &config.Config{Secret: []byte("test-secret-32-bytes-long-000000")}}}
}

func TestOfficeSaveTicketSignVerify(t *testing.T) {
	h := testOfficeHandler()
	tok := h.signOfficeSaveTicket(officeSaveTicket{
		Kind: "local", PolicyID: 3, Path: "/docs/a.docx", UID: 7, Key: "doc-key-123", DSIndex: 1,
	})
	tk, err := h.verifyOfficeSaveTicket(tok)
	if err != nil {
		t.Fatalf("verify valid ticket: %v", err)
	}
	if tk.PolicyID != 3 || tk.Path != "/docs/a.docx" || tk.UID != 7 || tk.Key != "doc-key-123" || tk.DSIndex != 1 {
		t.Fatalf("unexpected ticket fields: %#v", tk)
	}
	// 篡改载荷必须校验失败
	parts := strings.SplitN(tok, ".", 2)
	if _, err := h.verifyOfficeSaveTicket("x" + parts[0] + "." + parts[1]); err == nil {
		t.Fatal("tampered ticket should be rejected")
	}
	// 过期凭证拒绝
	expired := officeSaveTicket{Kind: "local", Path: "/a.docx", UID: 1, Key: "k", Exp: time.Now().Add(-time.Minute).Unix()}
	raw, _ := json.Marshal(expired)
	mac := hmac.New(sha256.New, h.Site.Cfg.Secret)
	mac.Write(raw)
	if _, err := h.verifyOfficeSaveTicket(base64.RawURLEncoding.EncodeToString(raw) + "." + hex.EncodeToString(mac.Sum(nil))); err == nil {
		t.Fatal("expired ticket should be rejected")
	}
}

func TestOfficeSaveWaiterCorrelation(t *testing.T) {
	cbKey := "p:1:/docs/a.docx"
	ch := registerOfficeSaveWaiter(cbKey, "req-1")
	defer unregisterOfficeSaveWaiter(cbKey, "req-1")
	notifyOfficeSaveWaiters(cbKey, "other-request", officeCallbackEvent{OK: true, Bytes: 1})
	select {
	case ev := <-ch:
		t.Fatalf("unexpected event for other request: %#v", ev)
	default:
	}
	notifyOfficeSaveWaiters(cbKey, "req-1", officeCallbackEvent{OK: true, Bytes: 123, Status: 6, At: 99})
	select {
	case ev := <-ch:
		if !ev.OK || ev.Bytes != 123 || ev.Status != 6 || ev.At != 99 {
			t.Fatalf("unexpected event: %#v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter did not receive correlated callback")
	}
}

func TestOfficeBlockedKeyGuard(t *testing.T) {
	cbKey := cbKeyLocal(2, "/docs/b.docx")
	recordOfficeActiveKey(cbKey, "old-key")
	if isOfficeCallbackKeyBlocked(cbKey, "old-key") {
		t.Fatal("active key must not be blocked before restore")
	}
	blockOfficeActiveKeys(cbKey, "extra-key")
	if !isOfficeCallbackKeyBlocked(cbKey, "old-key") || !isOfficeCallbackKeyBlocked(cbKey, "extra-key") {
		t.Fatal("restored document keys should be blocked")
	}
	if isOfficeCallbackKeyBlocked(cbKey, "new-key") {
		t.Fatal("new document key must not be blocked")
	}
}

func TestCallOfficeForceSaveSignsJWT(t *testing.T) {
	const secret = "ds-jwt-secret-32-bytes-00000000"
	var got map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/coauthoring/CommandService.ashx" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Errorf("bad request json: %v", err)
		}
		_, _ = w.Write([]byte(`{"error":0,"key":"k1"}`))
	}))
	defer srv.Close()
	code, err := callOfficeForceSave(OfficeDS{Name: "ds1", URL: srv.URL, JWT: secret}, "k1", "req-9", 5*time.Second)
	if err != nil || code != 0 {
		t.Fatalf("callOfficeForceSave = %d, %v", code, err)
	}
	if got["c"] != "forcesave" || got["key"] != "k1" || got["userdata"] != "req-9" {
		t.Fatalf("unexpected payload: %#v", got)
	}
	rawTok, _ := got["token"].(string)
	if rawTok == "" {
		t.Fatal("expected signed JWT token in payload")
	}
	parsed, err := jwt.Parse(rawTok, func(tok *jwt.Token) (interface{}, error) { return []byte(secret), nil })
	if err != nil || !parsed.Valid {
		t.Fatalf("invalid command JWT: %v", err)
	}
}
