package appstore

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const HostAPI = "1.0.0"

// Window 包清单中的窗口默认值。
type Window struct {
	Width             int  `json:"width"`
	Height            int  `json:"height"`
	Multi             bool `json:"multi"`
	Heavy             bool `json:"heavy"`
	Desktop           bool `json:"desktop,omitempty"`
	Pinned            bool `json:"pinned,omitempty"`
	UnmountOnMinimize bool `json:"unmountOnMinimize,omitempty"`
}

// FileHandler 文件关联声明。
type FileHandler struct {
	Ext    []string `json:"ext"`
	Action string   `json:"action"`
}

// Manifest 是包内 manifest.json 与商店目录共享的稳定协议。
type Manifest struct {
	SchemaVersion int           `json:"schemaVersion"`
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Summary       string        `json:"summary,omitempty"`
	Version       string        `json:"version"`
	HostAPI       string        `json:"hostApi"`
	MinCore       string        `json:"minCore,omitempty"`
	Runtime       string        `json:"runtime"`
	Entry         string        `json:"entry"`
	Icon          string        `json:"icon,omitempty"`
	IconKey       string        `json:"iconKey,omitempty"`
	FeatureKey    string        `json:"featureKey,omitempty"`
	Window        Window        `json:"window"`
	Permissions   []string      `json:"permissions"`
	FileHandlers  []FileHandler `json:"fileHandlers,omitempty"`
	Privileged    bool          `json:"privileged,omitempty"`
	Changelog     string        `json:"changelog,omitempty"`
}

// CatalogEntry 商店目录中的一个可安装版本。
type CatalogEntry struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Summary      string        `json:"summary,omitempty"`
	Version      string        `json:"version"`
	HostAPI      string        `json:"hostApi"`
	MinCore      string        `json:"minCore,omitempty"`
	Runtime      string        `json:"runtime"`
	Entry        string        `json:"entry"`
	Icon         string        `json:"icon,omitempty"`
	IconKey      string        `json:"iconKey,omitempty"`
	FeatureKey   string        `json:"featureKey,omitempty"`
	Window       Window        `json:"window"`
	Permissions  []string      `json:"permissions"`
	FileHandlers []FileHandler `json:"fileHandlers,omitempty"`
	Privileged   bool          `json:"privileged,omitempty"`
	Changelog    string        `json:"changelog,omitempty"`
	PackageURL   string        `json:"packageUrl"`
	Size         int64         `json:"size"`
	SHA256       string        `json:"sha256"`
	Signature    string        `json:"signature"`
	PublishedAt  string        `json:"publishedAt,omitempty"`
}

type Catalog struct {
	SchemaVersion int            `json:"schemaVersion"`
	GeneratedAt   string         `json:"generatedAt"`
	Apps          []CatalogEntry `json:"apps"`
}

func (e CatalogEntry) Manifest() Manifest {
	return Manifest{SchemaVersion: 1, ID: e.ID, Name: e.Name, Summary: e.Summary, Version: e.Version, HostAPI: e.HostAPI, MinCore: e.MinCore,
		Runtime: e.Runtime, Entry: e.Entry, Icon: e.Icon, IconKey: e.IconKey, FeatureKey: e.FeatureKey, Window: e.Window,
		Permissions: e.Permissions, FileHandlers: e.FileHandlers, Privileged: e.Privileged, Changelog: e.Changelog}
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,47}$`)
var verRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$`)

// ValidateManifest 校验包声明。安全关键字段不走宽松默认值。
func ValidateManifest(m *Manifest) error {
	if m.SchemaVersion != 1 {
		return fmt.Errorf("不支持的 schemaVersion: %d", m.SchemaVersion)
	}
	if !idRe.MatchString(m.ID) {
		return fmt.Errorf("非法应用 ID: %q", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > 80 {
		return fmt.Errorf("应用名称非法")
	}
	if !verRe.MatchString(m.Version) {
		return fmt.Errorf("版本号非法: %q", m.Version)
	}
	if m.Runtime != "web" {
		return fmt.Errorf("仅支持 runtime=web，收到 %q", m.Runtime)
	}
	if err := CheckHostAPI(m.HostAPI, HostAPI); err != nil {
		return err
	}
	if m.MinCore != "" && CompareSemver(HostAPI, m.MinCore) < 0 {
		return fmt.Errorf("需要核心版本 %s，当前 %s", m.MinCore, HostAPI)
	}
	if err := checkRelPath(m.Entry); err != nil {
		return fmt.Errorf("entry 路径非法: %w", err)
	}
	if m.Icon != "" {
		if err := checkRelPath(m.Icon); err != nil {
			return fmt.Errorf("icon 路径非法: %w", err)
		}
	}
	if m.Window.Width <= 0 {
		m.Window.Width = 900
	}
	if m.Window.Height <= 0 {
		m.Window.Height = 600
	}
	if m.Window.Width > 4000 || m.Window.Height > 4000 {
		return fmt.Errorf("窗口尺寸过大")
	}
	for _, p := range m.Permissions {
		if p == "" || len(p) > 48 {
			return fmt.Errorf("非法权限名: %q", p)
		}
	}
	for i := range m.FileHandlers {
		if m.FileHandlers[i].Action == "" {
			m.FileHandlers[i].Action = "open"
		}
	}
	return nil
}

func checkRelPath(p string) error {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return fmt.Errorf("必须为相对路径")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("包含非法路径段")
		}
	}
	return nil
}

func versionParts(s string) []int {
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	out := []int{}
	for _, p := range strings.Split(s, ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	for len(out) < 3 {
		out = append(out, 0)
	}
	return out[:3]
}

func CompareSemver(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

// CheckHostAPI 支持 ^1.0 / 1.x / >=1.0.0 三种发布常用约束。
func CheckHostAPI(expr, host string) error {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return fmt.Errorf("缺少 hostApi")
	}
	if strings.HasPrefix(expr, "^") {
		want := strings.TrimPrefix(expr, "^")
		if versionParts(host)[0] != versionParts(want)[0] || CompareSemver(host, want) < 0 {
			return fmt.Errorf("hostApi %s 与当前核心 %s 不兼容", expr, host)
		}
		return nil
	}
	if strings.HasPrefix(expr, ">=") {
		if CompareSemver(host, strings.TrimPrefix(expr, ">=")) < 0 {
			return fmt.Errorf("hostApi %s 与当前核心 %s 不兼容", expr, host)
		}
		return nil
	}
	if strings.HasSuffix(expr, ".x") {
		if strconv.Itoa(versionParts(host)[0]) == strings.TrimSuffix(expr, ".x") {
			return nil
		}
		return fmt.Errorf("hostApi %s 与当前核心 %s 不兼容", expr, host)
	}
	if CompareSemver(host, expr) != 0 {
		return fmt.Errorf("hostApi %s 与当前核心 %s 不兼容", expr, host)
	}
	return nil
}

func ParseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("manifest.json 解析失败: %w", err)
	}
	if err := ValidateManifest(&m); err != nil {
		return m, err
	}
	return m, nil
}
