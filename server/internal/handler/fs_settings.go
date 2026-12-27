// fs_settings.go — 站点设置 KV 缓存、公开站点信息、用户设置（从 fs.go 拆出，纯移动）。
// 站点设置是全站热读：公开站点信息、转码开关、WebDAV 门控、通知外发都取它。
package handler

import (
	"cloudpan/internal/dto"
	"cloudpan/internal/model"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"strings"
	"sync"
	"time"
)

// ---- 站点设置（TTL 缓存） ----
// 站点设置是全站热读：公开站点信息、转码开关、WebDAV 门控、通知外发都取它，
// 每次 DB.Find 全表扫在高频请求下纯属浪费。30s TTL + 管理端写入后显式失效。
var (
	siteSettingsMu  sync.RWMutex
	siteSettingsMap map[string]string
	siteSettingsAt  time.Time
)

const siteSettingsTTL = 30 * time.Second

// internalSiteSettingKeys 内部标记键：只供后端逻辑读写（seed/迁移代码直接查库），
// 不对管理端下发。设置页保存时会把拿到的配置整包回传，写入白名单（siteSettingKeys）
// 会拒绝未知键——若把内部键发给前端，整包回传就会报「不支持的设置项」，
// 堵死站点设置的保存与 ONLYOFFICE 连接测试（实测缺陷）。
var internalSiteSettingKeys = map[string]bool{
	"visitor_group_synced":    true, // 访客组同步标记（model.seed 维护）
	"default_policies_seeded": true, // 默认存储策略已预置标记（model.seed 维护）
	"vapid_keys":              true, // Web Push 私钥（仅 push.go 直接读库并解密，绝不下发管理端）
}

func GetSiteSettings() map[string]string {
	siteSettingsMu.RLock()
	if siteSettingsMap != nil && time.Since(siteSettingsAt) < siteSettingsTTL {
		m := siteSettingsMap
		siteSettingsMu.RUnlock()
		return cloneSiteSettings(m)
	}
	siteSettingsMu.RUnlock()

	m := map[string]string{}
	var rows []model.SiteSetting
	model.DB.Find(&rows)
	for _, r := range rows {
		if internalSiteSettingKeys[r.Key] {
			continue
		}
		m[r.Key] = r.Value
	}
	siteSettingsMu.Lock()
	siteSettingsMap, siteSettingsAt = m, time.Now()
	siteSettingsMu.Unlock()
	return cloneSiteSettings(m)
}

func cloneSiteSettings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// InvalidateSiteSettings 管理端写入站点设置后立即失效缓存，否则最长 30s 仍读到旧值
func InvalidateSiteSettings() {
	siteSettingsMu.Lock()
	siteSettingsAt = time.Time{}
	siteSettingsMu.Unlock()
}

// ---- 公开站点信息（无需登录） ----

func (h *SiteHandler) PublicInfo(c *gin.Context) {
	s := GetSiteSettings()
	regOpen := s["register_open"] == "true"
	invite := s["register_invite_code"] != ""
	// 游客登录可用性：站点开关（默认开）且游客账号存在且未被禁用
	guestLogin := s["guest_login"] != "false"
	if guestLogin {
		var gn int64
		model.DB.Model(&model.User{}).Where("username = ? AND disabled = false", model.GuestUsername).Count(&gn)
		guestLogin = gn > 0
	}
	// 站点主题：管理员全局设置，所有用户（游客/普通/管理员）访问都渲染该主题
	theme := s["site_theme"]
	if theme != "win12" && theme != "macos" && theme != "deepin" {
		theme = "win12"
	}
	// 公开演示文档：站点设置 demo_share 填一个分享 token，登录页显示「体验在线文档」入口；
	// 分享不存在或已过期时不暴露（避免登录页出现死链）
	demoShare := ""
	if tok := strings.TrimSpace(s["demo_share"]); tok != "" {
		var dshare model.Share
		if err := model.DB.Where("token = ?", tok).First(&dshare).Error; err == nil && dshare.Available() {
			demoShare = tok
		}
	}
	// 壁纸目录（壁纸中心）：站点设置 wallpaper_catalog 为 JSON 数组 [{"name","url"}]，
	// 解析失败时暴露空数组（不阻断登录页）
	var wpCatalog []map[string]string
	if raw := strings.TrimSpace(s["wallpaper_catalog"]); raw != "" {
		_ = json.Unmarshal([]byte(raw), &wpCatalog)
	}
	if wpCatalog == nil {
		wpCatalog = []map[string]string{}
	}
	edition := "community"
	if h != nil && h.Cfg != nil {
		edition = h.Cfg.Edition
	}
	if edition == "" {
		edition = "community"
	}
	dto.OK(c, gin.H{
		"siteName": s["site_name"], "registerOpen": regOpen, "needInviteCode": invite,
		"version": Version, "edition": edition,
		"officeConfigured":    activeDS() != nil,               // 多 DS 列表优先，回退单 DS 设置
		"standaloneApps":      s["standalone_apps"] != "false", // 独立应用模式（#/app/:app）开关，默认开
		"announcement":        s["announcement"],
		"guestLogin":          guestLogin,
		"theme":               theme,
		"totpEnforce":         s["totp_enforce"] == "true", // A3：登录页/客户端据此提示绑定
		"registerEmailVerify": s["register_email_verify"] == "true",
		"email2faEnabled":     s["email_2fa_enabled"] == "true",
		"smtpReady":           smtpConfigured(s),
		"s3Enabled":           s["s3_enabled"] == "true", // C1：设置页 S3 网关卡片显隐
		"demoShare":           demoShare,
		"brandLogo":           strings.TrimSpace(s["brand_logo"]),
		"wallpaperCatalog":    wpCatalog,
		// 视频转码（CAD/媒体播放器"转码播放"开关的依据）：off/auto/sw + ffmpeg 是否可用
		"transcodeMode":  s["video_transcode"],
		"transcodeReady": probeTranscode(false).ffmpeg,
	})
}

// UserSettingsGet GET /api/settings?keys=a,b,c —— 无 keys 返回该用户全部设置
func (h *SiteHandler) UserSettingsGet(c *gin.Context) {
	x := ctxOf(c)
	q := model.DB.Where("user_id = ?", x.user.ID)
	if kp := c.Query("keys"); kp != "" {
		var keys []string
		for _, k := range strings.Split(kp, ",") {
			if k = strings.TrimSpace(k); k != "" && len(k) <= 64 {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			dto.Fail(c, 400, "参数错误")
			return
		}
		q = q.Where("`key` IN ?", keys)
	}
	var items []model.UserSetting
	q.Find(&items)
	out := make(map[string]string, len(items))
	for _, it := range items {
		out[it.Key] = it.Value
	}
	dto.OK(c, out)
}

// UserSettingsSet PUT /api/settings {key, value}
func (h *SiteHandler) UserSettingsSet(c *gin.Context) {
	x := ctxOf(c)
	var in struct {
		Key   string `json:"key" binding:"required"`
		Value string `json:"value"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Key) > 64 || len(in.Value) > 1024*1024 {
		dto.Fail(c, 400, "参数错误（key/value 超长）")
		return
	}
	// 存在性检查必须带 user_id——否则第二个用户写同 key 时会命中他人的行、
	// 走 UPDATE 分支但 0 行更新，值被静默丢弃
	var n int64
	model.DB.Model(&model.UserSetting{}).Where("user_id = ? AND `key` = ?", x.user.ID, in.Key).Count(&n)
	if n > 0 {
		model.DB.Model(&model.UserSetting{}).
			Where("user_id = ? AND `key` = ?", x.user.ID, in.Key).
			Update("value", in.Value)
	} else {
		model.DB.Create(&model.UserSetting{UserID: x.user.ID, Key: in.Key, Value: in.Value})
	}
	dto.OK(c, nil)
}
