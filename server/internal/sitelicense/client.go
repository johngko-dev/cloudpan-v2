package sitelicense

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"cloudpan/internal/model"

	"gorm.io/gorm"
)

// Service 授权客户端：联网激活、本地验签、状态机维护与静默续验。
type Service struct {
	ServerURL string // 官方授权服务器根地址（如 https://yun.johngko.com）
	secret    []byte // AES-256-GCM 密封授权码明文用（核心 JWT 密钥派生）
	Client    *http.Client
	ipCache   sync.Map // key "ip" -> struct{ip string; at time.Time}
}

var Default *Service

func Init(serverURL string, secret []byte) *Service {
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	s := &Service{ServerURL: serverURL, secret: secret, Client: &http.Client{Timeout: 20 * time.Second}}
	Default = s
	return s
}

// ---------- 授权码明文密封存储（AES-256-GCM，密钥 = SHA-256(核心 secret)） ----------

func (s *Service) seal(plain string) string {
	if plain == "" {
		return ""
	}
	key := sha256.Sum256(s.secret)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil))
}

func (s *Service) unseal(stored string) string {
	if stored == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return ""
	}
	key := sha256.Sum256(s.secret)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(raw) < gcm.NonceSize() {
		return ""
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

// MaskCode 授权码掩码（保留前缀与末 4 位，用于展示）。
func MaskCode(code string) string {
	code = strings.TrimSpace(code)
	if len(code) <= 12 {
		if code == "" {
			return ""
		}
		return code[:4] + "****"
	}
	return code[:8] + "****" + code[len(code)-4:]
}

// ---------- 激活 ----------

type verifyResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Token    string `json:"token"`
		Exp      int64  `json:"exp"`
		GraceSec int64  `json:"graceSec"`
		Domain   string `json:"domain"`
		IP       string `json:"ip"`
	} `json:"data"`
}

// Activate 用授权码联网激活（或续验）单个插件的授权。
// domain/ip 为本站标识；服务端按「首次激活自动绑定、后续强校验一致」处理。
func (s *Service) Activate(ctx context.Context, pluginID, code, domain, ip string) (*model.SiteLicense, error) {
	pluginID = strings.TrimSpace(pluginID)
	code = strings.TrimSpace(code)
	if pluginID == "" || code == "" {
		return nil, errors.New("请填写插件 ID 与授权码")
	}
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	body, _ := json.Marshal(map[string]any{
		"code": code, "domain": strings.TrimSpace(domain), "ip": strings.TrimSpace(ip),
		"pluginId": pluginID, "nonce": base64.StdEncoding.EncodeToString(nonce),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.ServerURL+"/api/license/verify", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接授权服务器：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("授权服务器返回 HTTP %d", resp.StatusCode)
	}
	var vr verifyResponse
	if err := json.Unmarshal(raw, &vr); err != nil {
		return nil, errors.New("授权服务器响应格式无效")
	}
	if vr.Code != 0 || strings.TrimSpace(vr.Data.Token) == "" {
		msg := strings.TrimSpace(vr.Msg)
		if msg == "" {
			msg = "授权校验未通过"
		}
		return nil, errors.New(msg)
	}
	claims, err := ParseToken(vr.Data.Token)
	if err != nil {
		return nil, err
	}
	if claims.PluginID != pluginID {
		return nil, fmt.Errorf("授权码与插件不匹配（签发对象为 %s）", claims.PluginID)
	}
	now := time.Now()
	row := model.SiteLicense{
		PluginID:   pluginID,
		CodeMasked: MaskCode(code),
		CodeEnc:    s.seal(code),
		Token:      vr.Data.Token,
		Domain:     strings.TrimSpace(vr.Data.Domain),
		IP:         strings.TrimSpace(vr.Data.IP),
		Status:     model.SiteLicenseValid,
		Exp:        claims.Exp,
		GraceUntil: claims.Exp + claims.GraceSec,
		// 立即按到期时间重算（防止服务器时钟差异导致刚激活就过期/宽限）
		LastVerifiedAt: now.Unix(),
		LastError:      "",
		ActivatedAt:    now.Unix(),
		UpdatedAt:      now,
	}
	row.Status = EffectiveStatus(row, now)
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		var cur model.SiteLicense
		if e := tx.Where("plugin_id = ?", pluginID).First(&cur).Error; e == nil {
			row.ActivatedAt = cur.ActivatedAt // 续验保留首次激活时间
			return tx.Model(&cur).Updates(map[string]any{
				"code_masked": row.CodeMasked, "code_enc": row.CodeEnc, "token": row.Token,
				"domain": row.Domain, "ip": row.IP, "status": row.Status, "exp": row.Exp,
				"grace_until": row.GraceUntil, "last_verified_at": row.LastVerifiedAt,
				"last_error": "", "updated_at": now,
			}).Error
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		return nil, fmt.Errorf("保存授权记录失败：%w", err)
	}
	return &row, nil
}

// EffectiveStatus 按当前时间计算实际授权状态（到期/宽限由 token 的 exp+graceSec 决定）。
func EffectiveStatus(row model.SiteLicense, now time.Time) string {
	if row.Token == "" {
		return model.SiteLicenseUnlicensed
	}
	if row.Status == model.SiteLicenseInvalid {
		return model.SiteLicenseInvalid
	}
	t := now.Unix()
	if t < row.Exp {
		return model.SiteLicenseValid
	}
	if t < row.GraceUntil {
		return model.SiteLicenseGrace
	}
	return model.SiteLicenseExpired
}

// Get 读取单插件授权记录（无记录返回 nil）。
func Get(pluginID string) *model.SiteLicense {
	var row model.SiteLicense
	if err := model.DB.Where("plugin_id = ?", pluginID).First(&row).Error; err != nil {
		return nil
	}
	return &row
}

// List 全部授权记录（管理端展示用；不含明文与 token）。
func List() []model.SiteLicense {
	var rows []model.SiteLicense
	model.DB.Order("plugin_id ASC").Find(&rows)
	return rows
}

// PluginLicenseOK 门禁判定：该插件当前是否处于有效授权（valid/grace）。
func PluginLicenseOK(pluginID string) bool {
	row := Get(pluginID)
	if row == nil {
		return false
	}
	st := EffectiveStatus(*row, time.Now())
	return st == model.SiteLicenseValid || st == model.SiteLicenseGrace
}

// Deactivate 删除本地授权记录（重新激活前需先清除；不影响服务端授权码状态）。
func Deactivate(pluginID string) error {
	return model.DB.Where("plugin_id = ?", pluginID).Delete(&model.SiteLicense{}).Error
}

// ---------- 静默续验 ----------

// StartReverifyLoop 启动后台续验：启动 30 秒后跑一轮，之后每 24 小时一轮。
// 续验用于检测授权码被吊销/到期并刷新到期时间；离线失败不降级本地状态，
// 只有超过宽限期（token exp+graceSec）才转为 expired 并由门禁禁用插件。
func (s *Service) StartReverifyLoop() {
	go func() {
		time.Sleep(30 * time.Second)
		s.reverifyAll()
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for range t.C {
			s.reverifyAll()
		}
	}()
}

func (s *Service) reverifyAll() {
	var rows []model.SiteLicense
	if model.DB.Where("token <> ''").Find(&rows).Error != nil {
		return
	}
	now := time.Now()
	for _, row := range rows {
		st := EffectiveStatus(row, now)
		if st == model.SiteLicenseExpired || st == model.SiteLicenseInvalid || st == model.SiteLicenseUnlicensed {
			continue
		}
		code := s.unseal(row.CodeEnc)
		if code == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, err := s.Activate(ctx, row.PluginID, code, row.Domain, row.IP)
		cancel()
		if err != nil {
			msg := err.Error()
			// 服务端明确拒绝（吊销/不匹配）→ 本地立即置为 invalid；网络错误保持原状态。
			if strings.Contains(msg, "已吊销") || strings.Contains(msg, "不存在") || strings.Contains(msg, "不一致") || strings.Contains(msg, "不匹配") {
				model.DB.Model(&row).Updates(map[string]any{"status": model.SiteLicenseInvalid, "last_error": msg, "updated_at": time.Now()})
				log.Printf("[sitelicense] 插件 %s 授权被拒绝：%s", row.PluginID, msg)
			} else {
				model.DB.Model(&row).Update("last_error", msg)
			}
			continue
		}
		log.Printf("[sitelicense] 插件 %s 授权续验成功", row.PluginID)
	}
}

// ---------- 公网出口 IP 探测（激活时 IP 绑定用） ----------

var publicIPServices = []string{"https://api.ipify.org", "https://ifconfig.me/ip"}

// DetectPublicIP 探测本机公网出口 IP（带 6 小时缓存；全部失败返回空串，
// 此时若授权码绑定了 IP，服务端会明确报错提示）。
func (s *Service) DetectPublicIP(ctx context.Context) string {
	if v, ok := s.ipCache.Load("ip"); ok {
		if e, ok := v.(struct {
			ip string
			at time.Time
		}); ok && time.Since(e.at) < 6*time.Hour {
			return e.ip
		}
	}
	client := &http.Client{Timeout: 6 * time.Second}
	for _, u := range publicIPServices {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
		resp.Body.Close()
		ip := strings.TrimSpace(string(raw))
		if resp.StatusCode == http.StatusOK && net.ParseIP(ip) != nil {
			s.ipCache.Store("ip", struct {
				ip string
				at time.Time
			}{ip, time.Now()})
			return ip
		}
	}
	return ""
}
