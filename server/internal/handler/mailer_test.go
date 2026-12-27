package handler

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeSMTP 本地假 SMTP 服务：支持 EHLO / AUTH PLAIN / MAIL / RCPT / DATA / QUIT，
// 用于验证真实 SMTP 会话（含 AUTH 和中文正文编码），不依赖外网。
type fakeSMTP struct {
	addr      string
	authFail  bool
	mailFrom  string
	rcptTo    []string
	data      string
	authLine  string
	closeOnce func()
	done      chan struct{}
}

func startFakeSMTP(t *testing.T, authFail bool) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{addr: ln.Addr().String(), authFail: authFail, done: make(chan struct{})}
	go func() {
		defer close(f.done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		br := bufio.NewReader(conn)
		_, _ = fmt.Fprint(conn, "220 localhost ESMTP fake\r\n")
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.TrimRight(line, "\r\n")
			upper := strings.ToUpper(cmd)
			switch {
			case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
				_, _ = fmt.Fprint(conn, "250-localhost\r\n250-AUTH PLAIN\r\n250 OK\r\n")
			case strings.HasPrefix(upper, "AUTH PLAIN"):
				f.authLine = cmd
				if f.authFail {
					_, _ = fmt.Fprint(conn, "535 5.7.8 Authentication failed\r\n")
				} else {
					_, _ = fmt.Fprint(conn, "235 2.7.0 Authentication successful\r\n")
				}
			case strings.HasPrefix(upper, "MAIL FROM:"):
				f.mailFrom = strings.TrimSpace(cmd[len("MAIL FROM:"):])
				_, _ = fmt.Fprint(conn, "250 OK\r\n")
			case strings.HasPrefix(upper, "RCPT TO:"):
				f.rcptTo = append(f.rcptTo, strings.TrimSpace(cmd[len("RCPT TO:"):]))
				_, _ = fmt.Fprint(conn, "250 OK\r\n")
			case upper == "DATA":
				_, _ = fmt.Fprint(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")
				var b strings.Builder
				for {
					dl, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if dl == ".\r\n" || dl == ".\n" {
						break
					}
					if strings.HasPrefix(dl, "..") {
						dl = dl[1:] // 反转 SMTP dot-stuffing
					}
					b.WriteString(dl)
				}
				f.data = b.String()
				_, _ = fmt.Fprint(conn, "250 2.0.0 queued\r\n")
			case upper == "QUIT":
				_, _ = fmt.Fprint(conn, "221 Bye\r\n")
				return
			default:
				_, _ = fmt.Fprint(conn, "250 OK\r\n")
			}
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		select {
		case <-f.done:
		case <-time.After(2 * time.Second):
		}
	})
	return f
}

func smtpCfgForFake(f *fakeSMTP) map[string]string {
	host, port, _ := net.SplitHostPort(f.addr)
	return map[string]string{
		"notify_email_host": host, "notify_email_port": port,
		"notify_email_user": "noreply@example.com", "notify_email_pass": "smtp-secret-pass",
		"notify_email_from": "CloudPan <noreply@example.com>",
	}
}

func TestSendMailAgainstLocalSMTPServer(t *testing.T) {
	f := startFakeSMTP(t, false)
	ss := smtpCfgForFake(f)
	if !smtpConfigured(ss) {
		t.Fatal("带显示名的合法发件人应被视为 SMTP 已配置")
	}
	if err := sendMail(ss, []string{"Alice@Example.com"}, "[CloudPan] 测试主题", "你的验证码是 123456，10 分钟内有效。"); err != nil {
		t.Fatalf("sendMail 失败: %v", err)
	}
	if f.mailFrom != "<noreply@example.com>" {
		t.Fatalf("MAIL FROM 应使用纯邮箱地址，实际 %q", f.mailFrom)
	}
	if len(f.rcptTo) != 1 || f.rcptTo[0] != "<alice@example.com>" {
		t.Fatalf("RCPT TO 应规范化为小写，实际 %v", f.rcptTo)
	}
	if !strings.Contains(f.authLine, "AUTH PLAIN") {
		t.Fatalf("未发送 AUTH PLAIN: %q", f.authLine)
	}
	parts := strings.SplitN(f.data, "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("邮件缺少头部/正文分隔: %q", f.data)
	}
	var subjLine string
	for _, h := range strings.Split(parts[0], "\r\n") {
		if strings.HasPrefix(h, "Subject: ") {
			subjLine = strings.TrimPrefix(h, "Subject: ")
		}
	}
	decodedSubj, err := (&mime.WordDecoder{}).DecodeHeader(subjLine)
	if err != nil || decodedSubj != "[CloudPan] 测试主题" {
		t.Fatalf("中文主题编码异常: %q err=%v", decodedSubj, err)
	}
	bodyRaw := strings.ReplaceAll(parts[1], "\r\n", "")
	bodyBytes, err := base64.StdEncoding.DecodeString(bodyRaw)
	if err != nil || !strings.Contains(string(bodyBytes), "验证码是 123456") {
		t.Fatalf("中文正文 base64 解码异常: %q err=%v", string(bodyBytes), err)
	}
}

func TestSendMailAuthFailureStage(t *testing.T) {
	f := startFakeSMTP(t, true)
	ss := smtpCfgForFake(f)
	err := sendMail(ss, []string{"alice@example.com"}, "x", "y")
	if err == nil {
		t.Fatal("SMTP 认证失败应返回错误")
	}
	msg := smtpStageMessage(err)
	if !strings.Contains(msg, "SMTP 登录认证失败") || strings.Contains(msg, "smtp-secret-pass") {
		t.Fatalf("认证失败提示异常: %s", msg)
	}
}
