package handler

import (
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// inlineSafeMIMEs 只允许这些非可执行文件类型以 inline（内联预览）方式返回。
// 关键原则：绝不回退到 http.ServeContent 的 MIME 嗅探，未列出的类型一律
// application/octet-stream + Content-Disposition: attachment。
// 这样无扩展名文件、.xht、.xhtml、.xml、.mhtml、.svgz 等都无法在站点同源下被当 HTML 渲染执行。
var inlineSafeMIMEs = map[string]string{
	// 栅格图片（SVG 单独处理：保持 image/svg+xml 以支持 <img> 预览，但强制 attachment）
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif",
	"webp": "image/webp", "bmp": "image/bmp", "ico": "image/x-icon",
	"avif": "image/avif", "heic": "image/heic", "heif": "image/heif",
	// 音频
	"mp3": "audio/mpeg", "wav": "audio/wav", "ogg": "audio/ogg", "oga": "audio/ogg",
	"opus": "audio/opus", "flac": "audio/flac", "m4a": "audio/mp4", "aac": "audio/aac",
	// 视频
	"mp4": "video/mp4", "m4v": "video/mp4", "webm": "video/webm", "mov": "video/quicktime",
	"ogv": "video/ogg", "mkv": "video/x-matroska", "avi": "video/x-msvideo",
	// 文档与纯文本
	"pdf": "application/pdf",
	"txt": "text/plain; charset=utf-8", "log": "text/plain; charset=utf-8",
	"md": "text/plain; charset=utf-8", "markdown": "text/plain; charset=utf-8",
	"csv": "text/plain; charset=utf-8", "tsv": "text/plain; charset=utf-8",
	"json": "application/json; charset=utf-8",
	"srt":  "text/plain; charset=utf-8", "vtt": "text/vtt; charset=utf-8",
	"lrc": "text/plain; charset=utf-8", "ass": "text/plain; charset=utf-8",
	"ini": "text/plain; charset=utf-8", "cfg": "text/plain; charset=utf-8",
	"conf": "text/plain; charset=utf-8", "yaml": "text/plain; charset=utf-8",
	"yml": "text/plain; charset=utf-8", "toml": "text/plain; charset=utf-8",
	"go": "text/plain; charset=utf-8", "js": "text/plain; charset=utf-8", "ts": "text/plain; charset=utf-8",
	"css": "text/plain; charset=utf-8", "py": "text/plain; charset=utf-8", "java": "text/plain; charset=utf-8",
	"c": "text/plain; charset=utf-8", "h": "text/plain; charset=utf-8", "cpp": "text/plain; charset=utf-8",
	"sh": "text/plain; charset=utf-8", "sql": "text/plain; charset=utf-8",
}

// activeContentExts 会被浏览器当作可执行文档（HTML/XHTML/SVG/XML/MHTML 等）的扩展名；
// 无论直接访问还是 Office 文件端点，都必须强制下载且使用 application/octet-stream。
var activeContentExts = map[string]bool{
	"html": true, "htm": true, "xhtml": true, "xht": true, "shtml": true, "shtm": true,
	"svg": true, "svgz": true, "xml": true, "xslt": true, "xsl": true, "mhtml": true, "mht": true,
	"hta": true, "swf": true,
}

// safeServeType 返回安全的 Content-Type 与 Content-Disposition。
// forceAttachment 为真或扩展名不在白名单时一律 attachment + octet-stream。
func safeServeType(name string, forceAttachment bool) (contentType, disposition string) {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if forceAttachment {
		return "application/octet-stream", "attachment"
	}
	if m, ok := inlineSafeMIMEs[ext]; ok {
		return m, "inline"
	}
	if ext == "svg" {
		// 保持 image/svg+xml 让 <img>/图片查看器可渲染，但顶层导航会按 attachment 下载，
		// 不把 SVG 当作同源文档执行脚本。
		return "image/svg+xml", "attachment"
	}
	return "application/octet-stream", "attachment"
}

// dispositionOf 保留给只需要处置头的调用方/测试；实际响应请用 serveSafeContent。
func dispositionOf(name string) string {
	_, disp := safeServeType(name, false)
	return disp
}

// serveSafeContent 统一安全地输出可预览/下载内容：显式锁定 Content-Type，禁止 MIME 嗅探。
func serveSafeContent(c *gin.Context, name string, mod time.Time, rc io.ReadSeeker, forceAttachment bool) {
	ctype, disp := safeServeType(name, forceAttachment)
	c.Header("Content-Type", ctype)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, disp, urlEscape(name)))
	http.ServeContent(c.Writer, c.Request, name, mod, rc)
}
