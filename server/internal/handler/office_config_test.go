package handler

import (
	"testing"

	jwt "github.com/golang-jwt/jwt/v5"
)

func assertOfficeCompactCustomization(t *testing.T, cfg map[string]interface{}) {
	t.Helper()
	ec, ok := cfg["editorConfig"].(map[string]interface{})
	if !ok {
		t.Fatalf("editorConfig missing or wrong type: %#v", cfg["editorConfig"])
	}
	cust, ok := ec["customization"].(map[string]interface{})
	if !ok {
		t.Fatalf("customization missing or wrong type: %#v", ec["customization"])
	}
	for _, key := range []string{"compactHeader", "compactToolbar", "toolbarNoTabs", "toolbarHideFileName", "hideRulers", "autosave", "forcesave"} {
		v, ok := cust[key].(bool)
		if !ok || !v {
			t.Errorf("customization[%q] = %#v, want true", key, cust[key])
		}
	}
}

func TestBuildOfficeConfigCompactWithoutJWT(t *testing.T) {
	h := &OfficeHandler{}
	cfg := h.buildOfficeConfig(
		"https://yun.example.com", "", "key-1", "会议纪要.docx", "docx", "word", "edit", "ft-1",
		map[string]interface{}{"id": "u1", "name": "测试用户"},
	)
	assertOfficeCompactCustomization(t, cfg)
	if _, exists := cfg["token"]; exists {
		t.Fatalf("token must be absent when JWT secret is empty")
	}
	doc := cfg["document"].(map[string]interface{})
	if doc["title"] != "会议纪要.docx" || doc["fileType"] != "docx" {
		t.Errorf("unexpected document config: %#v", doc)
	}
	ec := cfg["editorConfig"].(map[string]interface{})
	if ec["callbackUrl"] != "https://yun.example.com/api/office/callback?token=ft-1" {
		t.Errorf("unexpected callbackUrl: %v", ec["callbackUrl"])
	}
	if ec["mode"] != "edit" {
		t.Errorf("unexpected mode: %v", ec["mode"])
	}
}

func TestBuildOfficeConfigCompactSignedWithJWT(t *testing.T) {
	const secret = "test-secret-32-bytes-long-000000"
	h := &OfficeHandler{}
	cfg := h.buildOfficeConfig(
		"https://yun.example.com", secret, "key-2", "费用预算.xlsx", "xlsx", "cell", "edit", "ft-2",
		map[string]interface{}{"id": "u2", "name": "测试用户"},
	)
	assertOfficeCompactCustomization(t, cfg)
	raw, ok := cfg["token"].(string)
	if !ok || raw == "" {
		t.Fatalf("expected signed token when JWT secret is provided")
	}
	parsed, err := jwt.Parse(raw, func(tok *jwt.Token) (interface{}, error) {
		if tok.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			t.Fatalf("unexpected alg: %s", tok.Method.Alg())
		}
		return []byte(secret), nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("signed token invalid: %v", err)
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("claims type unexpected: %T", parsed.Claims)
	}
	if claims["documentType"] != "cell" {
		t.Errorf("claims documentType = %v, want cell", claims["documentType"])
	}
	ec, ok := claims["editorConfig"].(map[string]interface{})
	if !ok {
		t.Fatalf("claims editorConfig missing: %#v", claims["editorConfig"])
	}
	cust, ok := ec["customization"].(map[string]interface{})
	if !ok {
		t.Fatalf("claims customization missing: %#v", ec["customization"])
	}
	for _, key := range []string{"compactHeader", "compactToolbar", "toolbarNoTabs", "toolbarHideFileName", "hideRulers"} {
		if v, ok := cust[key].(bool); !ok || !v {
			t.Errorf("signed claims customization[%q] = %#v, want true", key, cust[key])
		}
	}
}
