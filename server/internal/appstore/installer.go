package appstore

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"cloudpan/internal/model"
	"cloudpan/internal/sitelicense"
)

const (
	MaxUnpackedBytes         = 350 << 20
	MaxResourceUnpackedBytes = 800 << 20
	MaxPackageFiles          = 20000
	MaxResourceFiles         = 50000
)

type InstalledView struct {
	AppID      string           `json:"appId"`
	Version    string           `json:"version"`
	Enabled    bool             `json:"enabled"`
	Manifest   Manifest         `json:"manifest"`
	Release    model.AppRelease `json:"release"`
	Versions   []string         `json:"versions"`
	Privileged bool             `json:"privileged"`
	// PriceCents 安装时商店声明的售价（分）；>0 表示商业插件，启动需有效授权。
	PriceCents int64 `json:"priceCents"`
}

func (s *Service) appRoot() string { return filepath.Join(s.DataDir, "apps") }
func (s *Service) AppDir(appID, version string) string {
	return filepath.Join(s.appRoot(), appID, version)
}

func (s *Service) pickEntry(cat Catalog, id string) (CatalogEntry, error) {
	var found []CatalogEntry
	for _, e := range cat.Apps {
		if e.ID == id {
			found = append(found, e)
		}
	}
	if len(found) == 0 {
		return CatalogEntry{}, fmt.Errorf("商店中没有应用 %q", id)
	}
	sort.Slice(found, func(i, j int) bool { return CompareSemver(found[i].Version, found[j].Version) > 0 })
	return found[0], nil
}

// FindEntry 查找指定版本或最新版。
func (s *Service) FindEntry(cat Catalog, id, version string) (CatalogEntry, error) {
	if version == "" {
		return s.pickEntry(cat, id)
	}
	for _, e := range cat.Apps {
		if e.ID == id && e.Version == version {
			return e, nil
		}
	}
	return CatalogEntry{}, fmt.Errorf("商店中没有 %s@%s", id, version)
}

// Install 官方源下载 → 哈希/签名校验 → 安全解包 → 原子落盘 → 事务激活。
func (s *Service) Install(ctx context.Context, id, version string, userID uint) (*InstalledView, error) {
	cat, _, err := s.FetchCatalog(ctx, true)
	if err != nil {
		return nil, err
	}
	e, err := s.FindEntry(cat, id, version)
	if err != nil {
		return nil, err
	}
	if e.Privileged && e.ID != "browser" && e.ID != "terminal" && e.ID != "officeeditor" {
		return nil, fmt.Errorf("特权权限只能由官方特权应用声明")
	}
	pkg, err := e.PackageFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	if e.Privileged && pkg.Signature == "" {
		return nil, fmt.Errorf("特权应用缺少平台包签名")
	}
	pkgURL := s.StoreURL + "/" + strings.TrimLeft(pkg.PackageURL, "/")
	data, err := s.getBytes(ctx, pkgURL, MaxPackageBytes)
	if err != nil {
		return nil, err
	}
	if pkg.Size > 0 && int64(len(data)) != pkg.Size {
		return nil, fmt.Errorf("应用包大小不一致")
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), pkg.SHA256) {
		return nil, fmt.Errorf("应用包 SHA-256 不一致")
	}
	if err := s.Verify(data, pkg.Signature); err != nil {
		return nil, fmt.Errorf("应用包签名无效: %w", err)
	}
	var resData []byte
	if e.ResourceURL != "" {
		resURL := s.StoreURL + "/" + strings.TrimLeft(e.ResourceURL, "/")
		resData, err = s.getBytes(ctx, resURL, MaxResourceBytes)
		if err != nil {
			return nil, fmt.Errorf("下载插件资源包失败: %w", err)
		}
		if e.ResourceSize > 0 && int64(len(resData)) != e.ResourceSize {
			return nil, fmt.Errorf("插件资源包大小不一致")
		}
		resSum := sha256.Sum256(resData)
		if !strings.EqualFold(hex.EncodeToString(resSum[:]), e.ResourceSHA256) {
			return nil, fmt.Errorf("插件资源包 SHA-256 不一致")
		}
		if err := s.Verify(resData, e.ResourceSignature); err != nil {
			return nil, fmt.Errorf("插件资源包签名无效: %w", err)
		}
	}
	return s.installVerifiedBytes(data, resData, e, pkg, userID)
}

func (s *Service) installVerifiedBytes(data, resData []byte, e CatalogEntry, pkg PlatformPackage, userID uint) (*InstalledView, error) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if err := validateBinaryForPlatform(data, runtime.GOOS); err != nil {
		return nil, fmt.Errorf("插件 %s 应用包无效: %w", e.ID, err)
	}
	m := e.Manifest()
	if err := ValidateManifest(&m); err != nil {
		return nil, err
	}
	m.Platform = platform
	parent := filepath.Dir(s.AppDir(e.ID, e.Version))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(parent, ".plugin-")
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDir)
		}
	}()
	binPath := filepath.Join(tmpDir, pluginExecutableName())
	if err := os.WriteFile(binPath, data, 0o755); err != nil {
		return nil, err
	}
	if err := os.Chmod(binPath, 0o755); err != nil {
		return nil, err
	}
	if err := s.ValidatePluginBinary(binPath, e); err != nil {
		return nil, err
	}
	if len(resData) > 0 {
		resDir := filepath.Join(tmpDir, "resources")
		if err := os.MkdirAll(resDir, 0o755); err != nil {
			return nil, err
		}
		if err := safeUnzip(resData, resDir, MaxResourceFiles, MaxResourceUnpackedBytes); err != nil {
			return nil, fmt.Errorf("插件资源包解压失败: %w", err)
		}
	}
	finalDir := s.AppDir(e.ID, e.Version)
	if old, err := os.Stat(finalDir); err == nil && old.IsDir() {
		_ = os.RemoveAll(finalDir)
	}
	if err := os.Rename(tmpDir, finalDir); err != nil {
		return nil, err
	}
	cleanup = false
	_ = os.MkdirAll(s.pluginRunDir(), 0o755)
	manifestJSON, _ := json.Marshal(m)
	relDir := filepath.ToSlash(filepath.Join("apps", e.ID, e.Version))
	now := time.Now()
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		var rel model.AppRelease
		err := tx.Where("app_id = ? AND version = ?", e.ID, e.Version).First(&rel).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			rel = model.AppRelease{AppID: e.ID, Version: e.Version, Manifest: string(manifestJSON), SHA256: pkg.SHA256,
				Signature: pkg.Signature, Source: s.StoreURL, Privileged: e.Privileged, RelDir: relDir, InstalledBy: userID, CreatedAt: now}
			if err := tx.Create(&rel).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if err := tx.Model(&rel).Updates(map[string]interface{}{"manifest": string(manifestJSON), "sha256": pkg.SHA256,
				"signature": pkg.Signature, "source": s.StoreURL, "privileged": e.Privileged, "rel_dir": relDir}).Error; err != nil {
				return err
			}
		}
		var inst model.AppInstallation
		err = tx.Where("app_id = ?", e.ID).First(&inst).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			inst = model.AppInstallation{AppID: e.ID, Version: e.Version, Enabled: true, PriceCents: e.PriceCents, InstalledBy: userID, InstalledAt: now, UpdatedAt: now}
			return tx.Create(&inst).Error
		}
		if err != nil {
			return err
		}
		return tx.Model(&inst).Updates(map[string]interface{}{"version": e.Version, "enabled": true, "price_cents": e.PriceCents, "updated_at": now}).Error
	})
	if err != nil {
		_ = os.RemoveAll(finalDir)
		return nil, err
	}
	s.StopPlugin(e.ID)
	// 商业插件未激活授权时安装照常完成（下载不设限），但不启动进程：
	// 状态保持 needs_license，站长在应用中心激活后自动放行。
	if e.PriceCents > 0 && !sitelicense.PluginLicenseOK(e.ID) {
		return s.GetInstalled(e.ID)
	}
	if _, err := s.startPluginProc(e.ID, e.Version); err != nil {
		return nil, fmt.Errorf("插件已安装但启动失败: %w", err)
	}
	return s.GetInstalled(e.ID)
}

// validateBinaryForPlatform 校验单文件插件二进制是否符合当前平台的可执行格式。
func validateBinaryForPlatform(data []byte, goos string) error {
	switch goos {
	case "windows":
		if len(data) < 2 || data[0] != 'M' || data[1] != 'Z' {
			return fmt.Errorf("不是有效的 Windows PE 可执行文件")
		}
	case "darwin":
		if len(data) < 4 {
			return fmt.Errorf("不是有效的 macOS Mach-O 可执行文件")
		}
		magic := string(data[:4])
		if magic != "\xfe\xed\xfa\xce" && magic != "\xfe\xed\xfa\xcf" && magic != "\xce\xfa\xed\xfe" && magic != "\xcf\xfa\xed\xfe" && magic != "\xca\xfe\xba\xbe" {
			return fmt.Errorf("不是有效的 macOS Mach-O 可执行文件")
		}
	default:
		if len(data) < 4 || !bytes.Equal(data[:4], []byte{0x7f, 'E', 'L', 'F'}) {
			return fmt.Errorf("不是有效的 Linux ELF 可执行文件")
		}
	}
	return nil
}

func safeUnzip(data []byte, dest string, maxFiles int, maxUnpacked uint64) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("应用包不是有效 ZIP: %w", err)
	}
	if len(zr.File) == 0 || len(zr.File) > maxFiles {
		return fmt.Errorf("应用包文件数量非法")
	}
	var total uint64
	seen := map[string]bool{}
	destClean := filepath.Clean(dest) + string(os.PathSeparator)
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = strings.TrimSuffix(name, "/")
		if name == "" || name == "." {
			continue
		}
		if strings.HasPrefix(name, "/") || !fs.ValidPath(name) || strings.Contains(name, "..") {
			return fmt.Errorf("应用包包含非法路径: %s", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("应用包禁止包含符号链接")
		}
		if seen[name] {
			return fmt.Errorf("应用包包含重复路径: %s", name)
		}
		seen[name] = true
		total += f.UncompressedSize64
		if total > maxUnpacked {
			return fmt.Errorf("解压后体积超过限制")
		}
		outPath := filepath.Join(dest, filepath.FromSlash(name))
		if !strings.HasPrefix(filepath.Clean(outPath)+string(os.PathSeparator), destClean) && filepath.Clean(outPath) != filepath.Clean(dest) {
			return fmt.Errorf("应用包路径越界")
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(outPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		n, cerr := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		_ = out.Close()
		_ = rc.Close()
		if cerr != nil {
			return cerr
		}
		if uint64(n) != f.UncompressedSize64 {
			return fmt.Errorf("解压文件大小异常: %s", name)
		}
	}
	return nil
}

func (s *Service) GetInstalled(id string) (*InstalledView, error) {
	var inst model.AppInstallation
	if err := model.DB.Where("app_id = ?", id).First(&inst).Error; err != nil {
		return nil, err
	}
	var rel model.AppRelease
	if err := model.DB.Where("app_id = ? AND version = ?", id, inst.Version).First(&rel).Error; err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal([]byte(rel.Manifest), &m); err != nil {
		return nil, err
	}
	var vers []string
	model.DB.Model(&model.AppRelease{}).Where("app_id = ?", id).Order("created_at DESC").Pluck("version", &vers)
	return &InstalledView{AppID: id, Version: inst.Version, Enabled: inst.Enabled, Manifest: m, Release: rel, Versions: vers, Privileged: rel.Privileged, PriceCents: inst.PriceCents}, nil
}

func (s *Service) ListInstalled(onlyEnabled bool) ([]InstalledView, error) {
	var insts []model.AppInstallation
	q := model.DB.Order("installed_at DESC")
	if onlyEnabled {
		q = q.Where("enabled = ?", true)
	}
	if err := q.Find(&insts).Error; err != nil {
		return nil, err
	}
	out := make([]InstalledView, 0, len(insts))
	for _, inst := range insts {
		v, err := s.GetInstalled(inst.AppID)
		if err == nil {
			out = append(out, *v)
		}
	}
	return out, nil
}

// Rollback 切换到该应用此前安装过的另一个版本；目录必须完整存在。
func (s *Service) Rollback(id, target string) (*InstalledView, error) {
	cur, err := s.GetInstalled(id)
	if err != nil {
		return nil, err
	}
	if target == "" || target == cur.Version {
		var next model.AppRelease
		err = model.DB.Where("app_id = ? AND version <> ?", id, cur.Version).Order("created_at DESC").First(&next).Error
		if err != nil {
			return nil, fmt.Errorf("没有可回滚的历史版本")
		}
		target = next.Version
	}
	var rel model.AppRelease
	if err := model.DB.Where("app_id = ? AND version = ?", id, target).First(&rel).Error; err != nil {
		return nil, fmt.Errorf("目标版本未安装")
	}
	if st, err := os.Stat(s.pluginBinary(id, target)); err != nil || st.IsDir() {
		return nil, fmt.Errorf("目标版本插件二进制缺失（旧静态前端包不可回滚为二进制插件）")
	}
	oldVersion := cur.Version
	now := time.Now()
	if err := model.DB.Model(&model.AppInstallation{}).Where("app_id = ?", id).Updates(map[string]interface{}{"version": target, "updated_at": now}).Error; err != nil {
		return nil, err
	}
	s.StopPlugin(id)
	if _, err := s.startPluginProc(id, target); err != nil {
		// 回滚启动失败：自动切回旧版本并恢复服务
		_ = model.DB.Model(&model.AppInstallation{}).Where("app_id = ?", id).Update("version", oldVersion).Error
		_, _ = s.startPluginProc(id, oldVersion)
		return nil, fmt.Errorf("回滚版本启动失败，已恢复 v%s: %w", oldVersion, err)
	}
	return s.GetInstalled(id)
}

func (s *Service) SetEnabled(id string, enabled bool) error {
	res := model.DB.Model(&model.AppInstallation{}).Where("app_id = ?", id).Updates(map[string]interface{}{"enabled": enabled, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	if !enabled {
		s.StopPlugin(id)
	} else {
		// 重新启用：零配置插件立即恢复进程；配置必填插件由状态机判定 needs_config
		s.StopPlugin(id)
	}
	return nil
}

// Uninstall 删除二进制、版本记录、插件配置、全部会话和 app.<id>.* 用户偏好；不删除云盘文件。
func (s *Service) Uninstall(id string) error {
	if _, err := s.GetInstalled(id); err != nil {
		return err
	}
	s.StopPlugin(id)
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("app_id = ?", id).Delete(&model.AppSession{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", id).Delete(&model.PluginConfig{}).Error; err != nil {
			return err
		}
		if err := tx.Where("`key` LIKE ?", "app."+id+".%").Delete(&model.UserSetting{}).Error; err != nil {
			return err
		}
		if err := tx.Where("app_id = ?", id).Delete(&model.AppRelease{}).Error; err != nil {
			return err
		}
		return tx.Where("app_id = ?", id).Delete(&model.AppInstallation{}).Error
	})
	if err != nil {
		return err
	}
	_ = os.RemoveAll(filepath.Join(s.appRoot(), id))
	_ = os.RemoveAll(filepath.Join(s.DataDir, "plugins", id))
	_ = os.Remove(s.PluginSocket(id))
	return nil
}

// NewSession 为用户 + 已安装应用签发短时沙箱能力凭据。明文只返回一次。
func (s *Service) NewSession(userID uint, appID string) (string, *model.AppSession, error) {
	v, err := s.GetInstalled(appID)
	if err != nil || !v.Enabled {
		return "", nil, fmt.Errorf("应用未安装或已停用")
	}
	if st, msg := s.PluginStatus(appID); st != PluginReady {
		if st == PluginNeedsConfig {
			return "", nil, fmt.Errorf("应用待管理员在应用中心完成配置")
		}
		if msg != "" {
			return "", nil, fmt.Errorf("应用尚未就绪: %s", msg)
		}
		return "", nil, fmt.Errorf("应用当前状态不可用: %s", st)
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := "cpa_" + hex.EncodeToString(raw)
	h := sha256.Sum256([]byte(token))
	now := time.Now()
	sess := &model.AppSession{TokenHash: hex.EncodeToString(h[:]), UserID: userID, AppID: appID, Version: v.Version,
		Permissions: strings.Join(v.Manifest.Permissions, ","), ExpiresAt: now.Add(2 * time.Hour), CreatedAt: now}
	if err := model.DB.Create(sess).Error; err != nil {
		return "", nil, err
	}
	_ = model.DB.Where("expires_at < ?", now.Add(-time.Hour)).Delete(&model.AppSession{}).Error
	return token, sess, nil
}

// ResolveSession 校验能力凭据哈希、有效期与安装状态。
func (s *Service) ResolveSession(token string) (*model.AppSession, error) {
	if !strings.HasPrefix(token, "cpa_") {
		return nil, fmt.Errorf("not app session")
	}
	h := sha256.Sum256([]byte(token))
	var sess model.AppSession
	if err := model.DB.Where("token_hash = ?", hex.EncodeToString(h[:])).First(&sess).Error; err != nil {
		return nil, err
	}
	if time.Now().After(sess.ExpiresAt) {
		_ = model.DB.Delete(&model.AppSession{}, "token_hash = ?", sess.TokenHash).Error
		return nil, fmt.Errorf("session expired")
	}
	var inst model.AppInstallation
	if err := model.DB.Where("app_id = ? AND enabled = ?", sess.AppID, true).First(&inst).Error; err != nil {
		return nil, fmt.Errorf("app disabled or uninstalled")
	}
	return &sess, nil
}

// DefaultGetInstalled 供权限接口校验应用是否存在（避免 handler 直接判空 appstore.Default）。
func DefaultGetInstalled(id string) (*InstalledView, error) {
	if Default == nil {
		return nil, fmt.Errorf("appstore not initialized")
	}
	return Default.GetInstalled(id)
}
