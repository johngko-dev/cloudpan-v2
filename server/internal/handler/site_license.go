package handler

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/sitelicense"
)

// SiteLicenseHandler 开源版核心的商业插件授权客户端接口（仅管理员）。
// 激活是联网动作：核心把 {code, domain, ip, pluginId} POST 到官方授权服务器
// （CP_LICENSE_SERVER，默认 https://yun.johngko.com）的 /api/license/verify，
// 拿回 Ed25519 签名 token 后本地验签落库；每个插件独立一条授权记录。
type SiteLicenseHandler struct{}

// SiteLicenseStatus GET /api/admin/site-license/status —— 本站各插件授权状态总览。
func (h *SiteLicenseHandler) Status(c *gin.Context) {
	if sitelicense.Default == nil {
		dto.Fail(c, 503, "授权服务未初始化")
		return
	}
	rows := sitelicense.List()
	out := make([]gin.H, 0, len(rows))
	now := time.Now().Unix()
	for _, r := range rows {
		out = append(out, gin.H{
			"pluginId": r.PluginID, "codeMasked": r.CodeMasked, "domain": r.Domain, "ip": r.IP,
			"status": sitelicense.EffectiveStatus(r, time.Now()), "exp": r.Exp, "graceUntil": r.GraceUntil,
			"lastVerifiedAt": r.LastVerifiedAt, "lastError": r.LastError, "activatedAt": r.ActivatedAt,
			"expired": now > r.GraceUntil,
		})
	}
	dto.OK(c, gin.H{"server": sitelicense.Default.ServerURL, "licenses": out})
}

// SiteLicenseActivate POST /api/admin/site-license/activate {pluginId, code, domain?}
// 用授权码联网激活单个插件；domain 缺省取请求 Host（前端会带站点域名）。
func (h *SiteLicenseHandler) Activate(c *gin.Context) {
	if sitelicense.Default == nil {
		dto.Fail(c, 503, "授权服务未初始化")
		return
	}
	var in struct {
		PluginID string `json:"pluginId"`
		Code     string `json:"code"`
		Domain   string `json:"domain"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.PluginID) == "" || strings.TrimSpace(in.Code) == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	domain := strings.TrimSpace(in.Domain)
	if domain == "" {
		domain = strings.TrimSpace(c.Request.Host)
	}
	// IP 绑定：探测公网出口 IP；探测失败不阻断（未绑 IP 的授权码仍可激活）。
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	ip := sitelicense.Default.DetectPublicIP(ctx)
	cancel()
	row, err := sitelicense.Default.Activate(c.Request.Context(), in.PluginID, in.Code, domain, ip)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	middleware.Audit(c, "site_license_activate", in.PluginID)
	dto.OK(c, gin.H{
		"pluginId": row.PluginID, "status": row.Status, "domain": row.Domain, "ip": row.IP,
		"exp": row.Exp, "graceUntil": row.GraceUntil, "codeMasked": row.CodeMasked,
	})
}

// SiteLicenseDeactivate POST /api/admin/site-license/deactivate {pluginId}
// 清除本地授权记录（换码/停用前使用；不改变服务端授权码状态）。
func (h *SiteLicenseHandler) Deactivate(c *gin.Context) {
	var in struct {
		PluginID string `json:"pluginId"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.PluginID) == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if err := sitelicense.Deactivate(in.PluginID); err != nil {
		dto.Fail(c, 500, err.Error())
		return
	}
	middleware.Audit(c, "site_license_deactivate", in.PluginID)
	dto.OK(c, gin.H{"pluginId": in.PluginID, "deactivated": true})
}
