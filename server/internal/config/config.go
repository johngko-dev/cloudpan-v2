package config

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
)

const (
	EditionCommunity = "community"
	EditionOfficial  = "official"
)

type Config struct {
	Port        string
	Bind        string // 可选监听地址 CP_BIND（如 127.0.0.1）；空 = 监听所有网卡（原行为）
	DataDir     string // 绝对路径：数据库、回收站、上传临时区
	Secret      []byte // JWT/签名共用密钥（持久化在 DataDir/secret.key）
	PublicURL   string // 对外可访问地址（ONLYOFFICE 拉取文件/回调用）
	AppStoreURL string // 官方应用商店目录地址
	AppStoreDir string // 本机托管商店静态目录（仅官方母程序使用）
	// DownloadsDir 官方母程序的下载中心私有目录（/downloads/ 静态文件，不进公开仓库）
	DownloadsDir string
	// LicenseServerURL 插件授权服务器根地址（官方母程序站点）：商业插件激活/续验的
	// POST {LicenseServerURL}/api/license/verify 端点所在；CP_LICENSE_SERVER 可覆盖。
	LicenseServerURL string
	// Edition 发布形态：community（GitHub 公开免费版，默认，提供系统更新）
	// / official（作者母程序 yun.johngko.com，不提供系统更新与商店静态托管等公开版专属功能）
	Edition string
	// PublicURLOverridden 仅当环境变量 CP_PUBLIC_URL 显式设置时为真；
	// 未设置时 PublicURL 是 localhost 默认值，不代表运维意图
	PublicURLOverridden bool
}

func Load() *Config {
	c := &Config{Port: "18322", Edition: EditionCommunity}
	if ed := strings.ToLower(strings.TrimSpace(os.Getenv("CP_EDITION"))); ed == EditionOfficial {
		c.Edition = EditionOfficial
	}
	if p := os.Getenv("CP_PORT"); p != "" {
		c.Port = p
	}
	c.Bind = strings.TrimSpace(os.Getenv("CP_BIND"))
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
	c.DownloadsDir = strings.TrimSpace(os.Getenv("CP_DOWNLOADS_DIR"))
	// 插件授权服务器（母程序官方站点根地址）：商业插件联网激活/续验用，默认官方母程序。
	c.LicenseServerURL = strings.TrimSpace(os.Getenv("CP_LICENSE_SERVER"))
	if c.LicenseServerURL == "" {
		c.LicenseServerURL = "https://yun.johngko.com"
	}
	c.LicenseServerURL = strings.TrimRight(c.LicenseServerURL, "/")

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

func (c *Config) IsOfficial() bool { return c != nil && c.Edition == EditionOfficial }

// OfficialDownloadsDir 返回官方下载中心目录：优先 CP_DOWNLOADS_DIR；
// 未显式设置时按安装根（server/data 的上两级）下的 private/downloads 推断。
func (c *Config) OfficialDownloadsDir() string {
	if c == nil {
		return ""
	}
	if c.DownloadsDir != "" {
		return c.DownloadsDir
	}
	root := filepath.Dir(filepath.Dir(c.DataDir))
	return filepath.Join(root, "private", "downloads")
}

func (c *Config) Sub(name string) string {
	p := filepath.Join(c.DataDir, name)
	_ = os.MkdirAll(p, 0o755)
	return p
}

// ProjectRootFromDataDir 根据数据目录的部署布局推断项目/安装根目录：
// 源码版与母程序为 <项目根>/server/data，二进制发布版为 <安装根>/data。
func ProjectRootFromDataDir(dataDir string) string {
	d := strings.TrimSpace(dataDir)
	if d == "" {
		if wd, err := os.Getwd(); err == nil {
			d = wd
		} else {
			d = "."
		}
	}
	if abs, err := filepath.Abs(d); err == nil {
		d = abs
	}
	d = filepath.Clean(d)
	if strings.EqualFold(filepath.Base(d), "data") {
		parent := filepath.Dir(d)
		if strings.EqualFold(filepath.Base(parent), "server") {
			return filepath.Dir(parent)
		}
		return parent
	}
	return filepath.Dir(d)
}

// DefaultStorageRoot 返回项目根目录下的统一存储根（<项目根>/storage），
// 本地盘默认挂载到其盘符子目录，不再放进 server/data。
func DefaultStorageRoot(dataDir string) string {
	return filepath.Join(ProjectRootFromDataDir(dataDir), "storage")
}

// DefaultLocalDiskRoot 返回默认本地盘挂载目录（<项目根>/storage/<盘符>）。
func DefaultLocalDiskRoot(dataDir, letter string) string {
	l := strings.ToLower(strings.TrimSpace(letter))
	if l == "" {
		l = "c"
	}
	return filepath.Join(DefaultStorageRoot(dataDir), l)
}
