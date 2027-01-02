package sitelicense

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"cloudpan/internal/model"
)

// signToken 用测试私钥按官方格式签发 token（母程序签发端同构）。
func signToken(t *testing.T, priv ed25519.PrivateKey, claims Claims) string {
	t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestParseTokenRoundTrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	claims := Claims{CodeHash: "abc", PluginID: "demo", Domain: "a.com", IP: "1.2.3.4", IssuedAt: time.Now().Unix(), Exp: time.Now().Add(24 * time.Hour).Unix(), GraceSec: GraceSeconds}
	token := signToken(t, priv, claims)
	got, err := parseTokenWithKey(token, pub)
	if err != nil {
		t.Fatalf("合法 token 解析失败: %v", err)
	}
	if got.PluginID != "demo" || got.Domain != "a.com" || got.Exp != claims.Exp {
		t.Fatalf("claims 不一致: %+v", got)
	}
	if got.GraceSec != GraceSeconds {
		t.Fatalf("graceSec 应回填默认值")
	}
}

func TestParseTokenRejects(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	claims := Claims{PluginID: "demo", Exp: time.Now().Add(time.Hour).Unix(), GraceSec: GraceSeconds}

	// 错误公钥
	if _, err := parseTokenWithKey(signToken(t, priv, claims), otherPub); err == nil {
		t.Fatal("他钥签名应被拒绝")
	}
	// 篡改载荷
	tok := signToken(t, priv, claims)
	if _, err := parseTokenWithKey(tok[:len(tok)-4]+"AAAA", pub); err == nil {
		t.Fatal("篡改 token 应被拒绝")
	}
	// 格式错误
	for _, bad := range []string{"", "abc", "a.b.c", "!.!"} {
		if _, err := parseTokenWithKey(bad, pub); err == nil {
			t.Fatalf("非法格式 %q 应被拒绝", bad)
		}
	}
	// 载荷缺 pluginId/exp
	if _, err := parseTokenWithKey(signToken(t, priv, Claims{Exp: 1}), pub); err == nil {
		t.Fatal("缺 pluginId 应被拒绝")
	}
}

func TestEffectiveStatus(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		row  model.SiteLicense
		want string
	}{
		{"无 token", model.SiteLicense{Status: model.SiteLicenseValid}, model.SiteLicenseUnlicensed},
		{"invalid 保持", model.SiteLicense{Token: "x", Status: model.SiteLicenseInvalid, Exp: now.Add(time.Hour).Unix()}, model.SiteLicenseInvalid},
		{"未到期 valid", model.SiteLicense{Token: "x", Status: model.SiteLicenseValid, Exp: now.Add(time.Hour).Unix(), GraceUntil: now.Add(48 * time.Hour).Unix()}, model.SiteLicenseValid},
		{"到期后宽限 grace", model.SiteLicense{Token: "x", Status: model.SiteLicenseValid, Exp: now.Add(-time.Hour).Unix(), GraceUntil: now.Add(time.Hour).Unix()}, model.SiteLicenseGrace},
		{"超宽限 expired", model.SiteLicense{Token: "x", Status: model.SiteLicenseValid, Exp: now.Add(-48 * time.Hour).Unix(), GraceUntil: now.Add(-time.Hour).Unix()}, model.SiteLicenseExpired},
	}
	for _, cs := range cases {
		if got := EffectiveStatus(cs.row, now); got != cs.want {
			t.Errorf("%s: 期望 %s 实际 %s", cs.name, cs.want, got)
		}
	}
}

func TestMaskCode(t *testing.T) {
	if got := MaskCode("CPL-ABCD-EFGH-JKLM-NPQR"); got != "CPL-ABCD****NPQR" {
		t.Fatalf("掩码异常: %q", got)
	}
	if got := MaskCode("short"); got != "shor****" {
		t.Fatalf("短码掩码异常: %q", got)
	}
	if got := MaskCode(""); got != "" {
		t.Fatalf("空码应为空: %q", got)
	}
}

func TestSealUnsealRoundTrip(t *testing.T) {
	s := &Service{secret: []byte("test-secret-key-32-bytes-long!!")}
	plain := "CPL-TEST-CODE-1234"
	enc := s.seal(plain)
	if enc == "" || enc == plain {
		t.Fatal("密封结果无效")
	}
	if got := s.unseal(enc); got != plain {
		t.Fatalf("解密封不一致: %q", got)
	}
	// 错误密钥解不开
	s2 := &Service{secret: []byte("another-secret-key-32-bytes!!")}
	if got := s2.unseal(enc); got != "" {
		t.Fatal("异密钥应解不开")
	}
	if got := s.unseal("not-base64!!!"); got != "" {
		t.Fatal("非法密文应返回空")
	}
}