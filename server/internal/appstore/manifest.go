package appstore

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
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

// ConfigField 插件配置表单项；list 类型通过 Fields 声明子字段。
type ConfigField struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        string        `json:"type"` // text/url/password/textarea/switch/select/number/list
	Required    bool          `json:"required,omitempty"`
	Secret      bool          `json:"secret,omitempty"`
	Help        string        `json:"help,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	Default     any           `json:"default,omitempty"`
	Options     []string      `json:"options,omitempty"`
	Fields      []ConfigField `json:"fields,omitempty"`
}

// ConfigSchema 插件声明自己的配置协议；核心据此渲染配置抽屉并校验。
type ConfigSchema struct {
	Version    int           `json:"version"`
	Activation string        `json:"activation"` // auto | config_required
	Fields     []ConfigField `json:"fields"`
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
	Platform      string        `json:"platform,omitempty"`
	// Devices 声明应用支持的客户端设备类型：desktop（桌面）/ mobile（手机云手机）。缺省为 desktop。
	Devices []string `json:"devices,omitempty"`
	// MobileEntry 可选移动端入口（相对插件包根目录）；缺省时移动端使用 entry。
	MobileEntry string `json:"mobileEntry,omitempty"`
	// MobilePortrait 表示该应用已完成手机竖屏适配验收，允许进入手机应用中心（必须与 devices 含 mobile、mobileEntry 同时声明）。
	MobilePortrait bool          `json:"mobilePortrait,omitempty"`
	ConfigSchema   *ConfigSchema `json:"configSchema,omitempty"`
	// Resource 可选插件资源包（大型前端/素材与启动器二进制分离分发）。
	ResourceURL       string `json:"resourceUrl,omitempty"`
	ResourceSize      int64  `json:"resourceSize,omitempty"`
	ResourceSHA256    string `json:"resourceSha256,omitempty"`
	ResourceSignature string `json:"resourceSignature,omitempty"`
}

// PlatformPackage 描述同一应用版本在特定平台（GOOS-GOARCH）下的单文件二进制包。
// 顶层 PackageURL/Size/SHA256/Signature 永远保留 linux-amd64，兼容旧版核心；
// 新版核心在 Windows / macOS / Linux arm64 上优先读取 Platforms 中对应条目。
type PlatformPackage struct {
	PackageURL string `json:"packageUrl"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Signature  string `json:"signature"`
}

// CatalogEntry 商店目录中的一个可安装版本。
type CatalogEntry struct {
	ID                string                     `json:"id"`
	Name              string                     `json:"name"`
	Summary           string                     `json:"summary,omitempty"`
	Version           string                     `json:"version"`
	HostAPI           string                     `json:"hostApi"`
	MinCore           string                     `json:"minCore,omitempty"`
	Runtime           string                     `json:"runtime"`
	Entry             string                     `json:"entry"`
	Icon              string                     `json:"icon,omitempty"`
	IconKey           string                     `json:"iconKey,omitempty"`
	FeatureKey        string                     `json:"featureKey,omitempty"`
	Window            Window                     `json:"window"`
	Permissions       []string                   `json:"permissions"`
	FileHandlers      []FileHandler              `json:"fileHandlers,omitempty"`
	Privileged        bool                       `json:"privileged,omitempty"`
	Changelog         string                     `json:"changelog,omitempty"`
	Platform          string                     `json:"platform,omitempty"`
	Devices           []string                   `json:"devices,omitempty"`
	MobileEntry       string                     `json:"mobileEntry,omitempty"`
	MobilePortrait    bool                       `json:"mobilePortrait,omitempty"`
	ConfigSchema      *ConfigSchema              `json:"configSchema,omitempty"`
	Platforms         map[string]PlatformPackage `json:"platforms,omitempty"`
	PackageURL        string                     `json:"packageUrl"`
	Size              int64                      `json:"size"`
	SHA256            string                     `json:"sha256"`
	Signature         string                     `json:"signature"`
	ResourceURL       string                     `json:"resourceUrl,omitempty"`
	ResourceSize      int64                      `json:"resourceSize,omitempty"`
	ResourceSHA256    string                     `json:"resourceSha256,omitempty"`
	ResourceSignature string                     `json:"resourceSignature,omitempty"`
	PublishedAt       string                     `json:"publishedAt,omitempty"`
	// PriceCents 商业插件售价（分）；0/缺省 = 免费。>0 的插件启动需要有效站点授权。
	PriceCents int64 `json:"priceCents,omitempty"`
}

type Catalog struct {
	SchemaVersion int            `json:"schemaVersion"`
	GeneratedAt   string         `json:"generatedAt"`
	Apps          []CatalogEntry `json:"apps"`
}

func (e CatalogEntry) Manifest() Manifest {
	return Manifest{SchemaVersion: 1, ID: e.ID, Name: e.Name, Summary: e.Summary, Version: e.Version, HostAPI: e.HostAPI, MinCore: e.MinCore,
		Runtime: e.Runtime, Entry: e.Entry, Icon: e.Icon, IconKey: e.IconKey, FeatureKey: e.FeatureKey, Window: e.Window,
		Permissions: e.Permissions, FileHandlers: e.FileHandlers, Privileged: e.Privileged, Changelog: e.Changelog,
		Platform: e.Platform, Devices: NormalizeDevices(e.Devices), MobileEntry: e.MobileEntry, MobilePortrait: e.MobilePortrait,
		ConfigSchema: e.ConfigSchema, ResourceURL: e.ResourceURL, ResourceSize: e.ResourceSize,
		ResourceSHA256: e.ResourceSHA256, ResourceSignature: e.ResourceSignature}
}

// PackageFor 返回指定平台（goos-goarch）对应的包元数据。
// 顶层字段匹配当前平台时直接使用顶层（linux-amd64）；否则查 Platforms 扩展。
func (e CatalogEntry) PackageFor(goos, goarch string) (PlatformPackage, error) {
	key := goos + "-" + goarch
	topPlatform := e.Platform
	if topPlatform == "" {
		topPlatform = "linux-amd64"
	}
	if topPlatform == key {
		return PlatformPackage{PackageURL: e.PackageURL, Size: e.Size, SHA256: e.SHA256, Signature: e.Signature}, nil
	}
	if p, ok := e.Platforms[key]; ok {
		if p.PackageURL == "" || p.Size <= 0 || len(p.SHA256) != 64 || strings.TrimSpace(p.Signature) == "" {
			return PlatformPackage{}, fmt.Errorf("应用 %s 的 %s 平台包声明不完整", e.ID, key)
		}
		return p, nil
	}
	supported := []string{topPlatform}
	for p := range e.Platforms {
		if p != topPlatform {
			supported = append(supported, p)
		}
	}
	sort.Strings(supported)
	return PlatformPackage{}, fmt.Errorf("应用 %s 暂不支持当前平台 %s（已发布平台：%s）", e.ID, key, strings.Join(supported, ", "))
}

// NormalizeDevices 规范化设备声明：空值默认 desktop，去重并保持顺序。
func NormalizeDevices(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		d := strings.ToLower(strings.TrimSpace(raw))
		if d != "desktop" && d != "mobile" {
			continue
		}
		if seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	if len(out) == 0 {
		return []string{"desktop"}
	}
	return out
}

// SupportsDevice 判断清单是否支持指定设备（空值按 desktop 处理）。
func (m Manifest) SupportsDevice(device string) bool {
	d := strings.ToLower(strings.TrimSpace(device))
	if d == "" {
		d = "desktop"
	}
	for _, x := range NormalizeDevices(m.Devices) {
		if x == d {
			return true
		}
	}
	return false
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
	if m.Runtime != "web" && m.Runtime != "binary" {
		return fmt.Errorf("仅支持 runtime=web/binary，收到 %q", m.Runtime)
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
	if m.Platform == "" {
		m.Platform = "linux-amd64"
	}
	m.Devices = NormalizeDevices(m.Devices)
	if m.MobileEntry != "" {
		if err := checkRelPath(m.MobileEntry); err != nil {
			return fmt.Errorf("mobileEntry 路径非法: %w", err)
		}
	}
	if m.MobilePortrait {
		if !m.SupportsDevice("mobile") {
			return fmt.Errorf("mobilePortrait 需要 devices 声明 mobile")
		}
		if strings.TrimSpace(m.MobileEntry) == "" {
			return fmt.Errorf("mobilePortrait 需要独立的 mobileEntry（不能直接复用桌面入口）")
		}
	}
	hasRes := m.ResourceURL != "" || m.ResourceSize > 0 || m.ResourceSHA256 != "" || m.ResourceSignature != ""
	if hasRes {
		if m.ResourceURL == "" || m.ResourceSize <= 0 || len(m.ResourceSHA256) != 64 || strings.TrimSpace(m.ResourceSignature) == "" {
			return fmt.Errorf("资源包完整性信息不完整")
		}
		if strings.HasPrefix(m.ResourceURL, "/") || strings.Contains(m.ResourceURL, "..") {
			return fmt.Errorf("资源包路径非法")
		}
	}
	if err := validateConfigSchema(m.ConfigSchema); err != nil {
		return err
	}
	return nil
}

func validateConfigSchema(cs *ConfigSchema) error {
	if cs == nil {
		return nil
	}
	if cs.Version <= 0 {
		cs.Version = 1
	}
	if cs.Activation == "" {
		cs.Activation = "auto"
	}
	if cs.Activation != "auto" && cs.Activation != "config_required" {
		return fmt.Errorf("configSchema.activation 非法: %q", cs.Activation)
	}
	return validateFields(cs.Fields, 0)
}

func validateFields(fields []ConfigField, depth int) error {
	if depth > 3 {
		return fmt.Errorf("configSchema 嵌套过深")
	}
	seen := map[string]bool{}
	allowed := map[string]bool{"text": true, "url": true, "password": true, "textarea": true, "switch": true, "select": true, "number": true, "list": true}
	for i := range fields {
		f := &fields[i]
		if f.Key == "" || len(f.Key) > 64 || seen[f.Key] {
			return fmt.Errorf("configSchema 字段 key 非法或重复: %q", f.Key)
		}
		seen[f.Key] = true
		if f.Type == "" {
			f.Type = "text"
		}
		if !allowed[f.Type] {
			return fmt.Errorf("configSchema 字段 %s 类型非法: %q", f.Key, f.Type)
		}
		if f.Type == "list" {
			if len(f.Fields) == 0 {
				return fmt.Errorf("configSchema 列表字段 %s 缺少子字段", f.Key)
			}
			if err := validateFields(f.Fields, depth+1); err != nil {
				return err
			}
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
