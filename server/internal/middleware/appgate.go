package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/appstore"
	"cloudpan/internal/authz"
	"cloudpan/internal/dto"
	"cloudpan/internal/model"
)

// UserOrNil 取当前登录用户；未登录/无 Auth 中间件（如公开分享链接）返回 nil
func UserOrNil(c *gin.Context) *model.User {
	if v, ok := c.Get("user"); ok && v != nil {
		if u, ok := v.(*model.User); ok {
			return u
		}
	}
	return nil
}

func pluginStatusMessage(st, msg string) string {
	switch st {
	case appstore.PluginNotInstalled:
		return "该应用尚未安装，请管理员在应用中心安装"
	case appstore.PluginNeedsConfig:
		return "该应用等待管理员在应用中心完成配置并测试连接"
	case appstore.PluginDisabled:
		return "该应用已被管理员停用"
	case appstore.PluginError:
		if msg != "" {
			return "应用启动失败：" + msg
		}
		return "应用启动失败"
	}
	return "当前账号无权使用此应用"
}

func pluginBlockMessage(pluginID string) string {
	if appstore.Default == nil {
		return "插件运行时未初始化"
	}
	st, msg := appstore.Default.PluginStatus(pluginID)
	return pluginStatusMessage(st, msg)
}

// appReadyStatus 实例级插件状态查询（独立成变量便于中间件单测注入）。
var appReadyStatus = func(pluginID string) (status, msg string, initialized bool) {
	if appstore.Default == nil {
		return "", "", false
	}
	st, m := appstore.Default.PluginStatus(pluginID)
	return st, m, true
}

// AppReadyGate 无登录态公开路由的实例级功能门控：只检查插件已安装/启用/配置就绪（或核心功能全局开关），
// 不校验用户身份。仅用于由签名 token / 分享 token 自授权的服务端回调与公开分享路由；
// 普通用户接口必须继续使用 AppGate 做登录用户的显式授权校验。
func AppReadyGate(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if pluginID, ok := appstore.FeaturePluginID(key); ok {
			st, msg, initialized := appReadyStatus(pluginID)
			if !initialized {
				c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 503, Msg: "插件运行时未初始化"})
				return
			}
			if st != appstore.PluginReady {
				c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 403, Msg: pluginStatusMessage(st, msg)})
				return
			}
			c.Next()
			return
		}
		if !model.AppEnabled(key) {
			c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 403, Msg: "该功能已被管理员停用"})
			return
		}
		c.Next()
	}
}

// AppGate 统一功能门控：插件按 appId 校验安装/就绪 + 用户组授权，核心按 core:<key> 校验全局开关 + 显式授权。
// 默认拒绝；每次请求实时读取权限（不使用旧的默认允许 AppPerms）。
func AppGate(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := UserOrNil(c)
		if pluginID, ok := appstore.FeaturePluginID(key); ok {
			if appstore.Default == nil {
				c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 503, Msg: "插件运行时未初始化"})
				return
			}
			if !authz.CanUseApp(u, pluginID) {
				c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 403, Msg: pluginBlockMessage(pluginID)})
				return
			}
			c.Next()
			return
		}
		if !authz.CanUseCore(u, key) {
			msg := "该功能已被管理员停用"
			if model.AppEnabled(key) && u != nil && u.Role != "admin" {
				msg = "你的账号无权使用此功能"
			}
			c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 403, Msg: msg})
			return
		}
		c.Next()
	}
}

// AppGateAny 任一 key 对当前用户放行即通过（如离线下载 = HTTP 或 BT 任一开启）
func AppGateAny(keys ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := UserOrNil(c)
		for _, k := range keys {
			if authz.CanLegacyFeature(u, k) {
				c.Next()
				return
			}
		}
		msg := "该功能已被管理员停用"
		for _, k := range keys {
			if model.AppEnabled(k) {
				msg = "你的账号无权使用此功能"
				break
			}
		}
		c.AbortWithStatusJSON(http.StatusOK, dto.R{Code: 403, Msg: msg})
	}
}
