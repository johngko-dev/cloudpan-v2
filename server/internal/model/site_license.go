package model

import "time"

// SiteLicense 单个商业插件的站点授权激活记录（每个插件独立一行）。
//
// 开源版核心作为授权客户端：站长在应用中心填入授权码后，核心向官方授权服务器
// （母程序 POST /api/license/verify）联网校验，拿回 Ed25519 签名 token 并本地验签落库；
// 之后插件进程启动门禁、应用中心状态展示都读取本表。授权码明文用 AES-256-GCM 密封存储
// （仅用于每日静默续验/吊销检测），接口一律不回显。
type SiteLicense struct {
	PluginID       string    `gorm:"primaryKey;size:64" json:"pluginId"`
	CodeMasked     string    `gorm:"size:64" json:"codeMasked"`
	CodeEnc        string    `gorm:"type:text" json:"-"` // AES-256-GCM 密封的授权码明文（续验用，绝不外发）
	Token          string    `gorm:"type:text" json:"-"` // 官方签名的授权 token
	Domain         string    `gorm:"size:255" json:"domain"`
	IP             string    `gorm:"size:64" json:"ip"`
	Status         string    `gorm:"size:16;index" json:"status"` // unlicensed|valid|grace|expired|invalid
	Exp            int64     `json:"exp"`                         // 到期 unix 秒（永久授权为远期值）
	GraceUntil     int64     `json:"graceUntil"`                  // 离线宽限截止 unix 秒
	LastVerifiedAt int64     `json:"lastVerifiedAt"`              // 最近一次联网校验成功时间
	LastError      string    `gorm:"type:text" json:"lastError,omitempty"`
	ActivatedAt    int64     `json:"activatedAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// 授权状态常量。
const (
	SiteLicenseUnlicensed = "unlicensed"
	SiteLicenseValid      = "valid"
	SiteLicenseGrace      = "grace"
	SiteLicenseExpired    = "expired"
	SiteLicenseInvalid    = "invalid"
)
