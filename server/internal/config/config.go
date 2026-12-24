package config

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Port        string
	DataDir     string // 绝对路径：数据库、回收站、上传临时区
	Secret      []byte // JWT/签名共用密钥（持久化在 DataDir/secret.key）
	PublicURL   string // 对外可访问地址（ONLYOFFICE 拉取文件/回调用）
	AppStoreURL string // 官方应用商店目录地址
	AppStoreDir string // 本机托管商店静态目录（仅商店服务器设置）
	// PublicURLOverridden 仅当环境变量 CP_PUBLIC_URL 显式设置时为真；
	// 未设置时 PublicURL 是 localhost 默认值，不代表运维意图
	PublicURLOverridden bool
}

func Load() *Config {
	c := &Config{Port: "18322"}
	if p := os.Getenv("CP_PORT"); p != "" {
		c.Port = p
	}
	dataDir := os.Getenv("CP_DATA")
	if dataDir == "" {
		dataDir = "./data"
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		abs = dataDir
	}
	c.DataDir = abs
	_ = os.MkdirAll(c.DataDir, 0o755)

	if u := os.Getenv("CP_PUBLIC_URL"); u != "" {
		c.PublicURL = u
		c.PublicURLOverridden = true
	} else {
		c.PublicURL = "http://localhost:" + c.Port
	}

	c.AppStoreURL = os.Getenv("CP_APPSTORE_URL")
	if c.AppStoreURL == "" {
		c.AppStoreURL = "https://yun.johngko.com/appstore/v1"
	}
	c.AppStoreURL = strings.TrimRight(c.AppStoreURL, "/")
	c.AppStoreDir = os.Getenv("CP_APPSTORE_DIR")

	keyPath := filepath.Join(c.DataDir, "secret.key")
	if b, err := os.ReadFile(keyPath); err == nil && len(b) >= 32 {
		c.Secret = b
	} else {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		_ = os.WriteFile(keyPath, buf, 0o600)
		c.Secret = buf
	}
	return c
}

func (c *Config) Sub(name string) string {
	p := filepath.Join(c.DataDir, name)
	_ = os.MkdirAll(p, 0o755)
	return p
}
