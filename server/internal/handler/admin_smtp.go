package handler

import (
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

// SettingsSMTPTest POST /api/admin/settings/smtp/test
// 使用已保存的 SMTP 配置向指定邮箱（缺省取通知收件人 / 首个管理员邮箱）发测试邮件，
// 同步返回真实发送结果，解决旧版失败只写日志、管理台无从判断 SMTP 是否可用的问题。
func (h *AdminHandler) SettingsSMTPTest(c *gin.Context) {
	var in struct {
		To string `json:"to"`
	}
	_ = c.ShouldBindJSON(&in)
	ss := GetSiteSettings()
	if !smtpConfigured(ss) {
		dto.Fail(c, 400, "请先填写并保存 SMTP 服务器、账号和授权码（发件人需为有效邮箱）")
		return
	}
	to := strings.TrimSpace(in.To)
	if to == "" {
		for _, t := range strings.Split(ss["notify_email_to"], ",") {
			if t = firstAddress(t); t != "" {
				to = t
				break
			}
		}
	}
	if to == "" {
		var admin model.User
		if err := model.DB.Where("role = ? AND email IS NOT NULL AND email <> ''", "admin").Order("id").First(&admin).Error; err == nil && admin.Email != nil {
			to = *admin.Email
		}
	}
	if to == "" {
		dto.Fail(c, 400, "请填写测试收件邮箱，或先在下方填写通知收件人")
		return
	}
	normalized, ok := normalizeEmail(to)
	if !ok {
		dto.Fail(c, 400, "测试收件邮箱格式不正确")
		return
	}
	siteName := strings.TrimSpace(ss["site_name"])
	if siteName == "" {
		siteName = "CloudPan"
	}
	subject := fmt.Sprintf("[%s] SMTP 测试邮件", siteName)
	body := fmt.Sprintf("这是一封来自 %s 的 SMTP 配置测试邮件。\n\n如果你收到此邮件，说明站点设置的 SMTP 服务器、账号认证和发件链路可用。\n发送时间：%s\n", siteName, time.Now().Format("2006-01-02 15:04:05 MST"))
	if err := sendMailFunc(ss, []string{normalized}, subject, body); err != nil {
		middleware.Audit(c, "admin", "SMTP 测试邮件发送失败（"+maskEmail(normalized)+"）")
		dto.Fail(c, 502, smtpStageMessage(err))
		return
	}
	middleware.Audit(c, "admin", "SMTP 测试邮件发送成功（"+maskEmail(normalized)+"）")
	dto.OK(c, gin.H{"sent": true, "to": normalized, "message": "测试邮件已发送，请到收件箱查收（未收到请检查垃圾邮件）"})
}
