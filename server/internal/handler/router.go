package handler

import (
	"github.com/gin-gonic/gin"

	"cloudpan/internal/config"
	"cloudpan/internal/middleware"
	"cloudpan/internal/motherext"
)

// Setup 装配全部路由
func Setup(r *gin.Engine, cfg *config.Config, site *SiteHandler) {
	api := r.Group("/api")
	// 沙箱插件（opaque-origin iframe）以 Bearer 应用会话调用 API，需要无凭据 CORS 放行。
	// 允许 Authorization 头且不启用 Allow-Credentials；登录 Cookie 不参与鉴权。
	api.Use(func(c *gin.Context) {
		if origin := c.GetHeader("Origin"); origin != "" {
			c.Header("Access-Control-Allow-Origin", "*")
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			if c.Request.Method == "OPTIONS" {
				c.AbortWithStatus(204)
				return
			}
		}
		c.Next()
	})

	// 公开
	// 兜底匹配 OPTIONS，让 /api 组中间件为沙箱 XHR 预检返回 204 与 CORS 头（Gin 默认 404 不经过组中间件）
	api.OPTIONS("/*path", func(c *gin.Context) { c.AbortWithStatus(204) })
	api.GET("/site/public", site.PublicInfo)
	auth := &AuthHandler{Secret: cfg.Secret}
	// 登录/注册按来源 IP 限速，防密码暴破与批量注册
	loginLimiter := middleware.NewIPRateLimiter(10, 5) // 10 次/分钟，突发 5
	regLimiter := middleware.NewIPRateLimiter(5, 2)    // 5 次/小时，突发 2
	// 游客登录是匿名默认入口，限流比账号登录宽松但仍防爆刷
	guestLimiter := middleware.NewIPRateLimiter(30, 10) // 30 次/分钟，突发 10
	// 刷新令牌续期：401 静默续期入口，独立限流防刷
	refreshLimiter := middleware.NewIPRateLimiter(30, 10) // 30 次/分钟，突发 10
	api.POST("/auth/login", middleware.RateLimit(loginLimiter), auth.Login)
	api.POST("/auth/register", middleware.RateLimit(regLimiter), auth.Register)
	api.POST("/auth/register/send-code", auth.RegisterSendCode)
	api.POST("/auth/guest", middleware.RateLimit(guestLimiter), auth.GuestLogin)
	api.POST("/auth/refresh", middleware.RateLimit(refreshLimiter), auth.Refresh)
	// 应用商店包静态资源：凭 URL 中的 cpa_ 短时会话（不是登录 JWT）鉴权并映射到对应版本目录，
	// 供 opaque-origin 沙箱 iframe 加载脚本/样式/字体；不挂普通 Auth 中间件。
	api.GET("/appstore/content/:sid/*file", site.AppStoreContent)
	api.HEAD("/appstore/content/:sid/*file", site.AppStoreContent)
	// 插件受控导出等本地接口（如云幕剪辑转码）：仍以 cpa_ 短时会话鉴权并由插件自行校验方法/大小。
	api.POST("/appstore/content/:sid/*file", site.AppStoreContent)
	api.DELETE("/appstore/content/:sid/*file", site.AppStoreContent)
	// 服务端登出（吊销刷新令牌）。只挂 Auth 不挂 GuestReadOnly：游客也要能登出，
	// 且登出不属于 GuestReadOnly 白名单管的"账号状态变更"类写操作
	api.POST("/auth/logout", middleware.Auth(cfg.Secret), auth.Logout)
	push := &PushHandler{}

	// 公开分享（受「公开分享」功能门控）
	sh := &ShareHandler{Site: site, Secret: cfg.Secret}
	// 分享提取码验证按 IP 限速：带密码的分享链接可被暴力试码
	verifyLimiter := middleware.NewIPRateLimiter(20, 8) // 20 次/分钟，突发 8
	sg := api.Group("/s/:token", middleware.AppGate("share"))
	{
		sg.GET("/info", sh.Info)
		sg.POST("/verify", middleware.RateLimit(verifyLimiter), sh.Verify)
		sg.GET("/list", sh.List)
		sg.GET("/download", sh.Download)
		sg.GET("/raw", sh.Raw)
		// 文件收集分享（CollectOnly）匿名上传三件套：init/complete 按 IP 限速防滥用；
		// chunk 数据面只挡异常刷量（宽松限流：4MB 分片下 ≈12GB/分钟，远高于真实客户端），
		// 字节总量另有 init 会话配额预检 + 单文件 2GB 上限 + 每分享活跃会话上限兜底；
		// 内容按会话归属 + st 校验
		collectLimiter := middleware.NewIPRateLimiter(30, 10) // 30 次/分钟，突发 10
		chunkLimiter := middleware.NewIPRateLimiter(3000, 60) // 3000 次/分钟，突发 60
		sg.POST("/upload/init", middleware.RateLimit(collectLimiter), sh.CollectInit)
		sg.PUT("/upload/chunk/:sid/:idx", middleware.RateLimit(chunkLimiter), sh.CollectChunk)
		sg.POST("/upload/complete", middleware.RateLimit(collectLimiter), sh.CollectComplete)
	}

	// 公开分享链接的在线 Office 编辑器配置（匿名，Cloudreve 分享模式：任何人打开分享链接可进 ONLYOFFICE 编辑器）。
	// 双重功能门控（share+office 均启用才放行，防止单开关被绕）；独立限流防爆刷签发。
	// 注意：匿名请求没有登录用户，Office 侧只能用 AppReadyGate 校验插件实例级就绪，不能用要求用户授权的 AppGate。
	officePubLimiter := middleware.NewIPRateLimiter(30, 10) // 30 次/分钟，突发 10
	officePub := &OfficeHandler{Site: site, Secret: cfg.Secret}
	api.GET("/s/:token/office",
		middleware.AppGate("share"), middleware.AppReadyGate("office"),
		middleware.RateLimit(officePubLimiter),
		officePub.ConfigShare)
	// 分享链接的「正在编辑」协作状态（匿名，与编辑器配置同门控同限流）
	api.GET("/s/:token/office/status",
		middleware.AppGate("share"), middleware.AppReadyGate("office"),
		middleware.RateLimit(officePubLimiter),
		officePub.StatusShare)

	// 需登录（GuestReadOnly：游客共享账号只读兜底，见 middleware/guest.go）
	ug := api.Group("", middleware.Auth(cfg.Secret), middleware.GuestReadOnly())
	ug.Use(enforceTotpWrite, middleware.OperationLog()) // A3：站点开启强制 2FA 后，未绑定用户的写操作 428
	{
		ug.GET("/auth/me", auth.Me)
		ug.GET("/audit/mine", auth.MyLogs)                // 只读：本人操作记录（按 user_id 严格过滤）
		ug.POST("/operations/event", auth.OperationEvent) // 前端 UI 动作上报（打开/剪切板/应用启动/插件保存导出）
		ug.PUT("/users/me", auth.UpdateMe)
		ug.PUT("/users/me/password", auth.ChangePassword)
		ug.PUT("/users/me/webdav-password", auth.SetWebdavPassword)

		// A3 两步验证（TOTP + 恢复码）自助管理；绑定/解绑需验证码在场
		ug.GET("/me/totp", auth.TotpStatus)
		ug.POST("/me/totp/setup", middleware.AppGate("totp"), auth.TotpSetup)
		ug.GET("/me/totp/qrcode", auth.TotpQrcode)
		ug.POST("/me/totp/enable", middleware.AppGate("totp"), auth.TotpEnable)
		ug.POST("/me/totp/disable", middleware.AppGate("totp"), auth.TotpDisable)
		ug.POST("/me/totp/recovery-regen", middleware.AppGate("totp"), auth.TotpRegen)

		// 邮箱绑定与邮箱验证码二次认证（写操作复用「两步验证」功能门控；游客由 GuestReadOnly 拦截）
		ug.GET("/me/email", auth.EmailStatus)
		ug.POST("/me/email/send-code", middleware.AppGate("totp"), auth.EmailSendBindCode)
		ug.POST("/me/email/verify", middleware.AppGate("totp"), auth.EmailVerifyBind)
		ug.POST("/me/email-2fa/enable", middleware.AppGate("totp"), auth.Email2FAEnable)
		ug.POST("/me/email-2fa/disable", middleware.AppGate("totp"), middleware.RateLimit(emailActionLimiter), auth.Email2FADisable)

		// C1 S3 网关每用户凭据自助管理（写操作挂 AppGate）
		ug.GET("/me/s3", site.S3Status)
		ug.POST("/me/s3/create", middleware.AppGate("s3"), site.S3Create)
		ug.POST("/me/s3/reset", middleware.AppGate("s3"), site.S3Reset)
		ug.POST("/me/s3/delete", middleware.AppGate("s3"), site.S3Delete)

		ug.GET("/policies", site.Policies)
		// 统一有效权限：桌面/手机/应用中心/文件关联/插件显隐共用；后端各入口仍独立强校验。
		ug.GET("/access/me", site.AccessMe)
		ug.POST("/me/apps/deny", site.SetMyAppDenied)

		ug.GET("/fs/list", site.List)
		ug.POST("/fs/mkdir", site.Mkdir)
		ug.POST("/fs/rename", site.Rename)
		ug.POST("/fs/move", site.Move)
		ug.POST("/fs/copy", site.Copy)
		ug.POST("/fs/cross-copy", site.CrossCopy)
		ug.POST("/fs/cross-move", site.CrossMove)
		ug.POST("/fs/jobs", site.CreateFsJob)
		ug.GET("/fs/jobs", site.ListFsJobs)
		ug.GET("/fs/jobs/:id", site.GetFsJob)
		ug.POST("/fs/jobs/:id/cancel", site.CancelFsJob)
		ug.POST("/fs/delete", site.Delete)
		ug.GET("/fs/text", site.ReadText)
		ug.POST("/fs/text", site.WriteText)
		ug.GET("/fs/search", site.Search)
		ug.GET("/fs/global-search", middleware.AppGate("global_search"), site.GlobalSearch)
		ug.GET("/fs/properties", site.Properties)
		// C3 照片时间流：目录内照片 EXIF 拍摄时间（带缓存）
		ug.GET("/fs/photo-times", site.PhotoTimes)
		// B9 Web Push 订阅管理（写挂 AppGate；游客 GuestReadOnly 已被挡）
		ug.GET("/push/vapid", push.VapidPublicKey)
		ug.PUT("/push/subscribe", middleware.AppGate("push"), push.Subscribe)
		ug.DELETE("/push/subscribe", middleware.AppGate("push"), push.Unsubscribe)
		ug.GET("/push/subs", push.Mine)
		// 存储分析（只读；受「存储分析」功能门控，游客由 default-deny 的写白名单之外不受限，故读门控按功能可用性）
		ug.GET("/fs/analysis", middleware.AppGateAny("storage_analysis"), site.StorageAnalysis)
		ug.GET("/fs/raw", site.Raw)
		ug.GET("/fs/transcode", site.Transcode)
		// 外部壁纸同源代理（SSRF 段检查 + 20MB 上限，见 handler/wallpaper.go）
		ug.GET("/fs/wallpaper", site.Wallpaper)
		ug.GET("/fs/download", site.Download)
		ug.POST("/fs/archive", site.Archive)
		// B7 媒体预览边车回填（浏览器端上传后生成：视频 sprite / 音频波形）
		ug.POST("/fs/preview", middleware.AppGate("preview"), site.PreviewUpload)
		// C2 图片 OCR 结果入库（识别在浏览器端 tesseract.js 完成，这里只接收文本进全文索引）
		ug.POST("/fs/ocr", middleware.AppGate("ocr"), site.SaveOcr)
		// C4 网页剪藏（服务端代抓 + 正文抽取 + 可选快照；SSRF 防护同离线下载）
		ug.POST("/clip", middleware.AppGate("clip"), site.Clip)
		// 压缩包在线浏览（受「压缩包浏览器」功能门控）
		ug.GET("/fs/archive/list", middleware.AppGate("archive_view"), site.ArchiveList)
		ug.GET("/fs/archive/raw", middleware.AppGate("archive_view"), site.ArchiveRaw)

		// 文件版本管理（受「版本管理」功能门控）
		ug.GET("/fileversions", middleware.AppGate("version"), site.FileVersions)
		ug.GET("/fileversions/download", middleware.AppGate("version"), site.FileVersionDownload)
		ug.POST("/fileversions/restore", middleware.AppGate("version"), site.FileVersionRestore)

		up := &UploadHandler{Site: site}
		ug.POST("/upload/init", up.Init)
		ug.PUT("/upload/chunk/:sid/:idx", up.Chunk)
		ug.POST("/upload/complete", up.Complete)
		ug.DELETE("/upload/:sid", up.Abort)
		ug.GET("/upload/:sid/status", up.Status)

		ug.GET("/recycle", site.RecycleList)
		ug.POST("/recycle/restore", site.RecycleRestore)
		ug.POST("/recycle/purge", site.RecyclePurge)

		ug.GET("/stars", site.StarList)
		ug.POST("/stars", site.StarAdd)
		ug.DELETE("/stars", site.StarRemove)

		// 重复文件清理（存储分析「同内容多副本」的行动入口；仅本地盘）
		ug.POST("/fs/dup-purge", site.DupPurge)

		// PDF 工具箱（pdfcpu 云端处理；写接口按规范挂应用门）
		ug.GET("/fs/pdf/info", site.PdfInfo)
		ug.POST("/fs/pdf/merge", middleware.AppGate("pdf_toolbox"), site.PdfMerge)
		ug.POST("/fs/pdf/split", middleware.AppGate("pdf_toolbox"), site.PdfSplit)
		ug.POST("/fs/pdf/rotate", middleware.AppGate("pdf_toolbox"), site.PdfRotate)
		ug.POST("/fs/pdf/extract-pages", middleware.AppGate("pdf_toolbox"), site.PdfExtractPages)
		ug.POST("/fs/pdf/delete-pages", middleware.AppGate("pdf_toolbox"), site.PdfDeletePages)
		ug.POST("/fs/pdf/compress", middleware.AppGate("pdf_toolbox"), site.PdfCompress)
		ug.POST("/fs/pdf/encrypt", middleware.AppGate("pdf_toolbox"), site.PdfEncrypt)
		ug.POST("/fs/pdf/decrypt", middleware.AppGate("pdf_toolbox"), site.PdfDecrypt)
		ug.POST("/fs/pdf/watermark", middleware.AppGate("pdf_toolbox"), site.PdfWatermark)
		ug.POST("/fs/pdf/images-to-pdf", middleware.AppGate("pdf_toolbox"), site.PdfImagesToPDF)

		// 用户标签体系（账号级元数据，与收藏同级；游客写路由由 guest 白名单 default-deny 挡住）
		ug.GET("/tags", site.TagList)
		ug.POST("/tags", site.TagCreate)
		ug.PUT("/tags/:id", site.TagUpdate)
		ug.DELETE("/tags/:id", site.TagDelete)
		ug.GET("/tags/:id/objects", site.TagObjects)
		ug.POST("/tags/set", site.TagSet)
		ug.GET("/fs/path-tags", site.PathTags)

		// 最近打开（跨盘聚合，资源管理器侧栏「最近使用」视图的数据源）
		ug.GET("/recent", site.RecentList)
		ug.POST("/recent", site.RecentRecord)

		// API 令牌（可撤销第三方凭据，见 handler/tokens.go；创建/撤销游客不可用）
		tk := &TokenHandler{}
		ug.GET("/tokens", tk.List)
		ug.POST("/tokens", tk.Create)
		ug.DELETE("/tokens/:id", tk.Delete)

		// 用户设置 KV（播放列表/观看进度等）
		ug.GET("/settings", site.UserSettingsGet)
		ug.PUT("/settings", site.UserSettingsSet)

		// 网络测速（内置应用，界面仿 LibreSpeed；download 随机数据 no-store，upload 丢弃）
		// 受「网络测速」功能门控：游客（访客组）无权限，API 403 且桌面/应用中心入口隐藏
		st := &SpeedTestHandler{}
		ug.GET("/speedtest/ping", middleware.AppGate("speedtest"), st.Ping)
		ug.GET("/speedtest/download", middleware.AppGate("speedtest"), st.Download)
		ug.POST("/speedtest/upload", middleware.AppGate("speedtest"), st.Upload)

		// 天气 IP 定位（桌面天气卡「自动(IP)」模式数据源）：离线库零外呼、只回显调用者
		// 自己的定位，不属功能门控应用，游客可用；前端 30min TTL 缓存，每页至多一次调用
		wx := &WeatherHandler{}
		wxLocateLimiter := middleware.NewIPRateLimiter(30, 10) // 30 次/分钟，突发 10
		ug.GET("/weather/locate", middleware.RateLimit(wxLocateLimiter), wx.Locate)

		ug.GET("/shares", middleware.AppGate("share"), sh.Mine)
		ug.POST("/shares", middleware.AppGate("share"), sh.Create)
		// B16 文件事件 Webhook（用户级管理；全局钩子仅管理员）
		wh := &WebhookHandler{}
		ug.GET("/webhooks", middleware.AppGate("webhook"), wh.List)
		ug.POST("/webhooks", middleware.AppGate("webhook"), wh.Create)
		ug.PUT("/webhooks", middleware.AppGate("webhook"), wh.Update)
		ug.DELETE("/webhooks", middleware.AppGate("webhook"), wh.Delete)
		ug.GET("/webhooks/events", middleware.AppGate("webhook"), wh.ListEvents)
		ug.POST("/webhooks/test", middleware.AppGate("webhook"), wh.TestFire)
		ug.GET("/webhooks/deliveries", middleware.AppGate("webhook"), wh.RecentDeliveries)
		ug.DELETE("/shares/:id", middleware.AppGate("share"), sh.Cancel)
		// 端到端加密分享：属主上传本地加密后的密文（body = 密文字节流）
		ug.POST("/shares/:id/encrypt-file", middleware.AppGate("share"), sh.EncryptFile)
		// 转存：公开分享内容一键保存到自己账号（登录态）
		ug.POST("/s/:token/save", middleware.AppGate("share"), sh.SaveToDrive)

		// ONLYOFFICE（受「在线 Office」功能门控）
		office := &OfficeHandler{Site: site}
		ug.GET("/office/config", middleware.AppGate("office"), office.Config)
		// 实时协作「正在编辑」状态：编辑器心跳 + 文件列表批量只读查询
		ug.GET("/office/status", middleware.AppGate("office"), office.Status)
		ug.POST("/office/status-batch", middleware.AppGate("office"), office.StatusBatch)
		ug.POST("/office/forcesave", middleware.AppGate("office"), office.ForceSave)
		ug.GET("/office/servers", middleware.AppGate("office"), office.OfficeServers)
		ug.GET("/office/callback-status", middleware.AppGate("office"), office.OfficeCallbackStatus)

		// 云盘授权（管理员专属：涉及云盘凭据绑定/token 交换，普通用户无权限操作存储策略）
		ca := &CloudAuth{Site: site}
		ug.GET("/cloud/auth-url", middleware.AdminOnly(), ca.AuthURL)
		ug.POST("/cloud/exchange", middleware.AdminOnly(), ca.Exchange)
		ug.GET("/cloud/status", middleware.AdminOnly(), ca.Status)
		ug.GET("/cloud/auth-status", middleware.AdminOnly(), ca.AuthStatus)

		// 离线下载（HTTP 或 BT 任一启用即放行）
		off := &OfflineHandler{}
		ug.POST("/offline", middleware.AppGateAny("offline_http", "bt"), off.Create)
		ug.GET("/offline", middleware.AppGateAny("offline_http", "bt"), off.List)
		ug.DELETE("/offline/:id", middleware.AppGateAny("offline_http", "bt"), off.Cancel)
		// 任务中心统一轮询（仅本人、用户任务类型白名单）与统一取消（仅本人可取消类型）
		ug.GET("/tasks", middleware.AppGate("tasks"), off.TaskList)
		ug.DELETE("/tasks/:id", middleware.AppGate("tasks"), off.TaskCancel)

		// 站内通知（每用户隔离，受「站内通知」功能门控）
		notify := &NotifyHandler{}
		ug.GET("/notify", middleware.AppGate("notify"), notify.List)
		ug.GET("/notify/unread", middleware.AppGate("notify"), notify.Unread)
		ug.GET("/notify/stream", middleware.AppGate("notify"), notify.Stream)
		ug.POST("/notify/read", middleware.AppGate("notify"), notify.Read)
		ug.POST("/notify/clear", middleware.AppGate("notify"), notify.Clear)

		// 站内用户共享（受「内部共享」功能门控）
		// 发起/管理共享（create/mine/cancel）挂个人 AppGate：访客等无权限账号不能发起共享；
		// 消费端点（with-me/info/list/raw/download）不挂个人 AppGate——被共享者能否看到取决于
		// 共享目标（用户/组/所有人）命中，而不是本人有无「内部共享」权限，否则共享给访客永远不可见。
		// 消费端点仍受全局功能开关约束（handler 内 shareFeatureOn 校验 AppEnabled）。
		ush := &UserShareHandler{Site: site}
		office.LoadShare = ush.loadShareByID // Office 编辑器支持共享盘文件（Config 需共享可见性校验）
		ug.GET("/users", ush.Users)
		ug.GET("/groups", ush.Groups)
		ug.POST("/usershares", middleware.AppGate("usershare"), ush.Create)
		ug.GET("/usershares", middleware.AppGate("usershare"), ush.Mine)
		ug.DELETE("/usershares/:id", middleware.AppGate("usershare"), ush.Cancel)
		ug.GET("/usershares/with-me", ush.WithMe)
		ug.GET("/shared/:id/info", ush.Info)
		ug.GET("/shared/:id/list", ush.List)
		ug.GET("/shared/:id/raw", ush.Raw)
		ug.GET("/shared/:id/download", ush.Download)
		ug.POST("/shared/:id/mkdir", middleware.AppGate("usershare"), ush.Mkdir)
		ug.POST("/shared/:id/upload", middleware.AppGate("usershare"), ush.Upload)
		// 共享盘分片上传：仅初始化需要共享上下文；分片/完成/状态/取消复用 /upload/* （按会话归属鉴权）
		ug.POST("/shared/:id/upload/init", middleware.AppGate("usershare"), ush.UploadInit)
		ug.POST("/shared/:id/delete", middleware.AppGate("usershare"), ush.Delete)

		// 系统功能清单（权限/功能开关）与本机已安装应用包（动态桌面注册表）
		ug.GET("/apps", site.AppList)
		ug.GET("/appstore/apps", site.AppStoreApps)
		ug.GET("/appstore/meta", site.AppStoreMeta)
		ug.GET("/mobile/appstore/catalog", site.MobileAppStoreCatalog)
		ug.POST("/appstore/apps/:id/session", site.AppStoreCreateSession)
		ug.GET("/appstore/session/settings", site.AppStoreSessionSettingsGet)
		ug.PUT("/appstore/session/settings", site.AppStoreSessionSettingsSet)

		// 终端：本地真实 shell（PTY/ConPTY）/ 远程 SSH 终端 + SFTP 文件管理。
		// 每个端点都挂「终端」功能门控（无门控端点 = 绕过功能开关的 shell 入口，已修复）；
		// 默认仅管理员可用（默认用户组 AppPerms 禁用 terminal，应用清单默认关闭）
		th := NewTerminalHandler(cfg.Secret)
		migrateSiteSecrets() // 站点敏感设置历史明文一次性密封（依赖上面注入的服务器密钥）
		ug.GET("/terminal/ws", middleware.AppGate("terminal"), th.WebSocket)
		ug.GET("/terminal/platform", middleware.AppGate("terminal"), th.Platform)
		ug.GET("/terminal/settings", middleware.AppGate("terminal"), th.SettingsGet)
		ug.PUT("/terminal/settings", middleware.AppGate("terminal"), th.SettingsSet)
		ug.GET("/terminal/audit", middleware.AppGate("terminal"), th.AuditList)
		ug.POST("/terminal/audit", middleware.AppGate("terminal"), th.AuditAdd)
		ug.DELETE("/terminal/audit", middleware.AppGate("terminal"), th.AuditClear)
		ug.POST("/terminal/conns", middleware.AppGate("terminal"), th.ConnSave)
		ug.GET("/terminal/conns", middleware.AppGate("terminal"), th.ConnList)
		ug.PUT("/terminal/conns/:id", middleware.AppGate("terminal"), th.ConnUpdate)
		ug.DELETE("/terminal/conns/:id", middleware.AppGate("terminal"), th.ConnDelete)
		ug.POST("/terminal/conns/:id/test", middleware.AppGate("terminal"), th.ConnTest)
		ug.GET("/terminal/fs/list", middleware.AppGate("terminal"), th.FSList)
		ug.POST("/terminal/fs/op", middleware.AppGate("terminal"), th.FSOps)
		ug.GET("/terminal/fs/download", middleware.AppGate("terminal"), th.FSDownload)
		ug.POST("/terminal/fs/upload", middleware.AppGate("terminal"), th.FSUpload)
	}

	// 内置浏览器代理：iframe 子资源请求没有 Authorization 头，故独立鉴权——
	// 登录 JWT（头或 ?t=）与短时效代理票据 ?pt= 二者皆可（见 browser.go）
	bh := &BrowserHandler{Secret: cfg.Secret}
	bg := api.Group("", bh.auth, middleware.AppGate("browser"), middleware.RateLimit(middleware.NewIPRateLimiter(300, 100)))
	bg.GET("/browser/session", bh.Session)
	bg.GET("/browser/prefs", bh.PrefsGet)
	bg.PUT("/browser/prefs", bh.PrefsSet)
	bg.POST("/browser/selfcheck", bh.SelfCheck)
	bg.GET("/browser/p/:b64", bh.Proxy)

	// ONLYOFFICE 服务端回调（无 JWT，用签名 token 自授权；仅做实例级 Office 插件就绪门控）。
	// Document Server 从服务端拉取文件/回调时不会携带浏览器登录态，绝不能挂依赖登录用户的 AppGate，
	// 否则会返回 403「当前账号无权使用此应用」，DS 把错误 JSON 当作文档正文展示且无法保存。
	api.GET("/office/file", middleware.AppReadyGate("office"), (&OfficeHandler{Site: site}).File)
	api.POST("/office/callback", middleware.AppReadyGate("office"), (&OfficeHandler{Site: site}).Callback)

	// 云盘 OAuth 回调（公开路由：厂商把用户浏览器重定向回这里，此时浏览器未必登录本系统；
	// 安全靠 HMAC 签名 state 而非登录态——state 绑定策略 ID/类型/回调地址，30 分钟过期）
	ca2 := &CloudAuth{Site: site}
	api.GET("/cloud/callback", ca2.Callback)

	// 直链提取：签发需登录，访问免登录
	dlh := &DLHandler{Site: site}
	ug2 := api.Group("", middleware.Auth(cfg.Secret), middleware.GuestReadOnly())
	ug2.GET("/fs/dlink", dlh.Create)
	api.GET("/dl", dlh.Serve)

	// 管理端
	ag := api.Group("/admin", middleware.Auth(cfg.Secret), middleware.AdminOnly(), middleware.OperationLog())
	{
		ad := &AdminHandler{Site: site}
		ag.GET("/dashboard", ad.Dashboard)
		ag.GET("/activity", ad.Activity)

		// 系统资源监控（受「系统监控」功能门控）
		ag.GET("/system", middleware.AppGate("system_monitor"), ad.SystemInfo)

		ag.GET("/users", ad.UserList)
		ag.POST("/users", ad.UserCreate)
		ag.PUT("/users/:id", ad.UserUpdate)
		ag.PUT("/users/:id/password", ad.UserResetPassword)
		ag.DELETE("/users/:id", ad.UserDelete)

		ag.GET("/groups", ad.GroupList)
		// 统一权限矩阵（存储策略 + 核心功能 + 应用中心插件 + 用户组/用户例外）
		ag.GET("/access/matrix", ad.AccessMatrix)
		ag.PUT("/groups/:id/access", ad.GroupAccessSave)
		ag.PUT("/users/:id/access", ad.UserAccessSave)
		ag.GET("/users/:id/access", ad.UserAccessDetail)
		ag.POST("/groups", ad.GroupSave)
		ag.PUT("/groups/:id", ad.GroupSave)
		ag.DELETE("/groups/:id", ad.GroupDelete)

		ag.GET("/policies", ad.PolicyList)
		ag.GET("/storage-paths", ad.StoragePaths)
		ag.POST("/policies", ad.PolicyCreate)
		ag.PUT("/policies/:id", ad.PolicyUpdate)
		ag.PUT("/policies/:id/status", ad.PolicyToggle)
		ag.DELETE("/policies/:id", ad.PolicyDelete)

		// 存储内核 / Blob 管理（核心存储能力：官方版与公开版均提供；不触碰 edition 专属端点）
		bh := &BlobAdminHandler{}
		ag.GET("/blobs/overview", bh.Overview)
		ag.GET("/blobs", bh.List)
		ag.GET("/blobs/detail", bh.Detail)
		ag.GET("/blobs/verify", bh.Verify)
		ag.POST("/blobs/gc", bh.GC)

		ag.GET("/settings", ad.SettingsGet)
		ag.PUT("/settings", ad.SettingsSet)
		ag.POST("/settings/smtp/test", ad.SettingsSMTPTest)
		ag.GET("/transcode/probe", ad.AdminTranscodeProbe)

		// 系统版本更新（仅 GitHub 公开免费版提供；官方母程序不注册任何更新端点）
		if cfg == nil || !cfg.IsOfficial() {
			upd := &UpdateHandler{Site: site}
			ag.GET("/update/check", upd.Check)
			ag.POST("/update/start", upd.Start)
			ag.GET("/update/status", upd.Status)
			ag.GET("/update/history", upd.History)
		}
		// 旧 ONLYOFFICE Document Server 管理端点已移除：Office 编辑器配置统一走应用中心插件配置
		ag.GET("/logs", ad.LogList)
		ag.GET("/logs/export", ad.LogExport)
		ag.GET("/notifications", ad.NotificationList)
		ag.GET("/tasks", ad.TaskList)
		ag.GET("/shares", ad.ShareAudit)
		ag.DELETE("/shares/:id", ad.ShareDelete)
		// 站内用户共享审计（与外链分享审计并列）
		ag.GET("/usershares", ad.UserShareAudit)
		ag.DELETE("/usershares/:id", ad.UserShareCancel)

		ag.POST("/apps/:key/toggle", ad.AppToggle)

		// 官方应用商店客户端管理（从 CP_APPSTORE_URL 下载验签、安装/回滚/卸载）
		ag.GET("/appstore/catalog", ad.AppStoreCatalog)
		ag.POST("/appstore/install", ad.AppStoreInstall)
		ag.POST("/appstore/rollback", ad.AppStoreRollback)
		ag.POST("/appstore/toggle", ad.AppStoreToggle)
		ag.DELETE("/appstore/install/:id", ad.AppStoreUninstall)
		ag.GET("/extensions/:id/config", ad.AdminPluginConfigGet)
		ag.PUT("/extensions/:id/config", ad.AdminPluginConfigPut)
		ag.POST("/extensions/:id/test", ad.AdminPluginConfigTest)

		// 商业插件站点授权（开源版核心客户端：联网激活/状态/清除，每插件独立）
		slh := &SiteLicenseHandler{}
		ag.GET("/site-license/status", slh.Status)
		ag.POST("/site-license/activate", slh.Activate)
		ag.POST("/site-license/deactivate", slh.Deactivate)
	}
	// 应用商店静态目录（/appstore/v1/*）只由官方母程序托管；GitHub 公开免费版仅作为客户端读取远程商店
	if cfg != nil && cfg.IsOfficial() {
		RegisterStoreStatic(r)
	}
	// 母程序专属扩展注入点：开源构建保持为空（无授权签发/收款能力），
	// 母构建（build.sh --mother）由 private/mother/ 注入真实实现。
	if motherext.Register != nil && cfg != nil {
		motherext.Register(&motherext.Deps{Engine: r, Config: cfg, Site: site, DataDir: cfg.DataDir})
	}
}
