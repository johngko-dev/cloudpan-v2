// Package sitelicense 是开源版核心的商业插件授权客户端：
// 联网激活（调用官方母程序 /api/license/verify）、本地 Ed25519 验签、
// 授权状态机（valid/grace/expired/invalid）与每日静默续验。
//
// 本包只做客户端校验，不含任何发码/收款能力——那些是母程序专属能力。
package sitelicense

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// LicensePublicKeyB64 官方授权签名 Ed25519 公钥（base64 raw 32 bytes）。
// 对应私钥只保存在官方母程序 private/keys/，开源版无法自行签发授权。
const LicensePublicKeyB64 = "YBAjAIoempM289ir/aTgLUCIQ4pWkDndrDeXPB3vJzM="

// GraceSeconds 离线宽限默认秒数（7 天）；实际以 token 内 graceSec 为准。
const GraceSeconds = 7 * 24 * 3600

// Claims 授权 token 载荷（与母程序签发端字段一致）。
type Claims struct {
	CodeHash string `json:"codeHash"`
	PluginID string `json:"pluginId"`
	Domain   string `json:"domain"`
	IP       string `json:"ip"`
	IssuedAt int64  `json:"issuedAt"`
	Exp      int64  `json:"exp"`
	GraceSec int64  `json:"graceSec"`
}

// ParseToken 校验并解析授权 token。
// token 格式：base64url(payload) + "." + base64url(Ed25519 签名)（均无填充）。
func ParseToken(token string) (*Claims, error) {
	pubRaw, err := base64.StdEncoding.DecodeString(LicensePublicKeyB64)
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		return nil, errors.New("内置授权公钥无效")
	}
	return parseTokenWithKey(token, ed25519.PublicKey(pubRaw))
}

// parseTokenWithKey 用指定公钥验签解析（单测注入测试公钥用）。
func parseTokenWithKey(token string, pub ed25519.PublicKey) (*Claims, error) {
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, errors.New("授权令牌格式不正确")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("授权令牌编码无效")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("授权令牌签名编码无效")
	}
	if !ed25519.Verify(pub, payload, sig) {
		return nil, errors.New("授权令牌签名校验失败")
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, errors.New("授权令牌载荷无效")
	}
	if c.PluginID == "" || c.Exp <= 0 {
		return nil, errors.New("授权令牌内容不完整")
	}
	if c.GraceSec <= 0 {
		c.GraceSec = GraceSeconds
	}
	return &c, nil
}
