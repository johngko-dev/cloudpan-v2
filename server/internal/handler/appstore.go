package handler

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/appstore"
	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
)

func appStoreAvailable(c *gin.Context) bool {
	if appstore.Default == nil {
		dto.Fail(c, 503, "应用商店服务未初始化")
		return false
	}
	return true
}

func manifestAllowed(u *model.User, m appstore.Manifest) bool {
	if u == nil {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	if m.FeatureKey == "" {
		return true
	}
	return model.AppAllowed(m.FeatureKey, u)
}

// AppStoreApps GET /api/appstore/apps —— 当前用户可用的已安装应用（动态注册表数据源）。
func (h *SiteHandler) AppStoreApps(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	u := middleware.UserOrNil(c)
	items, err := appstore.Default.ListInstalled(true)
	if err != nil {
		dto.Fail(c, 500, err.Error())
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, it := range items {
		if !manifestAllowed(u, it.Manifest) {
			continue
		}
		out = append(out, gin.H{"appId": it.AppID, "version": it.Version, "enabled": it.Enabled, "manifest": it.Manifest,
			"privileged": it.Privileged, "allowed": true})
	}
	dto.OK(c, out)
}

// AppStoreCreateSession POST /api/appstore/apps/:id/session —— 打开应用窗口前签发短时能力凭据。
func (h *SiteHandler) AppStoreCreateSession(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	u := middleware.UserOrNil(c)
	id := c.Param("id")
	it, err := appstore.Default.GetInstalled(id)
	if err != nil || !it.Enabled {
		dto.Fail(c, 404, "应用未安装或已停用")
		return
	}
	if !manifestAllowed(u, it.Manifest) {
		dto.Fail(c, 403, "当前账号无权使用此应用")
		return
	}
	token, sess, err := appstore.Default.NewSession(u.ID, id)
	if err != nil {
		dto.Fail(c, 500, err.Error())
		return
	}
	dto.OK(c, gin.H{"sid": token, "expiresAt": sess.ExpiresAt, "version": sess.Version, "manifest": it.Manifest})
}

// AppStoreBaseURL GET /api/appstore/meta —— 展示官方商店地址与连通状态（不暴露凭据）。
func (h *SiteHandler) AppStoreMeta(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	dto.OK(c, gin.H{"url": appstore.Default.StoreURL, "coreVersion": appstore.HostAPI})
}

// AppStoreSessionSettingsGet GET /api/appstore/session/settings?keys=... —— 仅本应用命名空间。
func (h *SiteHandler) AppStoreSessionSettingsGet(c *gin.Context) {
	sess := middleware.CurrentAppSession(c)
	if sess == nil {
		dto.Fail(c, 403, "仅应用沙箱可调用")
		return
	}
	prefix := "app." + sess.AppID + "."
	q := model.DB.Where("user_id = ? AND `key` LIKE ?", sess.UserID, prefix+"%")
	if kp := c.Query("keys"); kp != "" {
		keys := []string{}
		for _, k := range strings.Split(kp, ",") {
			k = strings.TrimSpace(k)
			if strings.HasPrefix(k, prefix) && len(k) <= 64 {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			dto.OK(c, map[string]string{})
			return
		}
		q = q.Where("`key` IN ?", keys)
	}
	var rows []model.UserSetting
	q.Find(&rows)
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	dto.OK(c, out)
}

// AppStoreSessionSettingsSet PUT /api/appstore/session/settings {key,value}
func (h *SiteHandler) AppStoreSessionSettingsSet(c *gin.Context) {
	sess := middleware.CurrentAppSession(c)
	if sess == nil {
		dto.Fail(c, 403, "仅应用沙箱可调用")
		return
	}
	var in struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Key) > 64 || len(in.Value) > 1024*1024 {
		dto.Fail(c, 400, "参数错误")
		return
	}
	prefix := "app." + sess.AppID + "."
	if !strings.HasPrefix(in.Key, prefix) {
		dto.Fail(c, 403, "插件只能读写自己的偏好键")
		return
	}
	var n int64
	model.DB.Model(&model.UserSetting{}).Where("user_id = ? AND `key` = ?", sess.UserID, in.Key).Count(&n)
	if n > 0 {
		model.DB.Model(&model.UserSetting{}).Where("user_id = ? AND `key` = ?", sess.UserID, in.Key).Update("value", in.Value)
	} else {
		model.DB.Create(&model.UserSetting{UserID: sess.UserID, Key: in.Key, Value: in.Value})
	}
	dto.OK(c, nil)
}

// AppStoreContent GET /api/appstore/content/:sid/*file —— 沙箱静态资源。
// sid 是 2 小时短时应用会话凭据，不是登录 JWT；由服务端映射到对应版本目录并限制在目录内。
func (h *SiteHandler) AppStoreContent(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	sid := c.Param("sid")
	sess, err := appstore.Default.ResolveSession(sid)
	if err != nil {
		c.String(http.StatusUnauthorized, "应用会话已失效")
		return
	}
	rel := strings.TrimPrefix(c.Param("file"), "/")
	if rel == "" {
		rel = "index.html"
	}
	if strings.Contains(rel, "\\") || strings.Contains(rel, "..") {
		c.String(http.StatusBadRequest, "非法路径")
		return
	}
	base := appstore.Default.AppDir(sess.AppID, sess.Version)
	full := filepath.Join(base, filepath.FromSlash(rel))
	absBase, _ := filepath.Abs(base)
	absFull, _ := filepath.Abs(full)
	if absFull != absBase && !strings.HasPrefix(absFull, absBase+string(os.PathSeparator)) {
		c.String(http.StatusBadRequest, "路径越界")
		return
	}
	st, err := os.Stat(absFull)
	if err == nil && st.IsDir() {
		absFull = filepath.Join(absFull, "index.html")
		st, err = os.Stat(absFull)
	}
	if err != nil || st.IsDir() {
		c.String(http.StatusNotFound, "资源不存在")
		return
	}
	c.Header("Access-Control-Allow-Origin", "*")
	if strings.HasSuffix(strings.ToLower(rel), ".html") {
		c.Header("Cache-Control", "no-cache")
	} else {
		c.Header("Cache-Control", "private, max-age=86400")
	}
	ext := strings.ToLower(filepath.Ext(absFull))
	ct := mime.TypeByExtension(ext)
	switch ext {
	case ".js", ".mjs":
		ct = "text/javascript; charset=utf-8"
	case ".wasm":
		ct = "application/wasm"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".json", ".map":
		ct = "application/json"
	case ".svg":
		ct = "image/svg+xml"
	}
	if ct != "" {
		c.Header("Content-Type", ct)
	}
	f, err := os.Open(absFull)
	if err != nil {
		c.String(http.StatusNotFound, "资源不存在")
		return
	}
	defer f.Close()
	http.ServeContent(c.Writer, c.Request, filepath.Base(absFull), st.ModTime(), f)
}

// AdminAppStoreCatalog GET /api/admin/appstore/catalog
func (h *AdminHandler) AppStoreCatalog(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	cat, fromCache, err := appstore.Default.FetchCatalog(c.Request.Context(), c.Query("refresh") == "1")
	if err != nil {
		dto.Fail(c, 502, "无法连接官方应用商店："+err.Error())
		return
	}
	inst, _ := appstore.Default.ListInstalled(false)
	byID := map[string]appstore.InstalledView{}
	for _, it := range inst {
		byID[it.AppID] = it
	}
	out := make([]gin.H, 0, len(cat.Apps))
	for _, e := range cat.Apps {
		row := gin.H{"entry": e, "installed": false, "installedVersion": "", "enabled": false, "updateAvailable": false, "installedVersions": []string{}}
		if it, ok := byID[e.ID]; ok {
			row["installed"] = true
			row["installedVersion"] = it.Version
			row["enabled"] = it.Enabled
			row["installedVersions"] = it.Versions
			row["updateAvailable"] = appstore.CompareSemver(e.Version, it.Version) > 0
		}
		out = append(out, row)
	}
	dto.OK(c, gin.H{"url": appstore.Default.StoreURL, "fromCache": fromCache, "generatedAt": cat.GeneratedAt, "apps": out})
}

// AdminAppStoreInstall POST /api/admin/appstore/install {id,version?}
func (h *AdminHandler) AppStoreInstall(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	var in struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.ID == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	u := middleware.UserOrNil(c)
	v, err := appstore.Default.Install(c.Request.Context(), in.ID, in.Version, u.ID)
	if err != nil {
		dto.Fail(c, 502, err.Error())
		return
	}
	middleware.Audit(c, "appstore_install", fmt.Sprintf("%s@%s", v.AppID, v.Version))
	dto.OK(c, v)
}

// AdminAppStoreRollback POST /api/admin/appstore/rollback {id,version?}
func (h *AdminHandler) AppStoreRollback(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	var in struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.ID == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	v, err := appstore.Default.Rollback(in.ID, in.Version)
	if err != nil {
		dto.Fail(c, 400, err.Error())
		return
	}
	middleware.Audit(c, "appstore_rollback", fmt.Sprintf("%s@%s", v.AppID, v.Version))
	dto.OK(c, v)
}

// AdminAppStoreToggle POST /api/admin/appstore/toggle {id,enabled}
func (h *AdminHandler) AppStoreToggle(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	var in struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.ID == "" {
		dto.Fail(c, 400, "参数错误")
		return
	}
	if err := appstore.Default.SetEnabled(in.ID, in.Enabled); err != nil {
		dto.Fail(c, 404, "应用未安装")
		return
	}
	middleware.Audit(c, "appstore_toggle", fmt.Sprintf("%s:%v", in.ID, in.Enabled))
	dto.OK(c, gin.H{"appId": in.ID, "enabled": in.Enabled})
}

// AdminAppStoreUninstall DELETE /api/admin/appstore/install/:id
func (h *AdminHandler) AppStoreUninstall(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	id := c.Param("id")
	if err := appstore.Default.Uninstall(id); err != nil {
		dto.Fail(c, 404, "应用未安装")
		return
	}
	middleware.Audit(c, "appstore_uninstall", id)
	dto.OK(c, gin.H{"appId": id, "uninstalled": true})
}

// RegisterStoreStatic 在官方商店所在实例上托管 /appstore/v1 静态目录。
// 目录与 CloudPan 前端/API 分离；发布时只需替换目录文件，不需要重启或升级核心。
func RegisterStoreStatic(r *gin.Engine) {
	if appstore.Default == nil || strings.TrimSpace(appstore.Default.StaticDir) == "" {
		return
	}
	root := appstore.Default.StaticDir
	r.GET("/appstore/v1/*file", func(c *gin.Context) {
		rel := strings.TrimPrefix(c.Param("file"), "/")
		if rel == "" {
			rel = "catalog.json"
		}
		if strings.Contains(rel, "\\") || strings.Contains(rel, "..") {
			c.String(400, "非法路径")
			return
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		absRoot, _ := filepath.Abs(root)
		absFull, _ := filepath.Abs(full)
		if !strings.HasPrefix(absFull, absRoot+string(os.PathSeparator)) {
			c.String(400, "非法路径")
			return
		}
		st, err := os.Stat(absFull)
		if err != nil || st.IsDir() {
			c.String(404, "not found")
			return
		}
		if rel == "catalog.json" || rel == "catalog.sig" {
			c.Header("Cache-Control", "no-cache")
		} else {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		ext := strings.ToLower(filepath.Ext(absFull))
		if ext == ".json" {
			c.Header("Content-Type", "application/json; charset=utf-8")
		} else if ext == ".cpapp" {
			c.Header("Content-Type", "application/octet-stream")
		}
		c.File(absFull)
	})
}

// 保留 time 引用避免移除审计依赖后编译错误（此文件同时被多平台构建）。
var _ = time.Now
