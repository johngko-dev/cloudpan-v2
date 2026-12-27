package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

const (
	emailCodePurposeRegister = "register"
	emailCodePurposeBind     = "bind_email"
	emailCodePurposeLogin2FA = "login_2fa"

	emailCodeTTL         = 10 * time.Minute
	emailCodeCooldown    = 60 * time.Second
	emailCodeMaxAttempts = 5
	emailCodeHourlyIPMax = 12
)

var (
	emailRegexp        = regexp.MustCompile(`^[a-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	emailSendLimiter   = middleware.NewIPRateLimiter(10, 3)
	emailActionLimiter = middleware.NewIPRateLimiter(20, 5)
	// sendMailFunc 允许测试替换成捕获桩；生产始终指向 sendMail。
	sendMailFunc = sendMail
)

func normalizeEmail(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 254 || !emailRegexp.MatchString(s) {
		return "", false
	}
	if _, err := mail.ParseAddress(s); err != nil {
		return "", false
	}
	return s, true
}

func validEmailAddress(raw string) bool {
	_, ok := normalizeEmail(raw)
	return ok
}

func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	local, domain := email[:at], email[at+1:]
	if len(local) <= 1 {
		return local + "***@" + domain
	}
	return local[:1] + "***" + local[len(local)-1:] + "@" + domain
}

func generateEmailCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func hashEmailCode(code string) (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	salt := hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(salt + ":" + strings.TrimSpace(code)))
	return salt + "$" + hex.EncodeToString(sum[:]), nil
}

func checkEmailCodeHash(code, stored string) bool {
	parts := strings.SplitN(stored, "$", 2)
	if len(parts) != 2 {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + ":" + strings.TrimSpace(code)))
	want, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(sum[:], want) == 1
}

// emailCodeCooldownRemaining 只对「仍有效未使用」的验证码计算重发冷却：
// 验证码已成功使用（如刚完成登录）后再次触发登录，应立即发新码，不能把已消费的码当作冷却依据。
func emailCodeCooldownRemaining(email, purpose string, now time.Time) int {
	var latest model.EmailCode
	if err := model.DB.Where("email = ? AND purpose = ? AND used_at IS NULL", email, purpose).Order("id DESC").First(&latest).Error; err != nil {
		return 0
	}
	if elapsed := now.Sub(latest.CreatedAt); elapsed < emailCodeCooldown {
		sec := int((emailCodeCooldown - elapsed + time.Second - 1) / time.Second)
		if sec < 1 {
			sec = 1
		}
		return sec
	}
	return 0
}

func emailIPHourlyCount(ip, purpose string) int64 {
	var n int64
	model.DB.Model(&model.EmailCode{}).
		Where("ip = ? AND purpose = ? AND created_at > ?", ip, purpose, time.Now().Add(-time.Hour)).
		Count(&n)
	return n
}

// createEmailCode 生成并落库验证码（只存哈希）；同邮箱同用途只保留最新一枚有效码。
func createEmailCode(userID *uint, username, email, purpose, ip string) (string, error) {
	code, err := generateEmailCode()
	if err != nil {
		return "", err
	}
	h, err := hashEmailCode(code)
	if err != nil {
		return "", err
	}
	now := time.Now()
	// 清理一天前的旧记录，避免表无限增长；新码创建前把同邮箱同用途未用码标记作废。
	model.DB.Where("expires_at < ? OR created_at < ?", now.Add(-24*time.Hour), now.Add(-7*24*time.Hour)).Delete(&model.EmailCode{})
	model.DB.Model(&model.EmailCode{}).
		Where("email = ? AND purpose = ? AND used_at IS NULL", email, purpose).
		UpdateColumn("used_at", now)
	if err := model.DB.Create(&model.EmailCode{
		UserID: userID, Username: username, Email: email, Purpose: purpose,
		CodeHash: h, ExpiresAt: now.Add(emailCodeTTL), IP: ip,
	}).Error; err != nil {
		return "", err
	}
	return code, nil
}

func verifyEmailCode(userID *uint, username, email, purpose, code string) (bool, string) {
	code = strings.TrimSpace(code)
	if code == "" {
		return false, "请输入邮箱验证码"
	}
	q := model.DB.Where("email = ? AND purpose = ? AND used_at IS NULL", email, purpose)
	if userID != nil {
		q = q.Where("user_id = ?", *userID)
	}
	if username != "" {
		q = q.Where("username = ?", username)
	}
	var row model.EmailCode
	if err := q.Order("id DESC").First(&row).Error; err != nil {
		return false, "验证码不存在或已失效，请重新获取"
	}
	now := time.Now()
	if now.After(row.ExpiresAt) {
		model.DB.Model(&model.EmailCode{}).Where("id = ? AND used_at IS NULL", row.ID).UpdateColumn("used_at", now)
		return false, "验证码已过期，请重新获取"
	}
	if row.Attempts >= emailCodeMaxAttempts {
		model.DB.Model(&model.EmailCode{}).Where("id = ? AND used_at IS NULL", row.ID).UpdateColumn("used_at", now)
		return false, "验证码错误次数过多，请重新获取"
	}
	if !checkEmailCodeHash(code, row.CodeHash) {
		next := row.Attempts + 1
		updates := map[string]any{"attempts": next}
		if next >= emailCodeMaxAttempts {
			updates["used_at"] = now
		}
		model.DB.Model(&model.EmailCode{}).Where("id = ?", row.ID).Updates(updates)
		if next >= emailCodeMaxAttempts {
			return false, "验证码错误次数过多，请重新获取"
		}
		return false, "验证码错误"
	}
	res := model.DB.Model(&model.EmailCode{}).Where("id = ? AND used_at IS NULL", row.ID).UpdateColumn("used_at", now)
	if res.Error != nil || res.RowsAffected == 0 {
		return false, "验证码已失效，请重新获取"
	}
	return true, ""
}

func sendEmailCodeMail(ss map[string]string, to, purpose, code, username string) error {
	siteName := strings.TrimSpace(ss["site_name"])
	if siteName == "" {
		siteName = "CloudPan"
	}
	var subj, action string
	switch purpose {
	case emailCodePurposeRegister:
		subj, action = "注册邮箱验证码", "注册账号"
	case emailCodePurposeBind:
		subj, action = "绑定邮箱验证码", "绑定邮箱"
	case emailCodePurposeLogin2FA:
		subj, action = "登录二次验证验证码", "登录"
	default:
		return fmt.Errorf("未知验证码用途")
	}
	body := fmt.Sprintf("您正在%s进行%s操作，邮箱验证码为：%s\n\n验证码 10 分钟内有效，仅可使用一次。\n如果这不是您本人的操作，请忽略本邮件并检查账号安全。\n\n%s", siteName, action, code, siteName)
	if strings.TrimSpace(username) != "" {
		body += "\n账号：" + username
	}
	return sendMailFunc(ss, []string{to}, fmt.Sprintf("[%s] %s", siteName, subj), body)
}

// issueEmailCode 创建验证码并发送；发送失败时作废刚创建的记录，允许用户稍后重试。
func issueEmailCode(ss map[string]string, userID *uint, username, email, purpose, ip string) (retryAfter int, err error) {
	now := time.Now()
	if rem := emailCodeCooldownRemaining(email, purpose, now); rem > 0 {
		return rem, nil
	}
	if emailIPHourlyCount(ip, purpose) >= emailCodeHourlyIPMax {
		return 0, errEmailSendRateLimited
	}
	code, err := createEmailCode(userID, username, email, purpose, ip)
	if err != nil {
		return 0, err
	}
	if err := sendEmailCodeMail(ss, email, purpose, code, username); err != nil {
		model.DB.Model(&model.EmailCode{}).Where("email = ? AND purpose = ? AND used_at IS NULL", email, purpose).UpdateColumn("used_at", time.Now())
		log.Printf("[email] 发送验证码失败 purpose=%s to=%s: %s", purpose, maskEmail(email), smtpStageMessage(err))
		return 0, err
	}
	return int(emailCodeCooldown / time.Second), nil
}

var errEmailSendRateLimited = fmt.Errorf("邮箱验证码发送过于频繁，请稍后再试")

// ---- 公开注册邮箱激活 ----

// RegisterSendCode POST /api/auth/register/send-code
func (h *AuthHandler) RegisterSendCode(c *gin.Context) {
	var in struct {
		Username   string `json:"username"`
		Email      string `json:"email"`
		InviteCode string `json:"inviteCode"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	ss := GetSiteSettings()
	if ss["register_open"] != "true" {
		dto.Fail(c, 4003, "本站未开放注册")
		return
	}
	if ss["register_email_verify"] != "true" {
		dto.Fail(c, 4008, "本站未开启邮箱验证码注册")
		return
	}
	if !smtpConfigured(ss) {
		dto.Fail(c, 503, "邮件服务尚未配置，请联系管理员")
		return
	}
	if msg := validNewUsername(in.Username); msg != "" {
		dto.Fail(c, 400, msg)
		return
	}
	if code := ss["register_invite_code"]; code != "" && code != in.InviteCode {
		dto.Fail(c, 4004, "邀请码错误")
		return
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		dto.Fail(c, 400, "邮箱格式不正确")
		return
	}
	var n int64
	model.DB.Model(&model.User{}).Where("username = ?", in.Username).Count(&n)
	if n > 0 {
		dto.Fail(c, 4005, "用户名已存在")
		return
	}
	model.DB.Model(&model.User{}).Where("email = ?", email).Count(&n)
	if n > 0 {
		dto.Fail(c, 4009, "该邮箱已被注册")
		return
	}
	if !emailSendLimiter.Allow(c.ClientIP()) {
		dto.Fail(c, 429, "发送过于频繁，请稍后再试")
		return
	}
	retry, err := issueEmailCode(ss, nil, in.Username, email, emailCodePurposeRegister, c.ClientIP())
	if err == errEmailSendRateLimited {
		dto.Fail(c, 429, err.Error())
		return
	}
	if err != nil {
		dto.Fail(c, 502, "验证码邮件发送失败，请稍后重试")
		return
	}
	dto.OK(c, gin.H{"sent": true, "retryAfter": retry, "expiresIn": int(emailCodeTTL / time.Second)})
}

// ---- 登录后邮箱绑定 / 邮箱二次认证 ----

func (h *AuthHandler) EmailStatus(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	ss := GetSiteSettings()
	email := ""
	if u.Email != nil {
		email = *u.Email
	}
	allowed := !model.IsGuestUser(u) && ss["email_2fa_enabled"] == "true" && smtpConfigured(ss)
	dto.OK(c, gin.H{
		"email": email, "verified": u.EmailVerified, "enabled": u.Email2FAEnabled,
		"totpEnabled": u.TOTPEnabled, "siteAllows2FA": allowed, "smtpReady": smtpConfigured(ss),
	})
}

func (h *AuthHandler) EmailSendBindCode(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	if model.IsGuestUser(u) {
		dto.Fail(c, 403, "游客不能绑定邮箱")
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	ss := GetSiteSettings()
	if !smtpConfigured(ss) {
		dto.Fail(c, 503, "邮件服务尚未配置，请联系管理员")
		return
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		dto.Fail(c, 400, "邮箱格式不正确")
		return
	}
	if u.Email != nil && strings.EqualFold(*u.Email, email) && u.EmailVerified {
		dto.Fail(c, 400, "该邮箱已验证绑定")
		return
	}
	var n int64
	model.DB.Model(&model.User{}).Where("email = ? AND id <> ?", email, u.ID).Count(&n)
	if n > 0 {
		dto.Fail(c, 4009, "该邮箱已被其他账号使用")
		return
	}
	if !emailSendLimiter.Allow(c.ClientIP()) {
		dto.Fail(c, 429, "发送过于频繁，请稍后再试")
		return
	}
	retry, err := issueEmailCode(ss, &u.ID, u.Username, email, emailCodePurposeBind, c.ClientIP())
	if err == errEmailSendRateLimited {
		dto.Fail(c, 429, err.Error())
		return
	}
	if err != nil {
		dto.Fail(c, 502, "验证码邮件发送失败，请稍后重试")
		return
	}
	dto.OK(c, gin.H{"sent": true, "retryAfter": retry, "expiresIn": int(emailCodeTTL / time.Second)})
}

func (h *AuthHandler) EmailVerifyBind(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	if model.IsGuestUser(u) {
		dto.Fail(c, 403, "游客不能绑定邮箱")
		return
	}
	var in struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		dto.Fail(c, 400, "邮箱格式不正确")
		return
	}
	var n int64
	model.DB.Model(&model.User{}).Where("email = ? AND id <> ?", email, u.ID).Count(&n)
	if n > 0 {
		dto.Fail(c, 4009, "该邮箱已被其他账号使用")
		return
	}
	okCode, msg := verifyEmailCode(&u.ID, u.Username, email, emailCodePurposeBind, in.Code)
	if !okCode {
		dto.Fail(c, 400, msg)
		return
	}
	if err := model.DB.Model(&model.User{}).Where("id = ?", u.ID).Updates(map[string]any{
		"email": email, "email_verified": true, "email_2fa_enabled": false,
	}).Error; err != nil {
		dto.Fail(c, 500, "保存邮箱失败")
		return
	}
	model.DB.Create(&model.AuditLog{UserID: u.ID, Username: u.Username, Category: "auth", Action: "email_bind", Detail: "验证并绑定邮箱 " + maskEmail(email), IP: c.ClientIP()})
	dto.OK(c, gin.H{"email": email, "verified": true, "enabled": false, "totpEnabled": u.TOTPEnabled})
}

func (h *AuthHandler) Email2FAEnable(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	if model.IsGuestUser(u) {
		dto.Fail(c, 403, "游客不能开启邮箱二次认证")
		return
	}
	ss := GetSiteSettings()
	if ss["email_2fa_enabled"] != "true" || !smtpConfigured(ss) {
		dto.Fail(c, 403, "管理员尚未开启邮箱验证码二次认证或邮件服务未配置")
		return
	}
	if u.Email == nil || !u.EmailVerified || !validEmailAddress(*u.Email) {
		dto.Fail(c, 400, "请先绑定并验证邮箱")
		return
	}
	if u.TOTPEnabled {
		dto.Fail(c, 400, "已开启 TOTP 两步验证，请先关闭后再启用邮箱二次认证")
		return
	}
	if u.Email2FAEnabled {
		dto.OK(c, gin.H{"enabled": true})
		return
	}
	// 与 TOTP 开启一致：安全状态变更时 TokenVer 自增踢掉旧会话，并回传当前会话的新令牌。
	model.DB.Model(&model.User{}).Where("id = ?", u.ID).Updates(map[string]any{
		"email_2fa_enabled": true, "token_ver": u.TokenVer + 1,
	})
	u.TokenVer++
	u.Email2FAEnabled = true
	token, rt, err := h.issueTokens(u)
	if err != nil {
		dto.Fail(c, 500, "签发令牌失败")
		return
	}
	model.DB.Create(&model.AuditLog{UserID: u.ID, Username: u.Username, Category: "auth", Action: "email_2fa_enable", Detail: "开启邮箱验证码二次认证", IP: c.ClientIP()})
	dto.OK(c, gin.H{"enabled": true, "token": token, "refreshToken": rt})
}

func (h *AuthHandler) Email2FADisable(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	var in struct {
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "请输入当前登录密码")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
		dto.Fail(c, 4006, "密码错误")
		return
	}
	if !u.Email2FAEnabled {
		dto.OK(c, gin.H{"enabled": false})
		return
	}
	model.DB.Model(&model.User{}).Where("id = ?", u.ID).UpdateColumn("email_2fa_enabled", false)
	model.DB.Create(&model.AuditLog{UserID: u.ID, Username: u.Username, Category: "auth", Action: "email_2fa_disable", Detail: "关闭邮箱验证码二次认证", IP: c.ClientIP()})
	dto.OK(c, gin.H{"enabled": false})
}
