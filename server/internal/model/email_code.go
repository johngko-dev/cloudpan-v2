package model

import "time"

// EmailCode 邮箱验证码记录：只存验证码哈希，不存明文；按用途隔离，避免注册码被拿去做登录二次认证。
// Purpose: register | bind_email | login_2fa
type EmailCode struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	UserID    *uint      `gorm:"index" json:"userId,omitempty"`
	Username  string     `gorm:"size:64" json:"username,omitempty"`
	Email     string     `gorm:"size:255;index:idx_email_code_lookup" json:"email"`
	Purpose   string     `gorm:"size:24;index:idx_email_code_lookup" json:"purpose"`
	CodeHash  string     `gorm:"size:128" json:"-"`
	ExpiresAt time.Time  `gorm:"index" json:"expiresAt"`
	Attempts  int        `gorm:"default:0" json:"attempts"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	IP        string     `gorm:"size:64" json:"ip"`
}
