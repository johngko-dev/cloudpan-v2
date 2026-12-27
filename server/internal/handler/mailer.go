package handler

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTP 邮件发送统一实现。
// 站点设置里原有的 notify_email_* 同时服务通知外发和账号邮件（注册激活/邮箱验证码登录），
// 业务调用方只依赖 sendMail，吞掉错误的通知路径与需要把错误反馈给用户的验证码路径分开处理。
// 安全约束：授权码只在内存里解密使用；错误信息不包含密码或验证码。

const (
	smtpDialTimeout = 8 * time.Second
	smtpIOTimeout   = 20 * time.Second
)

type smtpConfig struct {
	Host string
	Port string
	User string
	Pass string
	From string
}

func smtpConfigFromSettings(ss map[string]string) smtpConfig {
	host := strings.TrimSpace(ss["notify_email_host"])
	port := strings.TrimSpace(ss["notify_email_port"])
	if port == "" {
		port = "587"
	}
	user := strings.TrimSpace(ss["notify_email_user"])
	pass := openSecret(ss["notify_email_pass"])
	from := strings.TrimSpace(ss["notify_email_from"])
	if from == "" {
		from = user
	}
	return smtpConfig{Host: host, Port: port, User: user, Pass: pass, From: from}
}

// smtpConfigured 判断数据库中的发信配置是否完整。只用于开关前提和 UI 状态，
// 不代替真实测试邮件（账号/授权码/端口是否正确要靠发送验证）。
func smtpConfigured(ss map[string]string) bool {
	cfg := smtpConfigFromSettings(ss)
	if cfg.Host == "" || cfg.User == "" || cfg.Pass == "" {
		return false
	}
	port, err := strconv.Atoi(cfg.Port)
	return err == nil && port > 0 && port < 65536 && validEmailAddress(firstAddress(cfg.From))
}

type smtpStageError struct {
	Stage string
	Err   error
}

func (e *smtpStageError) Error() string { return e.Err.Error() }
func (e *smtpStageError) Unwrap() error { return e.Err }

func smtpErr(stage string, err error) error {
	if err == nil {
		return nil
	}
	return &smtpStageError{Stage: stage, Err: err}
}

// smtpStageLabel 把底层阶段错误转成管理台可读文案（不暴露任何凭据）。
func smtpStageMessage(err error) string {
	if err == nil {
		return ""
	}
	var se *smtpStageError
	stage := ""
	msg := err.Error()
	if errors.As(err, &se) {
		stage = se.Stage
	}
	// 去掉换行，限制长度，避免 SMTP banner 或异常响应撑破 UI 提示
	msg = strings.Join(strings.Fields(strings.ReplaceAll(msg, "\r", " ")), " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	if len(msg) > 240 {
		msg = msg[:240] + "…"
	}
	switch stage {
	case "config":
		return "SMTP 配置不完整：" + msg
	case "connect":
		return "连接 SMTP 服务器失败：" + msg
	case "tls":
		return "SMTP TLS 握手失败：" + msg
	case "auth":
		return "SMTP 登录认证失败：" + msg
	case "send":
		return "邮件发送被拒绝：" + msg
	default:
		return "邮件发送失败：" + msg
	}
}

func cleanHeaderValue(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(s))
}

func firstAddress(raw string) string {
	raw = cleanHeaderValue(raw)
	if raw == "" {
		return ""
	}
	if addr, err := mail.ParseAddress(raw); err == nil {
		return addr.Address
	}
	return raw
}

// sendMail 通过站点 SMTP 配置同步发送纯文本邮件。收件人必须是已经校验的邮箱地址。
func sendMail(ss map[string]string, tos []string, subject, body string) error {
	cfg := smtpConfigFromSettings(ss)
	if !smtpConfigured(ss) {
		return smtpErr("config", errors.New("请先保存 SMTP 服务器、账号和授权码"))
	}
	from := firstAddress(cfg.From)
	if !validEmailAddress(from) {
		return smtpErr("config", errors.New("发件人邮箱格式不正确"))
	}
	var cleanTos []string
	for _, to := range tos {
		to = strings.ToLower(strings.TrimSpace(to))
		if !validEmailAddress(to) {
			return smtpErr("config", errors.New("收件人邮箱格式不正确"))
		}
		cleanTos = append(cleanTos, to)
	}
	if len(cleanTos) == 0 {
		return smtpErr("config", errors.New("缺少收件人"))
	}
	subject = cleanHeaderValue(subject)
	if subject == "" {
		subject = "CloudPan 邮件"
	}
	msg := buildPlainTextMail(from, cleanTos, subject, body)
	return smtpSendRaw(cfg, from, cleanTos, msg)
}

func buildPlainTextMail(from string, tos []string, subject, body string) []byte {
	headers := []string{
		"From: " + from,
		"To: " + strings.Join(tos, ", "),
		"Subject: " + mime.QEncoding.Encode("UTF-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: base64",
	}
	encodedBody := base64.StdEncoding.EncodeToString([]byte(body))
	// base64 按 76 列折行，兼容性最好
	var wrapped []string
	for len(encodedBody) > 76 {
		wrapped = append(wrapped, encodedBody[:76])
		encodedBody = encodedBody[76:]
	}
	wrapped = append(wrapped, encodedBody)
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + strings.Join(wrapped, "\r\n") + "\r\n")
}

func smtpSendRaw(cfg smtpConfig, from string, tos []string, msg []byte) error {
	addr := net.JoinHostPort(cfg.Host, cfg.Port)
	var conn net.Conn
	var err error
	if cfg.Port == "465" {
		d := &net.Dialer{Timeout: smtpDialTimeout}
		conn, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return smtpErr("connect", err)
		}
	} else {
		conn, err = net.DialTimeout("tcp", addr, smtpDialTimeout)
		if err != nil {
			return smtpErr("connect", err)
		}
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(smtpIOTimeout))

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return smtpErr("connect", err)
	}
	defer client.Close()
	if cfg.Port != "465" {
		// 587/25 等端口优先升级 STARTTLS；若服务端不支持，后续 PlainAuth 会按标准拒绝明文凭据
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
				return smtpErr("tls", err)
			}
		}
	}
	if err := client.Auth(smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)); err != nil {
		return smtpErr("auth", err)
	}
	if err := client.Mail(from); err != nil {
		return smtpErr("send", err)
	}
	for _, to := range tos {
		if err := client.Rcpt(to); err != nil {
			return smtpErr("send", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return smtpErr("send", err)
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return smtpErr("send", err)
	}
	if err := w.Close(); err != nil {
		return smtpErr("send", err)
	}
	_ = client.Quit()
	return nil
}

// sendNotifyEmail 固定收件人通知外发（沿用原行为：失败只写日志，不阻塞业务）。
func sendNotifyEmail(ss map[string]string, p outboundPayload) {
	toRaw := strings.TrimSpace(ss["notify_email_to"])
	if toRaw == "" {
		return
	}
	var tos []string
	for _, t := range strings.Split(toRaw, ",") {
		if t = firstAddress(t); t != "" {
			tos = append(tos, t)
		}
	}
	if len(tos) == 0 {
		return
	}
	body := fmt.Sprintf("用户: %s\n类型: %s\n时间: %s\n\n%s\n", p.Username, p.Type, p.At, p.Content)
	if err := sendMail(ss, tos, "[CloudPan] "+p.Title, body); err != nil {
		log.Printf("[notify] 邮件外发失败: %s", smtpStageMessage(err))
	}
}
