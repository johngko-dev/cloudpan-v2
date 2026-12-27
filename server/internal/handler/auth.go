package handler

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"cloudpan/internal/authz"
	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"cloudpan/internal/oplog"
)

type AuthHandler struct{ Secret []byte }

// issueTokens 签发「访问令牌 + 刷新令牌」对：
// 访问 7 天（游客 24h），刷新 30 天（游客 7 天）。二者共用同一 Claims 结构
// 与 TokenVer 版本化——改密后旧刷新令牌同样失效，无额外安全面。
// 刷新令牌附带单次使用轮换台账：随机 jti（存 RegisteredClaims.ID）落
// refresh_tokens 表，供 Refresh 做消费标记与重用检测；访问令牌无状态不落库。
func (h *AuthHandler) issueTokens(u *model.User) (string, string, error) {
	ttl, refresh := 7*24*time.Hour, 30*24*time.Hour
	if model.IsGuestUser(u) {
		ttl, refresh = 24*time.Hour, 7*24*time.Hour
	}
	token, err := middleware.MakeToken(u.ID, u.Role, middleware.TokenKindAccess, u.TokenVer, "", h.Secret, ttl)
	if err != nil {
		return "", "", err
	}
	jti, err := newJTI()
	if err != nil {
		return "", "", err
	}
	rt, err := middleware.MakeToken(u.ID, u.Role, middleware.TokenKindRefresh, u.TokenVer, jti, h.Secret, refresh)
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	// 顺带清理全局过期行；单用户未用行封顶 20（多设备多标签够用，超出删最旧）——
	// 游客是全体访客共用的共享账号、登录高频，不封顶台账会无限膨胀
	model.DB.Where("expires_at < ?", now).Delete(&model.RefreshToken{})
	// 封顶实现不用 OFFSET：MySQL 不支持裸 OFFSET（无 LIMIT 的 `OFFSET ?` 报 1064），
	// 而 GORM 对 Limit(-1) 在 MySQL 方言下同样不生成 LIMIT（实测仍 1064）。
	// 等价改法：取最近 20 条未用行的最小 id 作 cutoff，删 id < cutoff 的未用行——
	// 两库语法均合法，且仅在超封顶时才发 DELETE。
	var recent []uint
	if err := model.DB.Model(&model.RefreshToken{}).Where("user_id = ? AND used_at IS NULL", u.ID).
		Order("id DESC").Limit(20).Pluck("id", &recent).Error; err != nil {
		log.Printf("refresh_tokens 封顶清理查询失败: %v", err)
	}
	if len(recent) == 20 {
		cutoff := recent[len(recent)-1] // ORDER BY id DESC：末元素即保留集的最小 id
		if err := model.DB.Where("user_id = ? AND used_at IS NULL AND id < ?", u.ID, cutoff).
			Delete(&model.RefreshToken{}).Error; err != nil {
			log.Printf("refresh_tokens 封顶清理失败: %v", err)
		}
	}
	if err := model.DB.Create(&model.RefreshToken{UserID: u.ID, JTI: jti, ExpiresAt: now.Add(refresh)}).Error; err != nil {
		return "", "", err
	}
	return token, rt, nil
}

// newJTI 生成刷新令牌轮换标识（16 字节随机数的 hex，32 字符）
func newJTI() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// 登录防爆破：同 IP+用户名 15 分钟内失败 5 次即锁定
var loginFails sync.Map // key -> *failInfo

type failInfo struct {
	count int
	until time.Time
}

// dummyPasswordHash 用于抹平"用户不存在/账号禁用"与"密码错误"两条返回路径的
// bcrypt 耗时差（前者若直接返回会比后者快 ~50ms，可被按响应时长枚举用户名）。
// 进程启动时生成一次；比较结果恒被丢弃。
var dummyPasswordHash = func() string {
	b, _ := bcrypt.GenerateFromPassword([]byte("cloudpan-timing-equalizer"), bcrypt.DefaultCost)
	return string(b)
}()

// dummyCompare 在"用户不存在/禁用"路径上执行一次等价耗时的 bcrypt 比较，抹平时序侧信道
func dummyCompare(pwd string) {
	_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(pwd))
}

func loginLocked(key string) bool {
	if v, ok := loginFails.Load(key); ok {
		f := v.(*failInfo)
		if time.Now().Before(f.until) {
			return true
		}
		if !f.until.IsZero() {
			loginFails.Delete(key) // 仅清除已过期的锁，保留计数中的条目
		}
	}
	return false
}

func loginFail(key string) {
	var f *failInfo
	if v, ok := loginFails.Load(key); ok {
		f = v.(*failInfo)
	} else {
		f = &failInfo{}
		loginFails.Store(key, f)
	}
	f.count++
	if f.count >= 5 {
		f.until = time.Now().Add(15 * time.Minute)
		f.count = 0
	}
}

func (h *AuthHandler) Login(c *gin.Context) {
	var in struct {
		Username  string `json:"username" binding:"required"`
		Password  string `json:"password" binding:"required"`
		Totp      string `json:"totp"`
		EmailCode string `json:"emailCode"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	// 锁定键规范化：用户名大小写不敏感（MySQL utf8mb4_unicode_ci 下 admin/Admin 命中同一账号），
	// 若直接用原始输入，轮换大小写变体即可为每个变体建独立计数桶、绕过 5 次锁定。
	// 先查库、命中后用规范用户名；未命中时用 lowercase(trim) 兜底。
	preKey := c.ClientIP() + "|" + strings.ToLower(strings.TrimSpace(in.Username))
	if loginLocked(preKey) {
		dto.Fail(c, 4291, "失败次数过多，账号已临时锁定，请 15 分钟后再试")
		return
	}
	var u model.User
	if err := model.DB.Where("username = ?", in.Username).First(&u).Error; err != nil {
		dummyCompare(in.Password) // 抹平与密码错误路径的耗时差，防时序枚举
		loginFail(preKey)
		dto.Fail(c, 4001, "用户名或密码错误")
		return
	}
	lockKey := c.ClientIP() + "|" + strings.ToLower(u.Username)
	if loginLocked(lockKey) {
		dto.Fail(c, 4291, "失败次数过多，账号已临时锁定，请 15 分钟后再试")
		return
	}
	// 枚举防护：账号禁用与密码错误返回完全一致的提示，避免借响应差异枚举有效用户名
	if u.Disabled {
		dummyCompare(in.Password)
		dto.Fail(c, 4001, "用户名或密码错误")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
		loginFail(lockKey)
		dto.Fail(c, 4001, "用户名或密码错误")
		return
	}
	// A3 两步验证：口令通过后若已绑定 TOTP，要求验证码/恢复码。
	// 无码 → needTotp（前端弹码输入）；码错 → 与口令错误完全同形响应（防区分枚举）+计入锁定桶。
	if u.TOTPEnabled {
		if strings.TrimSpace(in.Totp) == "" {
			dto.OK(c, gin.H{"needTotp": true})
			return
		}
		if !totpVerify(&u, in.Totp) {
			loginFail(lockKey)
			dto.Fail(c, 4001, "用户名或密码错误")
			return
		}
	}
	// 邮箱验证码二次认证：口令通过后向已验证邮箱发送 6 位码；无 token 返回 needEmailCode。
	// 与 TOTP 互斥（开启时已限制），TOTP 判定在前以兼容存量账号。
	if !u.TOTPEnabled && u.Email2FAEnabled && u.EmailVerified && u.Email != nil {
		email := *u.Email
		if strings.TrimSpace(in.EmailCode) == "" {
			ss := GetSiteSettings()
			if !smtpConfigured(ss) {
				dto.Fail(c, 503, "邮箱二次验证的邮件服务未配置，请联系管理员")
				return
			}
			retry, err := issueEmailCode(ss, &u.ID, u.Username, email, emailCodePurposeLogin2FA, c.ClientIP())
			if err == errEmailSendRateLimited {
				dto.Fail(c, 429, err.Error())
				return
			}
			if err != nil {
				dto.Fail(c, 502, "验证码邮件发送失败，请稍后重试")
				return
			}
			dto.OK(c, gin.H{"needEmailCode": true, "maskedEmail": maskEmail(email), "retryAfter": retry})
			return
		}
		if ok, msg := verifyEmailCode(&u.ID, u.Username, email, emailCodePurposeLogin2FA, in.EmailCode); !ok {
			loginFail(lockKey)
			dto.Fail(c, 4007, msg)
			return
		}
	}
	loginFails.Delete(lockKey)
	loginFails.Delete(preKey)
	now := time.Now()
	model.DB.Model(&u).UpdateColumn("last_login_at", &now)
	token, rt, err := h.issueTokens(&u)
	if err != nil {
		dto.Fail(c, 500, "签发令牌失败")
		return
	}
	oplog.Record(model.AuditLog{UserID: u.ID, Username: u.Username, Category: "auth", Action: "auth.login", TargetType: "user", Detail: "用户登录", Status: "success", Source: "web", IP: c.ClientIP()})
	dto.OK(c, gin.H{"token": token, "refreshToken": rt, "user": u, "isGuest": model.IsGuestUser(&u)})
}

// Refresh 刷新令牌静默续期（TabOS /auth/refresh 同款模式）：
// 前端收到 401 时用刷新令牌换新令牌对并重试原请求，用户无感知。
// 刷新令牌 = 更长有效期的同构 JWT（TokenVer 版本化，改密即失效），IP 限流防刷。
func (h *AuthHandler) Refresh(c *gin.Context) {
	var in struct {
		RefreshToken string `json:"refreshToken" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	claims, err := middleware.ParseToken(in.RefreshToken, h.Secret)
	if err != nil {
		dto.Fail(c, 401, "刷新令牌无效或已过期，请重新登录")
		return
	}
	// 只接受刷新令牌：访问令牌不得续期成新的长期刷新令牌（泄露的访问令牌不能无限延长会话）
	if claims.Kind != middleware.TokenKindRefresh {
		dto.Fail(c, 401, "刷新令牌无效或已过期，请重新登录")
		return
	}
	var u model.User
	if err := model.DB.First(&u, claims.UID).Error; err != nil || u.Disabled || u.TokenVer != claims.Ver {
		dto.Fail(c, 401, "登录状态已失效，请重新登录")
		return
	}
	// 轮换台账校验：新令牌带 jti（RegisteredClaims.ID）；升级前签发的旧令牌无 jti，
	// 兼容放行并借本次刷新升级为新制（存量会话平滑过渡，不硬断）
	markedID := uint(0)
	if claims.ID != "" {
		var row model.RefreshToken
		if err := model.DB.Where("jti = ?", claims.ID).First(&row).Error; err != nil || row.UserID != u.ID {
			dto.Fail(c, 401, "刷新令牌无效或已过期，请重新登录")
			return
		}
		if row.UsedAt != nil {
			// 重用检测：已消费的 jti 再次出现 = 刷新令牌泄露（持有者回放，无论是攻击者
			// 还是受害者客户端重放）。按被盗处置：TokenVer+1 令全部访问令牌作废 +
			// 清该用户全部刷新行 + 审计留痕
			model.DB.Model(&u).UpdateColumn("token_ver", u.TokenVer+1)
			model.DB.Where("user_id = ?", u.ID).Delete(&model.RefreshToken{})
			model.DB.Create(&model.AuditLog{UserID: u.ID, Username: u.Username, Action: "refresh-reuse",
				Detail: "检测到刷新令牌重用，已注销全部会话", IP: c.ClientIP()})
			dto.Fail(c, 401, "登录状态已失效，请重新登录")
			return
		}
		if time.Now().After(row.ExpiresAt) {
			dto.Fail(c, 401, "刷新令牌无效或已过期，请重新登录")
			return
		}
		// 单次使用：条件更新标记已消费。RowsAffected=0 = 并发刷新已先轮换
		// （同一令牌双发竞态），只要求重登，不升级为被盗处置（非攻击特征）
		res := model.DB.Model(&model.RefreshToken{}).Where("id = ? AND used_at IS NULL", row.ID).Update("used_at", time.Now())
		if res.Error != nil || res.RowsAffected == 0 {
			dto.Fail(c, 401, "刷新令牌已被使用，请重新登录")
			return
		}
		markedID = row.ID
	}
	token, rt, err := h.issueTokens(&u)
	if err != nil {
		// 回滚消费标记：签发暂时失败不能让重试被误判为「重用」而全端注销
		if markedID > 0 {
			model.DB.Model(&model.RefreshToken{}).Where("id = ?", markedID).Update("used_at", nil)
		}
		dto.Fail(c, 500, "签发令牌失败")
		return
	}
	dto.OK(c, gin.H{"token": token, "refreshToken": rt, "user": u, "isGuest": model.IsGuestUser(&u)})
}

// Logout 服务端登出：吊销本设备携带的刷新令牌。
// 语义边界：访问令牌是无状态 JWT，到期（7 天/游客 24h）前服务端不吊销单枚
// 访问令牌（与主流无状态 JWT 系统一致）；需要全量失效（含所有访问令牌）时
// 走改密或管理员操作的 TokenVer+1。body 不带 refreshToken 时注销当前用户的
// 全部刷新令牌（全端登出）。
func (h *AuthHandler) Logout(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	var in struct {
		RefreshToken string `json:"refreshToken"`
	}
	_ = c.ShouldBindJSON(&in)
	if rt := strings.TrimSpace(in.RefreshToken); rt != "" {
		// 按 jti 精确吊销本设备这一枚（解析失败/非刷新令牌/无 jti 时忽略，
		// 不影响登出流程本身——前端总会清本地状态）
		if claims, err := middleware.ParseToken(rt, h.Secret); err == nil &&
			claims.Kind == middleware.TokenKindRefresh && claims.ID != "" {
			model.DB.Where("jti = ? AND user_id = ?", claims.ID, u.ID).Delete(&model.RefreshToken{})
		}
	} else {
		model.DB.Where("user_id = ?", u.ID).Delete(&model.RefreshToken{})
	}
	middleware.Audit(c, "logout", "用户登出")
	dto.OK(c, nil)
}

// GuestLogin 游客登录：登录页「游客登录」入口。
// 无需凭据，直接为共享游客账号（guest，访客组）签发短时效令牌（24h）。
// 前置：站点开关 guest_login 非 "false"（默认开）且游客账号存在且未被禁用。
func (h *AuthHandler) GuestLogin(c *gin.Context) {
	s := GetSiteSettings()
	if s["guest_login"] == "false" {
		dto.Fail(c, 403, "游客登录未开启")
		return
	}
	var u model.User
	if err := model.DB.Where("username = ?", model.GuestUsername).First(&u).Error; err != nil || u.Disabled {
		dto.Fail(c, 403, "游客登录未开启")
		return
	}
	now := time.Now()
	model.DB.Model(&u).UpdateColumn("last_login_at", &now)
	token, rt, err := h.issueTokens(&u)
	if err != nil {
		dto.Fail(c, 500, "签发令牌失败")
		return
	}
	oplog.Record(model.AuditLog{UserID: u.ID, Username: u.Username, Category: "auth", Action: "auth.login", TargetType: "user", Detail: "游客登录", Status: "success", Source: "web", IP: c.ClientIP()})
	dto.OK(c, gin.H{"token": token, "refreshToken": rt, "user": u, "isGuest": true})
}

func (h *AuthHandler) Register(c *gin.Context) {
	var in struct {
		Username   string `json:"username" binding:"required,min=2,max=32"`
		Password   string `json:"password" binding:"required,min=6,max=64"`
		Nickname   string `json:"nickname"`
		InviteCode string `json:"inviteCode"`
		Email      string `json:"email"`
		EmailCode  string `json:"emailCode"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误：用户名 2-32 位，密码至少 6 位")
		return
	}
	if msg := validNewUsername(in.Username); msg != "" {
		dto.Fail(c, 400, msg)
		return
	}
	settings := GetSiteSettings()
	if settings["register_open"] != "true" {
		dto.Fail(c, 4003, "本站未开放注册")
		return
	}
	if code := settings["register_invite_code"]; code != "" && code != in.InviteCode {
		dto.Fail(c, 4004, "邀请码错误")
		return
	}
	var n int64
	model.DB.Model(&model.User{}).Where("username = ?", in.Username).Count(&n)
	if n > 0 {
		dto.Fail(c, 4005, "用户名已存在")
		return
	}
	var verifiedEmail string
	if settings["register_email_verify"] == "true" {
		if !smtpConfigured(settings) {
			dto.Fail(c, 503, "邮件服务尚未配置，请联系管理员")
			return
		}
		email, ok := normalizeEmail(in.Email)
		if !ok {
			dto.Fail(c, 400, "邮箱格式不正确")
			return
		}
		model.DB.Model(&model.User{}).Where("email = ?", email).Count(&n)
		if n > 0 {
			dto.Fail(c, 4009, "该邮箱已被注册")
			return
		}
		if okCode, msg := verifyEmailCode(nil, in.Username, email, emailCodePurposeRegister, in.EmailCode); !okCode {
			dto.Fail(c, 400, msg)
			return
		}
		verifiedEmail = email
	}
	var g model.UserGroup
	if err := model.DB.Where("is_default = ?", true).First(&g).Error; err != nil {
		dto.Fail(c, 500, "默认用户组缺失")
		return
	}
	nickname := in.Nickname
	if nickname == "" {
		nickname = in.Username
	}
	u := model.User{Username: in.Username, PasswordHash: hashPassword(in.Password), Nickname: nickname, Role: "user", GroupID: g.ID}
	if verifiedEmail != "" {
		u.Email = &verifiedEmail
		u.EmailVerified = true
	}
	if err := model.DB.Create(&u).Error; err != nil {
		dto.Fail(c, 500, "注册失败")
		return
	}
	token, rt, err := h.issueTokens(&u)
	if err != nil {
		// 签发失败：回滚已建用户行，避免留下"注册了却无法登录"的僵尸账号
		model.DB.Delete(&model.User{}, u.ID)
		dto.Fail(c, 500, "注册失败")
		return
	}
	// 新用户注册属于管理员专属事件：只写入各有效管理员的 admin 受众站内通知，普通用户永不可见。
	NotifyAdmins("system", "新用户注册", "新用户 "+u.Username+" 已注册，请前往管理台查看。", u.ID)
	dto.OK(c, gin.H{"token": token, "refreshToken": rt, "user": u, "isGuest": false})
}

func (h *AuthHandler) Me(c *gin.Context) {
	u := middleware.CurrentUser(c)
	var g model.UserGroup
	model.DB.First(&g, u.GroupID)
	// 账号页/桌面小组件显示的是「用户个人覆盖 > 用户组配额」后的最终生效配额，
	// 不能把用户组原始配额直接当成用户的配额（管理员个人不限量时尤其明显）。
	quotaBytes, quotaLimited := accountQuotaSummary(u, &g)
	// isGuest：前端据此隐藏账号自管理入口（改密/改昵称/WebDAV 密码等）；
	// 后端兜底拦截见 middleware.GuestReadOnly
	dto.OK(c, gin.H{"user": u, "group": g, "isGuest": model.IsGuestUser(u), "quotaBytes": quotaBytes, "quotaLimited": quotaLimited})
}

func (h *AuthHandler) UpdateMe(c *gin.Context) {
	u := middleware.CurrentUser(c)
	var in struct {
		Nickname *string `json:"nickname"`
		Avatar   *int    `json:"avatar"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	up := map[string]interface{}{}
	if in.Nickname != nil {
		up["nickname"] = strings.TrimSpace(*in.Nickname)
	}
	if in.Avatar != nil {
		up["avatar"] = *in.Avatar
	}
	if len(up) > 0 {
		model.DB.Model(u).Updates(up)
	}
	dto.OK(c, u)
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	u := middleware.CurrentUser(c)
	var in struct {
		Old string `json:"old" binding:"required"`
		New string `json:"new" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误：新密码至少 6 位")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Old)) != nil {
		dto.Fail(c, 4006, "原密码错误")
		return
	}
	// 令牌版本自增：改密后该用户其余会话的旧 JWT 立即失效
	model.DB.Model(u).Updates(map[string]interface{}{
		"password_hash": hashPassword(in.New),
		"token_ver":     u.TokenVer + 1,
	})
	middleware.Audit(c, "password", "修改登录密码")
	dto.OK(c, nil)
}

// SetWebdavPassword 设置/重置 WebDAV 独立密码
func (h *AuthHandler) SetWebdavPassword(c *gin.Context) {
	u := middleware.CurrentUser(c)
	var in struct {
		Password string `json:"password" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误：密码至少 6 位")
		return
	}
	model.DB.Model(u).UpdateColumn("webdav_password_hash", hashPassword(in.Password))
	dto.OK(c, nil)
}

func hashPassword(pwd string) string {
	b, _ := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	return string(b)
}

// validNewUsername 新建账号（注册 / 管理员创建）的用户名约束，返回空串表示合法：
// 禁首尾空白、禁空白与控制字符（防 " admin"、"ad\nmin" 之类仅靠排序规则侥幸区分的名字），
// 禁系统托管账号名 guest（IsGuestUser 按用户名精确匹配，必须杜绝任何同名变体被创建）。
// 允许非 ASCII（如中文用户名），只做安全相关的收紧。
func validNewUsername(name string) string {
	if name == "" {
		return "用户名不能为空"
	}
	if name != strings.TrimSpace(name) {
		return "用户名首尾不能含空白"
	}
	if n := len([]rune(name)); n < 2 || n > 32 {
		return "用户名长度需 2-32 位"
	}
	for _, r := range name {
		if r < 0x21 || r == 0x7f || unicode.IsSpace(r) {
			return "用户名不能包含空白或控制字符"
		}
	}
	if strings.EqualFold(name, model.GuestUsername) {
		return "该用户名为系统保留"
	}
	return ""
}

// MyLogs 当前用户自己的操作记录（只读）。
// 用途：设置页「操作记录」——把审计日志的可见范围开放到本人，
// 严格按 user_id 过滤，任何情况下都不返回他人记录（管理员查全量走 /api/admin/logs）。
func (h *AuthHandler) MyLogs(c *gin.Context) {
	u := middleware.CurrentUser(c)
	if u == nil {
		dto.Fail(c, 401, "未登录")
		return
	}
	// 普通用户的本人操作记录排除 admin 分类：角色变更前遗留或敏感管理操作不回流到个人视图；
	// 管理员查全站仍走 /api/admin/logs（包含全部分类）。
	total, items := queryAuditLogs(c, &u.ID, !authz.IsAdmin(u))
	dto.OK(c, dto.PageOut{Total: total, Items: items})
}
