// Package apps 定义系统功能应用清单（应用中心）。
// 新增功能 = 在此登记 + 在路由处挂 middleware.AppGate(key)。
package apps

// Def 一个可启停的系统功能
type Def struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	Icon           string `json:"icon"` // 前端 AppIcon 名称
	Desc           string `json:"desc"`
	Version        string `json:"version"`
	DefaultEnabled bool   `json:"-"`
}

// Manifest 内置系统功能清单
var Manifest = []Def{
	{Key: "app_center", Name: "应用中心", Icon: "grid", Desc: "功能应用管理与启停", Version: "1.0", DefaultEnabled: true},
	{Key: "offline_http", Name: "离线下载", Icon: "download", Desc: "HTTP/HTTPS 链接服务端代下载", Version: "1.0", DefaultEnabled: true},
	{Key: "bt", Name: "BT / 磁力", Icon: "cloud", Desc: "BT 种子与磁力链接离线下载", Version: "1.0", DefaultEnabled: true},
	{Key: "webdav", Name: "WebDAV", Icon: "drive", Desc: "挂载到 Windows 资源管理器", Version: "1.0", DefaultEnabled: true},
	{Key: "office", Name: "在线 Office", Icon: "office", Desc: "ONLYOFFICE 文档在线编辑", Version: "1.0", DefaultEnabled: true},
	{Key: "archive_view", Name: "压缩包浏览器", Icon: "archive", Desc: "zip/7z/tar 族在线浏览与解压（支持密码/GBK）", Version: "1.0", DefaultEnabled: true},
	{Key: "mindmap", Name: "思维导图", Icon: "mindmap", Desc: ".smm 思维导图在线编辑（simple-mind-map）", Version: "1.0", DefaultEnabled: true},
	{Key: "whiteboard", Name: "白板", Icon: "whiteboard", Desc: ".excalidraw 协作白板在线编辑", Version: "1.0", DefaultEnabled: true},
	{Key: "flowchart", Name: "流程图", Icon: "flowchart", Desc: ".drawio 流程图 / UML 在线编辑", Version: "1.0", DefaultEnabled: true},
	{Key: "image_editor", Name: "图片编辑器", Icon: "imageedit", Desc: "TOAST UI 图片编辑器（v9os 商店移植）：画笔/橡皮/蒙版/裁剪/滤镜/文字标注，PNG 保存到云盘", Version: "2.0", DefaultEnabled: true},
	{Key: "pdf_reader", Name: "PDF 阅读器", Icon: "pdfreader", Desc: "pdf.js PDF 阅读器（v9os 商店移植）：缩略图/大纲/查找/标注/演示模式", Version: "2.0", DefaultEnabled: true},
	{Key: "pdf_toolbox", Name: "PDF 工具箱", Icon: "pdfreader", Desc: "云端 PDF 处理（pdfcpu）：页数信息、多文件合并、按页拆分", Version: "1.0", DefaultEnabled: true},
	{Key: "thumbnail", Name: "图片缩略图", Icon: "image", Desc: "服务端生成图片缩略图缓存", Version: "1.0", DefaultEnabled: true},
	{Key: "version", Name: "版本管理", Icon: "refresh", Desc: "文件覆盖时保留历史版本", Version: "1.0", DefaultEnabled: true},
	{Key: "notify", Name: "站内通知", Icon: "bell", Desc: "任务与配额事件通知中心", Version: "1.0", DefaultEnabled: true},
	{Key: "global_search", Name: "全局搜索", Icon: "search", Desc: "跨所有存储盘搜索文件", Version: "1.0", DefaultEnabled: true},
	{Key: "storage_analysis", Name: "存储分析", Icon: "tasks", Desc: "按类型/目录/大文件分析空间占用，并列出同内容多副本", Version: "1.0", DefaultEnabled: true},
	{Key: "share", Name: "公开分享", Icon: "link", Desc: "生成外链分享（密码/有效期/次数）", Version: "1.0", DefaultEnabled: true},
	{Key: "usershare", Name: "内部共享", Icon: "share", Desc: "用户之间共享目录（只读/读写）", Version: "1.0", DefaultEnabled: true},
	{Key: "browser", Name: "内置浏览器", Icon: "browser", Desc: "桌面内置浏览器（服务端代理访问网站）", Version: "1.0", DefaultEnabled: true},
	{Key: "system_monitor", Name: "系统监控", Icon: "admin", Desc: "CPU/内存/磁盘/网络实时监控", Version: "1.0", DefaultEnabled: true},
	{Key: "terminal", Name: "终端", Icon: "terminal", Desc: "本地真实终端与远程 SSH 终端（含 SFTP 文件管理）", Version: "2.0", DefaultEnabled: false},
	{Key: "speedtest", Name: "网络测速", Icon: "speedtest", Desc: "内置网络速度测试", Version: "1.0", DefaultEnabled: true},
	// v9os 商店移植 webapps：自包含静态应用（/webapps/<code>/，容器 WebAppHost），无独立后端接口
	{Key: "music_player", Name: "音乐播放器", Icon: "media", Desc: "支持歌词的音乐播放器（移植自 v9os 商店）", Version: "1.0", DefaultEnabled: true},
	{Key: "picasa", Name: "Picasa 图片预览", Icon: "image", Desc: "相框式图片预览（移植自 v9os 商店）", Version: "1.0", DefaultEnabled: true},
	// 批次 2 移植
	{Key: "epub_reader", Name: "Epub 电子书阅读器", Icon: "book", Desc: "EPUB 电子书在线阅读（移植自 v9os 商店，epub.js 全本地解析）", Version: "1.0", DefaultEnabled: true},
	{Key: "code_editor", Name: "多功能编辑器", Icon: "code", Desc: "文本/代码/配置多标签编辑（移植自 v9os 商店，Ace 引擎，Ctrl-S 存回云盘）", Version: "1.0", DefaultEnabled: true},
	{Key: "svg_editor", Name: "SVG 编辑器", Icon: "vector", Desc: "SVG 矢量图在线编辑（移植自 v9os 商店 Method Draw，可存回云盘）", Version: "1.0", DefaultEnabled: true},
	{Key: "eml_viewer", Name: "EML 查看器", Icon: "mail", Desc: "EML/MHT 邮件文件查看（正文 DOMPurify 消毒，移植自 v9os 商店）", Version: "1.0", DefaultEnabled: true},
	// 批次 3 移植：在线PS。birdpaper（小鸟壁纸）已下线：与壁纸中心功能重复
	// 且依赖第三方公开 API（system_apps 旧行由部署方清理，见 docs 变更记录）
	{Key: "photopea", Name: "在线PS", Icon: "ps", Desc: "Photoshop 级图片/PSD 编辑（photopea 完整内置，可存回云盘）", Version: "1.0", DefaultEnabled: true},
	{Key: "cad_viewer", Name: "CAD 看图", Icon: "cad", Desc: "DXF/DWG 图纸在线看图（mlightcad/cad-simple-viewer 内置，纯浏览器端离线渲染，DWG 走 LibreDWG wasm）", Version: "1.0", DefaultEnabled: true},
	// 2026-12-22 补录：以下 6 键在 router.go 一直挂门控但从未入清单——AppEnabled 对
	// 未知 key 默认放行，导致它们永远无法在应用中心关闭（静默失效的门控）。
	// DefaultEnabled:true 保持现行为不变，此后管理端可单独停用。
	// 构建期 check-app-registry.mjs 三方对账（APPS↔LOADERS、AppGate↔manifest、feature↔manifest）防再漂移。
	{Key: "totp", Name: "两步验证", Icon: "admin", Desc: "TOTP 动态口令二次登录验证", Version: "1.0", DefaultEnabled: true},
	{Key: "push", Name: "浏览器推送", Icon: "bell", Desc: "系统级推送通知订阅（Web Push，站内通知的补充通道）", Version: "1.0", DefaultEnabled: true},
	{Key: "preview", Name: "预览边车", Icon: "image", Desc: "客户端生成的视频缩略图轴/音频波形预览数据上传（加速媒体预览）", Version: "1.0", DefaultEnabled: true},
	{Key: "ocr", Name: "图片文字识别", Icon: "search", Desc: "浏览器端 OCR 识别结果上传，图片内容可全文搜索", Version: "1.0", DefaultEnabled: true},
	{Key: "clip", Name: "网页剪辑", Icon: "link", Desc: "采集网页内容与截图快照存入云盘（服务端受控抓取）", Version: "1.0", DefaultEnabled: true},
	{Key: "webhook", Name: "事件 Webhook", Icon: "cloud", Desc: "文件/任务事件推送到外部服务（用户级钩子）", Version: "1.0", DefaultEnabled: true},
}

// Find 按 key 查清单
func Find(key string) *Def {
	for i := range Manifest {
		if Manifest[i].Key == key {
			return &Manifest[i]
		}
	}
	return nil
}
