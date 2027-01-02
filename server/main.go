package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"cloudpan/internal/appstore"
	"cloudpan/internal/config"
	"cloudpan/internal/driver"
	"cloudpan/internal/fscore"
	"cloudpan/internal/geo"
	"cloudpan/internal/handler"
	"cloudpan/internal/middleware"
	"cloudpan/internal/model"
	"cloudpan/internal/motherext"
	"cloudpan/internal/sitelicense"
	"cloudpan/internal/updater"
	"cloudpan/internal/web"
)

func fsService(cfg *config.Config) *fscore.Service {
	// 云盘读取/Office 保存/上传 spool/离线下载等一次性临时文件统一放数据盘 cloud_tmp
	// （不能落到可能为 tmpfs 的 /tmp，也不能放 upload_tmp：upload_tmp 的孤儿清扫按上传会话 ID 识别）；
	// 所有临时文件在操作结束/失败/取消时立即关闭并删除，启动时额外清理旧版永久缓存。
	cloudTmp := cfg.Sub("cloud_tmp")
	driver.SetCloudTempDir(cloudTmp)
	driver.SetBaiduSpoolDir(cloudTmp)
	if n := driver.CleanupLegacyCloudCache(os.TempDir(), cfg.Sub("upload_tmp"), cloudTmp); n > 0 {
		log.Printf("[cloudtemp] 已清理旧版遗留缓存 %d 个", n)
	}
	// 注册全部存储驱动（工厂统一为 策略+用户 签名；云盘忽略用户）
	fscore.RegisterDriver("local", func(p *model.Policy, u *model.User) (fscore.Driver, error) {
		// 本地盘统一使用元数据文件树 + 不可变 SHA-256 Blob 内核：
		// 普通用户只看到自己的命名空间，管理员在根目录额外看到其他用户文件夹。
		return fscore.NewMetaLocalView(p, u)
	})
	fscore.RegisterDriver("pan123", func(p *model.Policy, _ *model.User) (fscore.Driver, error) { return driver.NewPan123(p) })
	fscore.RegisterDriver("aliyun", func(p *model.Policy, _ *model.User) (fscore.Driver, error) { return driver.NewAliyun(p) })
	fscore.RegisterDriver("baidu", func(p *model.Policy, _ *model.User) (fscore.Driver, error) { return driver.NewBaidu(p) })
	fscore.RegisterDriver("tianyi", func(p *model.Policy, _ *model.User) (fscore.Driver, error) { return driver.NewTianyi(p) })
	return fscore.NewService(cfg.Sub("upload_tmp"), cfg.Sub("recycle"), cfg.Sub("thumbs"), cfg.Sub("ziptmp"))
}

// reset-admin 运维子命令：找回/重置管理员口令（须在本机以服务同等环境运行）
func runResetAdmin() {
	newPass := ""
	if len(os.Args) > 2 {
		newPass = strings.TrimSpace(os.Args[2])
	}
	if len(newPass) < 8 {
		fmt.Println("用法: cloudpan reset-admin <新密码>（至少 8 位）")
		os.Exit(1)
	}
	cfg := config.Load()
	appstore.Init(cfg.DataDir, cfg.AppStoreURL, cfg.AppStoreDir)
	model.InitDB(cfg.DataDir)
	if err := handler.ResetAdminPassword(newPass); err != nil {
		fmt.Println("重置失败:", err)
		os.Exit(1)
	}
	fmt.Println("✅ 管理员密码已重置；该账号全部已登录会话已失效。")
}

// rename-admin 运维子命令：修改管理员用户名（须在本机以服务同等环境运行）
func runRenameAdmin() {
	newName := ""
	if len(os.Args) > 2 {
		newName = strings.TrimSpace(os.Args[2])
	}
	if newName == "" {
		fmt.Println("用法: cloudpan rename-admin <新用户名>")
		os.Exit(1)
	}
	cfg := config.Load()
	model.InitDB(cfg.DataDir)
	if err := handler.RenameAdminUsername(newName); err != nil {
		fmt.Println("修改失败:", err)
		os.Exit(1)
	}
	fmt.Println("✅ 管理员用户名已修改；该账号全部已登录会话已失效，请用新用户名重新登录。")
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "update-run" {
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "用法: cloudpan update-run <job.json>")
			os.Exit(2)
		}
		os.Exit(updater.RunJob(os.Args[2]))
	}
	if len(os.Args) > 1 && os.Args[1] == "upgrade" {
		os.Exit(runUpgradeCLI(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "reset-admin" {
		runResetAdmin()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "rename-admin" {
		runRenameAdmin()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import-legacy" {
		os.Exit(runImportLegacy(os.Args[2:]))
		return
	}
	cfg := config.Load()
	appstore.Init(cfg.DataDir, cfg.AppStoreURL, cfg.AppStoreDir)
	model.InitDB(cfg.DataDir)
	// 母程序专属数据表（授权签发/订单等）：仅母构建注入实现，开源构建为空操作。
	if motherext.Migrate != nil {
		motherext.Migrate()
	}
	sitelicense.Init(cfg.LicenseServerURL, cfg.Secret) // 商业插件授权客户端（激活/验签/续验）
	updater.SyncLogFromState(cfg.DataDir)              // 补记上次在线更新的终态（服务重启后状态仍持久化）
	appstore.Default.MigrateLegacyPluginConfigs()      // 幂等迁移旧 Office 站点设置到插件配置
	appstore.Default.MigratePremiereToYunmu()          // 幂等迁移旧 Premiere 自动保存等到 yunmu 命名空间（保留旧键备份）
	appstore.Default.CleanupStalePluginProcs()         // 启动时回收上次留存的插件子进程
	model.LoadAppCache()                               // 应用中心：功能开关内存缓存
	// IP 定位离线库（天气卡「自动」模式数据源）：加载失败不崩站，定位降级 unknown、前端回落手动选城市
	if err := geo.Init(); err != nil {
		log.Printf("[CloudPan] geo 定位数据加载失败（天气自动定位将降级为手动选城市）: %v", err)
	}
	handler.StartSystemMonitor()   // NAS 系统监控采样器（仪表盘数据源）
	handler.StartDSHealthChecker() // 多 Document Server 健康检查（60s，故障切换数据源）
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	// ClientIP 信任边界：默认不信任任何 X-Forwarded-For（直接取 TCP 对端地址），
	// 防止攻击者伪造 XFF 头绕过登录限速/锁定等按 IP 的防护。
	// 部署在反向代理之后时，用环境变量 CP_TRUSTED_PROXIES 显式声明代理网段（逗号分隔 CIDR/IP），
	// 此时 gin 才从 XFF 链中取真实客户端 IP。
	if tp := strings.TrimSpace(os.Getenv("CP_TRUSTED_PROXIES")); tp != "" {
		var proxies []string
		for _, s := range strings.Split(tp, ",") {
			if s = strings.TrimSpace(s); s != "" {
				proxies = append(proxies, s)
			}
		}
		if len(proxies) > 0 {
			if err := r.SetTrustedProxies(proxies); err != nil {
				log.Printf("CP_TRUSTED_PROXIES 配置无效，回退为不信任任何代理: %v", err)
			}
		}
	} else {
		// 显式置空 = 不信任任何代理
		_ = r.SetTrustedProxies(nil)
	}
	// 访问日志打码敏感查询参数：t=JWT、token=直链签名、st=分享提取码、pt=浏览器代理票据
	r.Use(middleware.AccessLogger("t", "token", "st", "pt", "sid", "password"), gin.Recovery(), middleware.SecurityHeaders())
	r.MaxMultipartMemory = 64 << 20

	site := &handler.SiteHandler{Cfg: cfg, Fs: fsService(cfg), ZipTmp: cfg.Sub("ziptmp")}
	handler.InitTaskPool(site.Fs, cfg.Sub("bt_tmp"))
	handler.Setup(r, cfg, site)
	handler.RegisterDav(r, site.Fs)
	handler.RegisterS3(r, site)
	sitelicense.Default.StartReverifyLoop() // 商业插件授权每日静默续验（吊销检测/到期刷新）
	if motherext.Start != nil {
		motherext.Start() // 母程序专属后台任务（如订单对账）
	}
	// 官方下载中心（Windows 本机增强组件/移动客户端/核心包）只由官方母程序从私有目录托管，
	// 不随公开仓库或公开发布包分发；公开版页面中的官方组件下载链接指向 yun.johngko.com。
	if cfg.IsOfficial() {
		dlDir := cfg.OfficialDownloadsDir()
		if st, err := os.Stat(dlDir); err == nil && st.IsDir() {
			r.StaticFS("/downloads", http.Dir(dlDir))
			log.Printf("[CloudPan] 官方下载中心已挂载: /downloads -> %s", dlDir)
		} else {
			log.Printf("[CloudPan] 官方下载中心目录不可用，跳过挂载: %s", dlDir)
		}
	}
	web.Register(r)

	// 显式监听器（而非 r.Run）：便于优雅退出与端口管理。
	// CP_BIND 可选指定监听地址（反向代理同机部署可设 127.0.0.1 避免端口直接暴露公网）；
	// 未设置时保持原行为监听所有网卡。
	listenAddr := ":" + cfg.Port
	if cfg.Bind != "" {
		listenAddr = net.JoinHostPort(cfg.Bind, cfg.Port)
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", listenAddr, err)
	}
	log.Printf("CloudPan 启动: http://localhost:%s（监听 %s）  数据目录: %s", cfg.Port, listenAddr, cfg.DataDir)
	// 读侧超时：卡住不传 body 的分片连接会无限占用 goroutine/FD/已创建的分片文件
	// （慢速上传 4MB 分片远小于 30min，正常流量不受影响）。
	// 不设 WriteTimeout：SSE/通知长连接会被误杀。
	srv := &http.Server{
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		ReadTimeout:       30 * time.Minute,
		IdleTimeout:       5 * time.Minute,
	}
	// SIGTERM/SIGINT 优雅退出：先回收插件子进程，再关闭 HTTP 服务，避免停止/卸载后残留插件进程。
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Printf("[CloudPan] 收到退出信号，正在停止插件进程…")
		appstore.Default.StopAllPlugins()
		_ = srv.Close()
	}()
	if err := srv.Serve(ln); err != nil {
		if errors.Is(err, net.ErrClosed) {
			log.Printf("[CloudPan] 服务已停止")
			return
		}
		log.Fatalf("启动失败: %v", err)
	}
}
