package appstore

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// OfficialPublicKey 内置的官方商店 Ed25519 公钥（base64 raw 32 bytes）。
	// 私钥只保存在商店离线发布流水线，不随核心仓库或运行时分发。
	OfficialPublicKey = "6pJfDQPoYfeGYeVU7cTPxRRCNa1AnRh5FBNhQj9Sbvk="
	DefaultStoreURL   = "https://yun.johngko.com/appstore/v1"
	MaxCatalogBytes   = 4 << 20
	MaxPackageBytes   = 150 << 20
	MaxResourceBytes  = 512 << 20

	// 大插件包（如流程图/CAD 约 75-80MB）在慢网络下可能超过 90 秒，下载整体超时放宽到 10 分钟；
	// 同时用 Transport 的分段超时兜底，避免连接/响应头阶段无限等待。
	appstoreDownloadTimeout       = 10 * time.Minute
	appstoreResponseHeaderTimeout = 60 * time.Second
)

type Service struct {
	DataDir   string
	StoreURL  string
	StaticDir string
	PubKey    ed25519.PublicKey
	Client    *http.Client
}

var Default *Service

func Init(dataDir, storeURL, staticDir string) *Service {
	storeURL = strings.TrimRight(strings.TrimSpace(storeURL), "/")
	if storeURL == "" {
		storeURL = DefaultStoreURL
	}
	pubRaw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("CP_APPSTORE_PUBLIC_KEY")))
	if len(pubRaw) != ed25519.PublicKeySize {
		pubRaw, _ = base64.StdEncoding.DecodeString(OfficialPublicKey)
	}
	if len(pubRaw) != ed25519.PublicKeySize {
		panic("appstore: invalid embedded public key")
	}
	s := &Service{DataDir: dataDir, StoreURL: storeURL, StaticDir: staticDir, PubKey: ed25519.PublicKey(pubRaw)}
	transport, _ := http.DefaultTransport.(*http.Transport)
	if transport != nil {
		transport = transport.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.ResponseHeaderTimeout = appstoreResponseHeaderTimeout
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.IdleConnTimeout = 90 * time.Second
	s.Client = &http.Client{Timeout: appstoreDownloadTimeout, Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("商店下载重定向次数过多")
		}
		return s.validateStoreURL(req.URL.String(), true)
	}}
	Default = s
	return s
}

func (s *Service) baseOrigin() (*url.URL, error) {
	u, err := url.Parse(s.StoreURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("商店地址配置无效")
	}
	return u, nil
}

// validateStoreURL 强制所有目录/包地址留在官方商店 origin 与 base path 内。
func (s *Service) validateStoreURL(raw string, packageOnly bool) error {
	base, err := s.baseOrigin()
	if err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) {
		return fmt.Errorf("拒绝访问非官方商店地址")
	}
	basePath := strings.TrimRight(base.Path, "/")
	if u.Path != basePath && !strings.HasPrefix(u.Path, basePath+"/") {
		return fmt.Errorf("拒绝访问商店目录之外的地址")
	}
	if packageOnly && !strings.HasPrefix(u.Path, basePath+"/packages/") {
		return fmt.Errorf("包地址必须位于商店 packages 目录")
	}
	return nil
}

// Sign 用于发布端/测试端生成 catalog.sig 或包签名；生产安装只调用 Verify。
func Sign(priv ed25519.PrivateKey, data []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data))
}

func (s *Service) Verify(data []byte, sigB64 string) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("签名格式无效")
	}
	if !ed25519.Verify(s.PubKey, data, sig) {
		return fmt.Errorf("签名校验失败")
	}
	return nil
}

// localStaticPath 把商店 URL 映射到本机静态商店目录；仅允许 StaticDir 内的普通文件。
func (s *Service) localStaticPath(rawURL string) (string, bool) {
	if strings.TrimSpace(s.StaticDir) == "" {
		return "", false
	}
	base, err := s.baseOrigin()
	if err != nil {
		return "", false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", false
	}
	basePath := strings.TrimRight(base.Path, "/")
	if !strings.HasPrefix(u.Path, basePath+"/") {
		return "", false
	}
	rel := strings.TrimPrefix(u.Path, basePath+"/")
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", false
	}
	root := filepath.Clean(s.StaticDir)
	full := filepath.Join(root, clean)
	relCheck, err := filepath.Rel(root, full)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return full, true
}

func readLocalStaticFile(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, os.ErrNotExist
	}
	if st.Size() > max {
		return nil, fmt.Errorf("商店响应超过大小限制")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("商店响应超过大小限制")
	}
	return data, nil
}

func (s *Service) getBytes(ctx context.Context, rawURL string, max int64) ([]byte, error) {
	if err := s.validateStoreURL(rawURL, strings.Contains(rawURL, "/packages/")); err != nil {
		return nil, err
	}
	// 母程序或自建镜像配置了本地商店目录时，优先直接读取本地文件，避免绕公网/反代下载大包。
	if localPath, ok := s.localStaticPath(rawURL); ok {
		if data, err := readLocalStaticFile(localPath, max); err == nil {
			return data, nil
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("读取本地应用商店文件失败: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "CloudPan-AppStore/1.0")
	req.Header.Set("Accept", "application/json, application/octet-stream")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接应用商店失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("应用商店返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("商店响应超过大小限制")
	}
	return data, nil
}

func (s *Service) cacheDir() string { return filepath.Join(s.DataDir, "appstore") }

func (s *Service) verifyCatalog(raw, sig []byte, sigText string) (Catalog, error) {
	if len(sig) > 0 {
		sigText = strings.TrimSpace(string(sig))
	}
	if err := s.Verify(raw, sigText); err != nil {
		return Catalog{}, fmt.Errorf("目录签名无效: %w", err)
	}
	var cat Catalog
	if err := json.Unmarshal(raw, &cat); err != nil {
		return cat, fmt.Errorf("目录 JSON 无效: %w", err)
	}
	if cat.SchemaVersion != 1 {
		return cat, fmt.Errorf("不支持的目录版本")
	}
	seen := map[string]bool{}
	for i := range cat.Apps {
		e := &cat.Apps[i]
		m := e.Manifest()
		if err := ValidateManifest(&m); err != nil {
			return cat, fmt.Errorf("目录条目 %s 无效: %w", e.ID, err)
		}
		if seen[e.ID] {
			return cat, fmt.Errorf("目录存在重复应用 %s", e.ID)
		}
		seen[e.ID] = true
		if e.PackageURL == "" || strings.HasPrefix(e.PackageURL, "/") || strings.Contains(e.PackageURL, "..") {
			return cat, fmt.Errorf("应用 %s 包路径非法", e.ID)
		}
		if len(e.SHA256) != 64 || strings.TrimSpace(e.Signature) == "" {
			return cat, fmt.Errorf("应用 %s 缺少完整性信息", e.ID)
		}
		if e.PriceCents < 0 {
			return cat, fmt.Errorf("应用 %s 价格声明非法", e.ID)
		}
		for plat, pkg := range e.Platforms {
			if plat == "" || strings.ContainsAny(plat, " /\\") {
				return cat, fmt.Errorf("应用 %s 平台标识非法", e.ID)
			}
			if pkg.PackageURL == "" || strings.HasPrefix(pkg.PackageURL, "/") || strings.Contains(pkg.PackageURL, "..") || strings.Contains(pkg.PackageURL, "://") || pkg.Size <= 0 || len(pkg.SHA256) != 64 || strings.TrimSpace(pkg.Signature) == "" {
				return cat, fmt.Errorf("应用 %s 的 %s 平台包声明非法", e.ID, plat)
			}
		}
		if e.ResourceURL != "" {
			if strings.HasPrefix(e.ResourceURL, "/") || strings.Contains(e.ResourceURL, "..") || e.ResourceSize <= 0 || len(e.ResourceSHA256) != 64 || strings.TrimSpace(e.ResourceSignature) == "" {
				return cat, fmt.Errorf("应用 %s 资源包声明非法", e.ID)
			}
		}
	}
	return cat, nil
}

// FetchCatalog 拉取并验签官方目录；网络失败时回退到上次本地缓存并返回 fromCache=true。
func (s *Service) FetchCatalog(ctx context.Context, force bool) (cat Catalog, fromCache bool, err error) {
	raw, err := s.getBytes(ctx, s.StoreURL+"/catalog.json?ts="+fmt.Sprintf("%d", time.Now().UnixNano()), MaxCatalogBytes)
	if err == nil {
		sig, e2 := s.getBytes(ctx, s.StoreURL+"/catalog.sig", 4096)
		if e2 == nil {
			cat, err = s.verifyCatalog(raw, sig, "")
			if err == nil {
				_ = os.MkdirAll(s.cacheDir(), 0o700)
				_ = atomicWrite(filepath.Join(s.cacheDir(), "catalog.json"), raw, 0o600)
				_ = atomicWrite(filepath.Join(s.cacheDir(), "catalog.sig"), sig, 0o600)
				return cat, false, nil
			}
		} else {
			err = e2
		}
	}
	// 远端不可用或校验异常：仅回退到此前已验签缓存，不信任未验证文件。
	cr, e1 := os.ReadFile(filepath.Join(s.cacheDir(), "catalog.json"))
	cs, e2 := os.ReadFile(filepath.Join(s.cacheDir(), "catalog.sig"))
	if e1 == nil && e2 == nil {
		if c2, e3 := s.verifyCatalog(cr, cs, ""); e3 == nil {
			return c2, true, nil
		}
	}
	return cat, false, err
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp-" + fmt.Sprintf("%d", time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
