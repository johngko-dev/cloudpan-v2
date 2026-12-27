package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"cloudpan/internal/config"
	"cloudpan/internal/fscore"
	"cloudpan/internal/model"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type capturedMail struct {
	To      []string
	Subject string
	Body    string
}

// emailTestEnv 起一个完整 HTTP 测试实例，并把外发 SMTP 替换成内存捕获桩。
func emailTestEnv(t *testing.T) (do func(method, path, body, token string) (int, map[string]any), mails *[]capturedMail, adminTok string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	t.Setenv("CP_EDITION", "community")
	t.Setenv("CP_ADMIN_USER", "admin")
	t.Setenv("CP_ADMIN_PASSWORD", "AdminPass12345")
	model.InitDB(dir)
	InvalidateSiteSettings()
	t.Cleanup(InvalidateSiteSettings)
	model.LoadAppCache()
	NewTerminalHandler([]byte("0123456789abcdef0123456789abcdef"))
	cfg := &config.Config{Port: "0", DataDir: dir, Secret: []byte("0123456789abcdef0123456789abcdef")}
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) { return fscore.NewMetaLocalView(p, u) })
	site := &SiteHandler{Fs: fscore.NewService(dir+"/tmp", dir+"/recycle", dir+"/thumbs", dir+"/zip")}
	r := gin.New()
	Setup(r, cfg, site)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	oldSend := sendMailFunc
	var mu sync.Mutex
	list := []capturedMail{}
	sendMailFunc = func(ss map[string]string, tos []string, subject, body string) error {
		mu.Lock()
		defer mu.Unlock()
		list = append(list, capturedMail{To: append([]string(nil), tos...), Subject: subject, Body: body})
		return nil
	}
	t.Cleanup(func() { sendMailFunc = oldSend })

	do = func(method, path, body, token string) (int, map[string]any) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	login := func(username, password string) string {
		_, m := do("POST", "/api/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password), "")
		if codeOf(m) != 0 {
			t.Fatalf("login %s failed: %v", username, m)
		}
		d := dataOf(m)
		tok, _ := d["token"].(string)
		if tok == "" {
			t.Fatalf("login %s returned no token: %v", username, m)
		}
		return tok
	}
	adminTok = login("admin", "AdminPass12345")
	return do, &list, adminTok
}

func codeOf(m map[string]any) int {
	v, _ := m["code"].(float64)
	return int(v)
}

func dataOf(m map[string]any) map[string]any {
	d, _ := m["data"].(map[string]any)
	return d
}

func msgOf(m map[string]any) string {
	s, _ := m["msg"].(string)
	return s
}

func mustOK(t *testing.T, what string, m map[string]any) map[string]any {
	t.Helper()
	if codeOf(m) != 0 {
		t.Fatalf("%s failed: %v", what, m)
	}
	return dataOf(m)
}

func saveSiteSettingsForTest(t *testing.T, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		if err := model.DB.Save(&model.SiteSetting{Key: k, Value: v}).Error; err != nil {
			t.Fatalf("save setting %s: %v", k, err)
		}
	}
	InvalidateSiteSettings()
}

func smtpSettingsForTest() map[string]string {
	return map[string]string{
		"notify_email_host": "smtp.example.com", "notify_email_port": "587",
		"notify_email_user": "noreply@example.com", "notify_email_pass": "smtp-secret-pass",
		"notify_email_from": "noreply@example.com", "notify_email_to": "",
	}
}

func lastCode(t *testing.T, mails []capturedMail) string {
	t.Helper()
	if len(mails) == 0 {
		t.Fatal("没有捕获到验证码邮件")
	}
	body := mails[len(mails)-1].Body
	re := regexp.MustCompile(`\b\d{6}\b`)
	code := re.FindString(body)
	if code == "" {
		t.Fatalf("邮件正文未含 6 位验证码: %s", body)
	}
	return code
}

func TestAdminSMTPConfigValidationAndTestMail(t *testing.T) {
	do, mails, adminTok := emailTestEnv(t)

	// 未配置 SMTP 时不能开启邮箱注册验证/邮箱二次认证
	_, m := do("PUT", "/api/admin/settings", `{"register_email_verify":"true"}`, adminTok)
	if codeOf(m) == 0 || !strings.Contains(msgOf(m), "SMTP") {
		t.Fatalf("未配置 SMTP 不应允许开启注册邮箱验证: %v", m)
	}
	InvalidateSiteSettings()
	if GetSiteSettings()["register_email_verify"] == "true" {
		t.Fatal("校验失败后不应部分写入 register_email_verify")
	}

	// 同一批提交 SMTP 配置 + 两个开关：应通过并加密保存授权码
	body := `{"notify_email_host":"smtp.example.com","notify_email_port":"587","notify_email_user":"noreply@example.com","notify_email_pass":"smtp-secret-pass","notify_email_from":"noreply@example.com","register_email_verify":"true","email_2fa_enabled":"true"}`
	_, m = do("PUT", "/api/admin/settings", body, adminTok)
	mustOK(t, "保存 SMTP 和功能开关", m)
	InvalidateSiteSettings()
	ss := GetSiteSettings()
	if ss["notify_email_pass"] == "smtp-secret-pass" || !strings.HasPrefix(ss["notify_email_pass"], secretEncPrefix) {
		t.Fatal("SMTP 授权码应密封保存")
	}
	if openSecret(ss["notify_email_pass"]) != "smtp-secret-pass" {
		t.Fatal("SMTP 授权码应可解密回原值")
	}
	_, gm := do("GET", "/api/admin/settings", "", adminTok)
	gd := mustOK(t, "读取站点设置", gm)
	values := gd["values"].(map[string]any)
	secrets := gd["secrets"].(map[string]any)
	if _, leaked := values["notify_email_pass"]; leaked {
		t.Fatal("管理端设置响应不应下发 SMTP 授权码")
	}
	if secrets["notify_email_pass"] != true {
		t.Fatalf("secrets.notify_email_pass 应为 true: %v", secrets)
	}

	// 发送测试邮件：成功回执 + 收件人规范化
	_, tm := do("POST", "/api/admin/settings/smtp/test", `{"to":"Admin@Example.com"}`, adminTok)
	td := mustOK(t, "发送测试邮件", tm)
	if td["sent"] != true || len(*mails) != 1 || (*mails)[0].To[0] != "admin@example.com" {
		t.Fatalf("测试邮件发送结果异常: data=%v mails=%+v", td, *mails)
	}
	if !strings.Contains(td["message"].(string), "已发送") {
		t.Fatalf("缺少发送成功提示: %v", td)
	}

	// 认证失败：返回可读阶段错误，且不回显授权码
	oldSend := sendMailFunc
	sendMailFunc = func(map[string]string, []string, string, string) error {
		return smtpErr("auth", errors.New("535 5.7.8 Authentication failed"))
	}
	_, fm := do("POST", "/api/admin/settings/smtp/test", `{"to":"admin@example.com"}`, adminTok)
	sendMailFunc = oldSend
	if codeOf(fm) != 502 || !strings.Contains(msgOf(fm), "登录认证失败") || strings.Contains(msgOf(fm), "smtp-secret-pass") {
		t.Fatalf("认证失败提示异常: %v", fm)
	}

	// 公开站点信息暴露功能开关和 SMTP 就绪状态（不暴露服务器/账号）
	_, pm := do("GET", "/api/site/public", "", "")
	pd := mustOK(t, "读取公开站点信息", pm)
	if pd["registerEmailVerify"] != true || pd["email2faEnabled"] != true || pd["smtpReady"] != true {
		t.Fatalf("公开站点信息字段异常: %v", pd)
	}
	if _, leaked := pd["notify_email_host"]; leaked {
		t.Fatal("公开站点信息不应暴露 SMTP 主机")
	}
}

func TestEmailRegistrationActivationAndLogin2FA(t *testing.T) {
	do, mails, _ := emailTestEnv(t)
	kv := smtpSettingsForTest()
	kv["register_open"] = "true"
	kv["register_email_verify"] = "true"
	kv["email_2fa_enabled"] = "true"
	saveSiteSettingsForTest(t, kv)

	_, m := do("POST", "/api/auth/register/send-code", `{"username":"mailuser","email":"MailUser@Example.com"}`, "")
	mustOK(t, "发送注册验证码", m)
	if len(*mails) != 1 || (*mails)[0].To[0] != "mailuser@example.com" {
		t.Fatalf("注册验证码收件人异常: %+v", *mails)
	}
	code := lastCode(t, *mails)

	// 错误验证码：不能创建用户
	_, wm := do("POST", "/api/auth/register", `{"username":"mailuser","password":"MailUserPass123","email":"mailuser@example.com","emailCode":"000000"}`, "")
	if codeOf(wm) == 0 {
		t.Fatalf("错误验证码不应注册成功: %v", wm)
	}
	var cnt int64
	model.DB.Model(&model.User{}).Where("username = ?", "mailuser").Count(&cnt)
	if cnt != 0 {
		t.Fatal("错误验证码不应留下半成品用户")
	}
	// 正确验证码：注册成功并标记邮箱已验证
	_, rm := do("POST", "/api/auth/register", fmt.Sprintf(`{"username":"mailuser","password":"MailUserPass123","email":"mailuser@example.com","emailCode":%q}`, code), "")
	rd := mustOK(t, "正确验证码注册", rm)
	if rd["token"] == "" || rd["token"] == nil {
		t.Fatalf("注册成功应签发令牌: %v", rd)
	}
	var u model.User
	if err := model.DB.Where("username = ?", "mailuser").First(&u).Error; err != nil || u.Email == nil || *u.Email != "mailuser@example.com" || !u.EmailVerified {
		t.Fatalf("注册用户邮箱状态异常: user=%+v err=%v", u, err)
	}

	// 同一个验证码不能重复用于注册
	_, rm2 := do("POST", "/api/auth/register", fmt.Sprintf(`{"username":"mailuser2","password":"MailUserPass123","email":"mailuser@example.com","emailCode":%q}`, code), "")
	if codeOf(rm2) == 0 {
		t.Fatalf("验证码不应可跨用户名重放: %v", rm2)
	}

	// 管理员直接为该注册用户开启邮箱二次认证（模拟已在账号设置验证过邮箱）
	model.DB.Model(&u).UpdateColumn("email_2fa_enabled", true)
	// 登录：无码返回 needEmailCode，并发送登录验证码
	before := len(*mails)
	_, lm := do("POST", "/api/auth/login", `{"username":"mailuser","password":"MailUserPass123"}`, "")
	ld := mustOK(t, "邮箱2FA登录第一步", lm)
	if ld["needEmailCode"] != true || ld["maskedEmail"] != "m***r@example.com" || ld["token"] != nil {
		t.Fatalf("登录第一步响应异常: %v", ld)
	}
	if len(*mails) != before+1 {
		t.Fatal("登录第一步应发送验证码邮件")
	}
	loginCode := lastCode(t, *mails)
	if got := int(ld["retryAfter"].(float64)); got != 60 {
		t.Fatalf("retryAfter 应为 60，实际 %d", got)
	}

	// 60 秒冷却期内再次登录：不重复发送邮件，仍返回 needEmailCode
	_, lm2 := do("POST", "/api/auth/login", `{"username":"mailuser","password":"MailUserPass123"}`, "")
	ld2 := mustOK(t, "冷却期内再次请求登录验证码", lm2)
	if ld2["needEmailCode"] != true || len(*mails) != before+1 {
		t.Fatalf("冷却期内不应重复发信: data=%v mails=%d", ld2, len(*mails))
	}

	// 错误验证码不能登录
	_, bad := do("POST", "/api/auth/login", fmt.Sprintf(`{"username":"mailuser","password":"MailUserPass123","emailCode":%q}`, "111111"), "")
	if codeOf(bad) == 0 || codeOf(bad) != 4007 {
		t.Fatalf("错误邮箱验证码不应登录成功: %v", bad)
	}
	// 正确验证码登录成功
	_, okm := do("POST", "/api/auth/login", fmt.Sprintf(`{"username":"mailuser","password":"MailUserPass123","emailCode":%q}`, loginCode), "")
	okd := mustOK(t, "正确邮箱验证码登录", okm)
	if okd["token"] == nil || okd["token"] == "" {
		t.Fatalf("正确验证码应签发令牌: %v", okd)
	}
	// 已消费的验证码不能重放
	_, replay := do("POST", "/api/auth/login", fmt.Sprintf(`{"username":"mailuser","password":"MailUserPass123","emailCode":%q}`, loginCode), "")
	if codeOf(replay) == 0 {
		t.Fatalf("登录验证码不应可重放: %v", replay)
	}
}

func TestEmailLoginResendsAfterConsumedCode(t *testing.T) {
	do, mails, _ := emailTestEnv(t)
	kv := smtpSettingsForTest()
	kv["register_open"] = "true"
	kv["register_email_verify"] = "true"
	kv["email_2fa_enabled"] = "true"
	saveSiteSettingsForTest(t, kv)

	// 直接创建一个已验证邮箱并开启邮箱二次认证的普通用户
	hash, _ := bcrypt.GenerateFromPassword([]byte("ResendPass123"), bcrypt.MinCost)
	email := "resend@example.com"
	u := model.User{Username: "resenduser", PasswordHash: string(hash), Nickname: "resenduser", Role: "user", GroupID: 1, Email: &email, EmailVerified: true, Email2FAEnabled: true}
	if err := model.DB.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	// 首次登录第一步：发码
	_, lm := do("POST", "/api/auth/login", `{"username":"resenduser","password":"ResendPass123"}`, "")
	mustOK(t, "首次登录第一步", lm)
	if len(*mails) != 1 {
		t.Fatalf("首次登录应发 1 封码邮件，实际 %d", len(*mails))
	}
	firstCode := lastCode(t, *mails)
	// 用码登录成功
	_, lm2 := do("POST", "/api/auth/login", fmt.Sprintf(`{"username":"resenduser","password":"ResendPass123","emailCode":%q}`, firstCode), "")
	mustOK(t, "用码登录", lm2)
	// 立刻重新登录（旧码已消费）：必须立即发新码，不能被 60 秒冷却挡住
	_, lm3 := do("POST", "/api/auth/login", `{"username":"resenduser","password":"ResendPass123"}`, "")
	d3 := mustOK(t, "已消费验证码后重新登录", lm3)
	if d3["needEmailCode"] != true || len(*mails) != 2 {
		t.Fatalf("已消费的验证码不应阻塞新登录验证码发送: data=%v mails=%d", d3, len(*mails))
	}
	if lastCode(t, *mails) == firstCode {
		t.Fatal("重新登录应生成新验证码，而不是复用旧码")
	}
}

func TestEmailBindEnableDisableAndTotpExclusive(t *testing.T) {
	do, mails, adminTok := emailTestEnv(t)
	kv := smtpSettingsForTest()
	kv["email_2fa_enabled"] = "true"
	saveSiteSettingsForTest(t, kv)

	_, sm := do("GET", "/api/me/email", "", adminTok)
	sd := mustOK(t, "读取邮箱状态", sm)
	if sd["email"] != "" || sd["verified"] != false || sd["siteAllows2FA"] != true || sd["smtpReady"] != true {
		t.Fatalf("初始邮箱状态异常: %v", sd)
	}

	// 绑定邮箱：发码 → 验证
	_, m := do("POST", "/api/me/email/send-code", `{"email":"Boss@Example.com"}`, adminTok)
	mustOK(t, "发送绑定邮箱验证码", m)
	code := lastCode(t, *mails)
	if (*mails)[len(*mails)-1].To[0] != "boss@example.com" {
		t.Fatalf("绑定验证码收件人未规范化: %+v", (*mails)[len(*mails)-1])
	}
	_, vm := do("POST", "/api/me/email/verify", fmt.Sprintf(`{"email":"boss@example.com","code":%q}`, code), adminTok)
	vd := mustOK(t, "验证绑定邮箱", vm)
	if vd["email"] != "boss@example.com" || vd["verified"] != true {
		t.Fatalf("绑定邮箱返回异常: %v", vd)
	}

	// 开启邮箱 2FA：会 bump TokenVer，返回新令牌，旧令牌失效
	_, em := do("POST", "/api/me/email-2fa/enable", `{}`, adminTok)
	ed := mustOK(t, "开启邮箱二次认证", em)
	newTok, _ := ed["token"].(string)
	if newTok == "" || newTok == adminTok {
		t.Fatalf("开启邮箱二次认证应返回新令牌: %v", ed)
	}
	_, oldMe := do("GET", "/api/auth/me", "", adminTok)
	if codeOf(oldMe) == 0 {
		t.Fatal("开启邮箱二次认证后旧令牌应失效")
	}
	_, newMe := do("GET", "/api/auth/me", "", newTok)
	mustOK(t, "新令牌访问 /auth/me", newMe)

	// 已开邮箱二次认证时不允许再开启 TOTP
	_, tm := do("POST", "/api/me/totp/setup", `{}`, newTok)
	if codeOf(tm) == 0 || !strings.Contains(msgOf(tm), "邮箱验证码") {
		t.Fatalf("邮箱二次认证开启时不应允许绑定 TOTP: %v", tm)
	}

	// 关闭：密码错误拒绝；密码正确成功；之后普通口令登录不再要验证码
	_, wd := do("POST", "/api/me/email-2fa/disable", `{"password":"wrong-password"}`, newTok)
	if codeOf(wd) != 4006 {
		t.Fatalf("关闭邮箱二次认证输入错误密码应拒绝: %v", wd)
	}
	_, dd := do("POST", "/api/me/email-2fa/disable", `{"password":"AdminPass12345"}`, newTok)
	mustOK(t, "关闭邮箱二次认证", dd)
	_, lm := do("POST", "/api/auth/login", `{"username":"admin","password":"AdminPass12345"}`, "")
	ld := mustOK(t, "关闭后普通登录", lm)
	if ld["token"] == nil || ld["email"] == "" {
		t.Fatalf("关闭邮箱二次认证后应直接签发令牌: %v", ld)
	}
}

func TestEmailCodeAttemptsExpiryAndEnforceTotp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	t.Setenv("CP_DB", "sqlite")
	model.InitDB(dir)
	t.Cleanup(InvalidateSiteSettings)
	saveSiteSettingsForTest(t, map[string]string{"totp_enforce": "true"})

	// 错误 5 次后验证码作废
	code, err := createEmailCode(nil, "u1", "u1@example.com", emailCodePurposeBind, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < emailCodeMaxAttempts; i++ {
		if ok, _ := verifyEmailCode(nil, "u1", "u1@example.com", emailCodePurposeBind, "000000"); ok {
			t.Fatal("错误验证码不应通过")
		}
	}
	if ok, msg := verifyEmailCode(nil, "u1", "u1@example.com", emailCodePurposeBind, code); ok || !(strings.Contains(msg, "次数过多") || strings.Contains(msg, "失效")) {
		t.Fatalf("5 次错误后正确验证码也应失效: ok=%v msg=%s", ok, msg)
	}

	// 过期验证码不可用
	code2, err := createEmailCode(nil, "u1", "u1@example.com", emailCodePurposeBind, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	model.DB.Model(&model.EmailCode{}).Where("email = ? AND used_at IS NULL", "u1@example.com").UpdateColumn("expires_at", time.Now().Add(-time.Minute))
	if ok, msg := verifyEmailCode(nil, "u1", "u1@example.com", emailCodePurposeBind, code2); ok || !strings.Contains(msg, "过期") {
		t.Fatalf("过期验证码不应通过: ok=%v msg=%s", ok, msg)
	}

	// enforceTotpWrite：开启邮箱二次认证且已验证邮箱可放行，否则 428
	email := "a@example.com"
	u := &model.User{ID: 999, Username: "u", Email: &email, EmailVerified: true, Email2FAEnabled: true}
	runMw := func(u *model.User) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/fs/mkdir", nil)
		c.Set("user", u)
		enforceTotpWrite(c)
		if !c.IsAborted() && c.Writer.Written() {
			return w.Code
		}
		return w.Code
	}
	if code := runMw(u); code != 200 {
		t.Fatalf("已开启邮箱二次认证应通过强制 2FA，实际 %d", code)
	}
	u2 := &model.User{ID: 1000, Username: "u2"}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/fs/mkdir", nil)
	c.Set("user", u2)
	enforceTotpWrite(c)
	if !c.IsAborted() || w.Code != 428 {
		t.Fatalf("未绑定两步验证应返回 428，实际 code=%d aborted=%v", w.Code, c.IsAborted())
	}
}
