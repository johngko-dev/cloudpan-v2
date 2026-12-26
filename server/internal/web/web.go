package web

import (
	"embed"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed all:dist
var distFS embed.FS

// Register 把前端构建产物挂到根路径（SPA fallback 到 index.html）
func Register(r *gin.Engine) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		// 静默返回会让整个站点变成"API 正常但页面 404"的诡异状态，必须留痕
		log.Printf("[CloudPan] 前端静态资源挂载失败（dist 子目录不可用）: %v", err)
		return
	}
	httpFS := http.FS(sub)

	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if len(p) >= 4 && (p[:4] == "/api" || p[:4] == "/dav") {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "接口不存在"})
			return
		}
		if isPrivatePath(p) || isOfficialOnlyPath(p) {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "资源不存在"})
			return
		}
		name := trimSlash(p)
		// 目录路径（以 / 结尾）优先提供目录内的 index.html（如 /vendor/drawio/），
		// 对齐 http.FileServer 的目录索引行为；否则回退 SPA 兜底
		if strings.HasSuffix(name, "/") {
			if _, err := sub.Open(name + "index.html"); err == nil {
				serveAsset(c, sub, name+"index.html")
				return
			}
		}
		if _, err := sub.Open(name); err == nil {
			serveAsset(c, sub, name)
			return
		}
		index(c, httpFS)
	})
}

// isOfficialOnlyPath：官方下载中心与应用商店静态托管只属于母程序；
// 公开免费版未注册对应路由时直接 404，不能兜底成 SPA 页面（避免误以为公开版也提供官方下载站/商店托管）。
func isOfficialOnlyPath(p string) bool {
	lp := strings.ToLower(p)
	for _, pre := range []string{"/downloads", "/appstore/v1"} {
		if lp == pre || strings.HasPrefix(lp, pre+"/") {
			return true
		}
	}
	return false
}

// isPrivatePath 阻止通过 SPA fallback 探测私有目录（插件源码/发布产物/签名私钥/Git）。
func isPrivatePath(p string) bool {
	lp := strings.ToLower(p)
	for _, pre := range []string{"/private", "/.git", "/server", "/env.local", "/cloudpan-extensions", "/cloudpan-release", "/cloudpan-appstore"} {
		if lp == pre || strings.HasPrefix(lp, pre+"/") {
			return true
		}
	}
	return false
}

// setCacheHeaders 静态资源缓存策略：
//   - /assets/*：Vite 内容哈希文件名，构建即换名，可一年 immutable（老 hash 永不再变，
//     升级后 index.html 无缓存会指向新 hash，浏览器自然拿新文件）；
//   - 其余静态目录（fonts/vendor/icons/wallpapers/excalidraw-assets/webapps）：文件名稳定不带
//     哈希，给 1 天 max-age + 继续走 Last-Modified 协商，兼顾速度与新内容可达性。
func setCacheHeaders(c *gin.Context, name string) {
	if strings.HasPrefix(name, "assets/") {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	// PWA manifest 每次协商校验：移除 window-controls-overlay 后，已安装桌面应用下次启动能尽快切换到标准 standalone 窗口。
	if name == "manifest.json" {
		c.Header("Cache-Control", "no-cache")
		return
	}
	switch {
	case strings.HasPrefix(name, "fonts/"), strings.HasPrefix(name, "vendor/"),
		strings.HasPrefix(name, "icons/"), strings.HasPrefix(name, "wallpapers/"),
		strings.HasPrefix(name, "excalidraw-assets/"), strings.HasPrefix(name, "webapps/"):
		c.Header("Cache-Control", "public, max-age=86400")
	}
}

func serveAsset(c *gin.Context, sub fs.FS, name string) {
	f, err := sub.Open(name)
	if err != nil {
		index(c, http.FS(sub))
		return
	}
	defer f.Close()
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		c.String(http.StatusInternalServerError, "资源不可读")
		return
	}
	setCacheHeaders(c, name)
	if st, err := f.Stat(); err == nil {
		http.ServeContent(c.Writer, c.Request, st.Name(), st.ModTime(), rs)
		return
	}
	_, _ = io.Copy(c.Writer, rs)
}

func trimSlash(p string) string {
	if p == "/" {
		return "index.html"
	}
	return p[1:]
}

func index(c *gin.Context, httpFS http.FileSystem) {
	f, err := httpFS.Open("index.html")
	if err != nil {
		c.String(http.StatusNotFound, "前端资源未构建，请先执行 web 构建")
		return
	}
	defer f.Close()
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		c.String(http.StatusInternalServerError, "前端资源不可读")
		return
	}
	if st, err := f.Stat(); err == nil {
		c.Header("Content-Type", "text/html; charset=utf-8")
		// index.html 不缓存：前端构建产物 hash 文件名会变化，避免升级后浏览器拿旧入口
		c.Header("Cache-Control", "no-cache")
		http.ServeContent(c.Writer, c.Request, "index.html", st.ModTime(), rs)
		return
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	_, _ = io.Copy(c.Writer, rs)
}
