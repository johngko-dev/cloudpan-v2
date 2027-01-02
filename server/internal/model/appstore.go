package model

import "time"

// AppRelease 官方商店已安装到本机的一个不可变应用版本。
type AppRelease struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	AppID       string    `gorm:"size:64;uniqueIndex:idx_app_release;index" json:"appId"`
	Version     string    `gorm:"size:32;uniqueIndex:idx_app_release" json:"version"`
	Manifest    string    `gorm:"type:text" json:"manifest"`
	SHA256      string    `gorm:"size:64" json:"sha256"`
	Signature   string    `gorm:"type:text" json:"signature"`
	Source      string    `gorm:"size:255" json:"source"`
	Privileged  bool      `json:"privileged"`
	RelDir      string    `gorm:"size:255" json:"relDir"`
	InstalledBy uint      `json:"installedBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

// AppInstallation 实例级应用安装状态；全局只保留一个活动版本。
type AppInstallation struct {
	AppID   string `gorm:"primaryKey;size:64" json:"appId"`
	Version string `gorm:"size:32" json:"version"`
	Enabled bool   `gorm:"default:true" json:"enabled"`
	// PriceCents 安装时商店目录声明的售价（分）；>0 表示商业插件，启动需有效授权。
	PriceCents  int64     `gorm:"default:0" json:"priceCents"`
	InstalledBy uint      `json:"installedBy"`
	InstalledAt time.Time `json:"installedAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// AppSession 应用沙箱窗口的短时能力凭据（只存哈希，不存明文）。
type AppSession struct {
	TokenHash   string    `gorm:"primaryKey;size:64" json:"-"`
	UserID      uint      `gorm:"index" json:"userId"`
	AppID       string    `gorm:"size:64;index" json:"appId"`
	Version     string    `gorm:"size:32" json:"version"`
	Permissions string    `gorm:"type:text" json:"permissions"`
	ExpiresAt   time.Time `gorm:"index" json:"expiresAt"`
	CreatedAt   time.Time `json:"createdAt"`
}

// PluginConfig 单文件二进制插件的实例级配置；Values 为 JSON（secret 字段 AES-GCM 加密）。
type PluginConfig struct {
	AppID         string     `gorm:"primaryKey;size:64" json:"appId"`
	Values        string     `gorm:"type:text" json:"-"`
	SchemaVersion int        `json:"schemaVersion"`
	Status        string     `gorm:"size:32" json:"status"` // ready / needs_config / error
	LastError     string     `gorm:"type:text" json:"lastError,omitempty"`
	LastTestAt    *time.Time `json:"lastTestAt,omitempty"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}
