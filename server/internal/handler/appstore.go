package handler

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/appstore"
	"cloudpan/internal/authz"
	"cloudpan/internal/dto"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"cloudpan/internal/sitelicense"
)

func appStoreAvailable(c *gin.Context) bool {
	if appstore.Default == nil {
		dto.Fail(c, 503, "应用商店服务未初始化")
		return false
	}
	return true
}

func manifestAllowed(u *model.User, m appstore.Manifest) bool {
	return authz.CanUseApp(u, m.ID)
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
	device := strings.ToLower(strings.TrimSpace(c.Query("device")))
	if device == "" {
		device = "desktop"
	}
	out := make([]gin.H, 0, len(items))
	for _, it := range items {
		if !manifestAllowed(u, it.Manifest) {
			continue
		}
		if !it.Manifest.SupportsDevice(device) {
			continue
		}
		st, msg := appstore.Default.PluginStatus(it.AppID)
		// 只有 ready 的插件才进入桌面/文件关联/普通用户可见列表；管理员在应用中心查看待配置与错误状态。
		if st != appstore.PluginReady {
			continue
		}
		out = append(out, gin.H{"appId": it.AppID, "version": it.Version, "enabled": it.Enabled, "status": st, "statusMessage": msg,
			"manifest": it.Manifest, "privileged": it.Privileged, "allowed": true})
	}
	dto.OK(c, out)
}

// MobileAppStoreCatalog GET /api/mobile/appstore/catalog —— 手机应用中心目录。
// 只返回已完成竖屏适配门禁的应用（devices 含 mobile、独立 mobileEntry、mobilePortrait=true）；
// 管理员可安装/更新，普通成员仅看到已安装且启用的竖屏应用。
func (h *SiteHandler) MobileAppStoreCatalog(c *gin.Context) {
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
	u := middleware.UserOrNil(c)
	isAdmin := u != nil && u.Role == "admin"
	out := make([]gin.H, 0, len(cat.Apps))
	for _, e := range cat.Apps {
		m := e.Manifest()
		if !m.SupportsDevice("mobile") || !m.MobilePortrait || strings.TrimSpace(m.MobileEntry) == "" {
			continue
		}
		// 普通用户手机应用中心只返回已安装、已就绪且被授权的竖屏插件，不泄露未授权应用清单。
		if !isAdmin && !authz.CanUseApp(u, e.ID) {
			continue
		}
		row := gin.H{"entry": e, "installed": false, "installedVersion": "", "enabled": false, "status": appstore.PluginNotInstalled, "statusMessage": "", "updateAvailable": false, "installedVersions": []string{}}
		if it, ok := byID[e.ID]; ok {
			st, msg := appstore.Default.PluginStatus(e.ID)
			row["installed"] = true
			row["installedVersion"] = it.Version
			row["enabled"] = it.Enabled
			row["status"] = st
			row["statusMessage"] = msg
			row["installedVersions"] = it.Versions
			row["updateAvailable"] = appstore.CompareSemver(e.Version, it.Version) > 0
		}
		out = append(out, row)
	}
	dto.OK(c, gin.H{
		"url": appstore.Default.StoreURL, "fromCache": fromCache, "generatedAt": cat.GeneratedAt,
		"apps": out, "canInstall": isAdmin,
	})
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
	if st, msg := appstore.Default.PluginStatus(id); st != appstore.PluginReady {
		text := "应用尚未就绪"
		if st == appstore.PluginNeedsConfig {
			text = "应用等待管理员在应用中心完成配置并测试连接"
		} else if st == appstore.PluginDisabled {
			text = "应用已停用"
		} else if st == appstore.PluginError && msg != "" {
			text = "应用启动失败：" + msg
		}
		dto.Fail(c, 409, text)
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
	// 插件的项目自动保存（如云幕剪辑时间线 + 素材索引）可能超过 1MB，单独放宽到 8MB。
	if err := c.ShouldBindJSON(&in); err != nil || len(in.Key) > 64 || len(in.Value) > 8*1024*1024 {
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

// AppStoreContent GET /api/appstore/content/:sid/*file —— 将受控会话请求反向代理到单文件插件 Unix Socket。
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
	if st, _ := appstore.Default.PluginStatus(sess.AppID); st != appstore.PluginReady {
		c.String(http.StatusConflict, "插件尚未就绪")
		return
	}
	// 权限即时生效：管理员收回组授权/个人禁用/插件停用后，旧 sid 资源与接口请求立即被拒绝。
	var su model.User
	if model.DB.First(&su, sess.UserID).Error != nil || su.Disabled || !authz.CanUseApp(&su, sess.AppID) {
		c.String(http.StatusForbidden, "当前账号无权使用此应用或权限已变更")
		return
	}
	var curInst model.AppInstallation
	if model.DB.Where("app_id = ? AND enabled = ?", sess.AppID, true).First(&curInst).Error != nil || curInst.Version != sess.Version {
		c.String(http.StatusConflict, "应用版本已变更或已停用，请重新打开")
		return
	}
	// 官方签名的特权 Office 插件需要真实同源 origin（docsapi 子资源 CORS），
	// 不能带 opaque-origin 的 CSP sandbox；其余插件由全局中间件强制严格沙箱。
	if sess.AppID == "officeeditor" {
		var relRow model.AppRelease
		if err := model.DB.Where("app_id = ? AND version = ? AND privileged = ?", sess.AppID, sess.Version, true).First(&relRow).Error; err == nil {
			if csp := c.Writer.Header().Get("Content-Security-Policy"); csp != "" {
				csp = strings.Replace(csp, "sandbox allow-scripts allow-forms allow-modals allow-popups allow-downloads; ", "", 1)
				csp = strings.Replace(csp, "default-src", "frame-ancestors 'self'; default-src", 1)
				c.Writer.Header().Set("Content-Security-Policy", csp)
			}
		}
	}
	proc, _, err := appstore.Default.EnsurePluginProc(sess.AppID)
	if err != nil {
		c.String(http.StatusBadGateway, "插件服务不可用: "+err.Error())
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
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "plugin"})
	proxy.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", proc.Socket())
	}}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, e error) {
		http.Error(w, "插件服务响应失败: "+e.Error(), http.StatusBadGateway)
	}
	orig := proxy.Director
	q := c.Request.URL.RawQuery
	publicHost := c.Request.Host
	publicPrefix := publicHost + "/api/appstore/content/" + sid
	publicProto := c.GetHeader("X-Forwarded-Proto")
	if publicProto == "" {
		if c.Request.TLS != nil {
			publicProto = "https"
		} else {
			publicProto = "http"
		}
	}
	proxy.Director = func(req *http.Request) {
		orig(req)
		req.URL.Scheme = "http"
		req.URL.Host = "plugin"
		req.URL.Path = "/" + rel
		req.URL.RawPath = ""
		req.URL.RawQuery = q
		req.Host = "plugin"
		req.Header.Set("X-CloudPan-Public-Prefix", publicPrefix)
		req.Header.Set("X-CloudPan-Public-Proto", publicProto)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		// 插件静态 UI 不得覆盖核心安全响应头
		resp.Header.Del("X-Frame-Options")
		return nil
	}
	proxy.ServeHTTP(c.Writer, c.Request)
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
		row := gin.H{"entry": e, "installed": false, "installedVersion": "", "enabled": false, "status": appstore.PluginNotInstalled, "statusMessage": "", "updateAvailable": false, "installedVersions": []string{}}
		if it, ok := byID[e.ID]; ok {
			st, msg := appstore.Default.PluginStatus(e.ID)
			row["installed"] = true
			row["installedVersion"] = it.Version
			row["enabled"] = it.Enabled
			row["status"] = st
			row["statusMessage"] = msg
			row["installedVersions"] = it.Versions
			row["updateAvailable"] = appstore.CompareSemver(e.Version, it.Version) > 0
		}
		// 商业插件附带本站授权状态（未安装也展示，便于先激活后安装）
		if e.PriceCents > 0 {
			lic := sitelicense.Get(e.ID)
			info := gin.H{"status": "unlicensed", "required": true}
			if lic != nil {
				st := sitelicense.EffectiveStatus(*lic, time.Now())
				info["status"] = st
				info["domain"] = lic.Domain
				info["ip"] = lic.IP
				info["exp"] = lic.Exp
				info["graceUntil"] = lic.GraceUntil
				info["lastVerifiedAt"] = lic.LastVerifiedAt
				info["lastError"] = lic.LastError
			}
			row["license"] = info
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
	model.BumpAccessVersion()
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
	model.BumpAccessVersion()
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
	// 商业插件启用门禁：无有效授权不允许启用。
	if in.Enabled {
		if v, err := appstore.Default.GetInstalled(in.ID); err == nil && v.PriceCents > 0 && !sitelicense.PluginLicenseOK(in.ID) {
			dto.Fail(c, 403, "该插件需要有效授权，请先在应用中心激活授权码")
			return
		}
	}
	if err := appstore.Default.SetEnabled(in.ID, in.Enabled); err != nil {
		dto.Fail(c, 404, "应用未安装")
		return
	}
	model.BumpAccessVersion()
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
	model.BumpAccessVersion()
	middleware.Audit(c, "appstore_uninstall", id)
	dto.OK(c, gin.H{"appId": id, "uninstalled": true})
}

// AdminPluginConfigGet GET /api/admin/extensions/:id/config
func (h *AdminHandler) AdminPluginConfigGet(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	view, err := appstore.Default.GetPluginConfigView(c.Param("id"))
	if err != nil {
		dto.Fail(c, 404, "应用未安装")
		return
	}
	dto.OK(c, view)
}

// AdminPluginConfigTest POST /api/admin/extensions/:id/test
func (h *AdminHandler) AdminPluginConfigTest(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	var in struct {
		Values map[string]any `json:"values"`
		Config map[string]any `json:"config"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	vals := in.Values
	if vals == nil {
		vals = in.Config
	}
	res, err := appstore.Default.TestPluginConfig(c.Param("id"), vals)
	if err != nil {
		msg := err.Error()
		if res != nil {
			if m, ok := res["message"].(string); ok && m != "" {
				msg = m
			}
		}
		dto.Fail(c, 400, msg)
		return
	}
	dto.OK(c, res)
}

// AdminPluginConfigPut PUT /api/admin/extensions/:id/config
func (h *AdminHandler) AdminPluginConfigPut(c *gin.Context) {
	if !appStoreAvailable(c) {
		return
	}
	var in struct {
		Values        map[string]any `json:"values"`
		Config        map[string]any `json:"config"`
		SchemaVersion int            `json:"schemaVersion"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		dto.Fail(c, 400, "参数错误")
		return
	}
	vals := in.Values
	if vals == nil {
		vals = in.Config
	}
	view, err := appstore.Default.SavePluginConfig(c.Param("id"), vals)
	if err != nil {
		appstore.Default.UpdatePluginConfigFailure(c.Param("id"), err.Error())
		dto.Fail(c, 400, err.Error())
		return
	}
	middleware.Audit(c, "plugin_config_save", c.Param("id"))
	dto.OK(c, view)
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
