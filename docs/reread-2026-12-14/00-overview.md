# CloudPan 全量重读汇总（2026-12-14）

> 任务：zcode 大量修改后，以当前磁盘代码为唯一依据从零重建完整理解（用户 m00001 指令）。
> 方法：17 个子代理逐文件完整阅读（后端 8 组 + 前端 9 组），lead 亲读根脚本/文档/配置；覆盖率经 grep 核对无遗漏（handler 48 文件、web/src 179 个 ts/vue、components/AppIcon.vue 全部有归属报告）。
> 明细报告：本目录 01–17 号文件（每文件 ①路径/行数 ②职责 ③接口 ④依赖 ⑤关键逻辑 ⑥异常点）。本文件为总览与交叉汇总。
> 限制：本地镜像无 .git，改动痕迹仅能从代码注释批次标记（B7/B8/B9/B13/B14/A3/A8-A11/C1-C4/P3.8）与文档推断；未接触生产服务器与网络。

---

## 1. 技术栈与运行方式（已核实）

- **后端**：Go 单二进制。Gin + GORM；SQLite 用纯 Go 驱动（glebarez/modernc，WAL + busy_timeout 5000），`CP_DB=mysql` 时切 MySQL（池 50/10/1h，`CP_MYSQL_DSN` 优先）。`go:embed all:dist` 嵌入前端产物（public/ 静态资源约 259MB：vendor 105.6 + webapps 100.9 + fonts 30.5 + excalidraw 12.5 + wallpapers 5.9 + icons 3.4）。
- **前端**：Vue3 + TS + Vite + Pinia；hash 路由；vitest 测试；sessionStorage 双 token（每标签页独立）。
- **运行**：默认端口 18322；`build.sh`（npm build → 同步 dist → go build）；`start.sh` 唯一启动入口（加载 env.local）。env.local 键：CP_PORT/CP_DATA/CP_PUBLIC_URL/CP_TRUSTED_PROXIES/CP_DB/CP_MYSQL_*/CP_ADMIN_USER/CP_ADMIN_PASSWORD/CP_WEBHOOK_ALLOW_PRIVATE。
- **config/config.go 不含 DB 配置**——DB 方言在 model.go 直读环境变量，这是 AGENTS.md 记载「裸启二进制回落 SQLite 新建空库」事故的结构性根源。

## 2. 目录与模块清单

```
根：AGENTS.md build.sh/.bat start.sh/.bat env.example env.local LICENSE README.md .gitignore
├─ server/            Go 后端（main.go 158 行 + internal/ 9 包）
│  ├─ main.go         入口：5 驱动工厂注册、显式 listener+SetUpdateListener（自更新 syscall.Exec 前关端口睡 10s 防 EADDRINUSE）、CP_TRUSTED_PROXIES、reset-admin/rename-admin CLI、InitTaskPool、StartDSHealthChecker 配对（:96/97/138）
│  ├─ internal/config        config.go 50 行（不含 DB 配置）
│  ├─ internal/dto           dto.go 40 行（Fail/FailHTTP 双轨）
│  ├─ internal/model         model.go 787 行 AutoMigrate 27 表 + seed()；appstate.go；appperm.go
│  ├─ internal/middleware    auth.go（JWT 双令牌）、guest.go（default-deny 白名单 16 条）、security.go（动态 CSP/脱敏/IP 限流）、appgate.go（三级应用门）+ auth_test.go
│  ├─ internal/fscore        15 文件：service.go 1331（秒传台账/分片/解压防护）、local.go、registry.go、versions.go、adminview.go、analysis.go、archive.go、path.go、sanitize.go、statfs_*、+3 测试
│  ├─ internal/driver        common.go 123 / pan123.go 456 / aliyun.go 402 / baidu.go 369 / tianyi.go 56（占位）
│  ├─ internal/handler       48 文件（路由表 router.go 350 + 业务 handler + 协议桥）
│  ├─ internal/web           web.go（embed 静态托管 + SPA fallback）
│  └─ internal/apps          manifest.go 52 行（31 个 SystemApp，唯一 DefaultEnabled:false 是 terminal）
├─ web/               Vue3 前端（src 179 ts/vue + public 静态 + scripts + tools/cad-viewer）
│  ├─ src/main.ts App.vue router/(32 行 hash 路由)
│  ├─ src/api          http.ts 129（axios+401 单飞 refresh 三态）+ modules.ts 600（24 模块+?t= 自由函数）
│  ├─ src/stores       15 文件：apps/appstate/boot/desktopIcons/dialog/notify/session/transfer/ui/viewport/weather/windows + 3 spec
│  ├─ src/shell        23 文件：ShellHost/useWindowChrome/OfficePage/SharePage/StandaloneApp/TransferPanel/UploadOptionsDialog/GlobalSearchPanel/WidgetsPanel/WeatherWidget/ContextMenu/SnapFlyout/CommandPalette/AltTabSwitcher/DesktopStrip/DialogHost/HotkeysHelp/WindowPeek/use*5
│  ├─ src/apps         28 个应用组件 + admin/(21) + explorer/(21) + terminal/(4)
│  ├─ src/themes       types.ts + registry.ts + windows/(20) + macos/(12) + deepin/(11)
│  ├─ src/utils        16 文件（crypto/shareEncrypt/sha256/lunar/pwa/mobileBackup/ocrQueue/mediaPrep/weather/…）
│  ├─ src/webapp       bridge.ts 174（window.$v9os）+ FilePickerHost 206
│  ├─ src/workers      hash.worker.ts（≤16MB 整块/>16MB 4MB 块流式）+ sprite.worker.ts
│  ├─ src/components   AppIcon.vue；src/assets base.css/mobile.css/wallpapers.ts/win12-bloom.svg
│  └─ src/test         setup.ts
├─ docs/              README、TEST-REPORT.md（1147 行）、DOCS-v9os应用移植.md、superpowers/（计划+规格）、reread-2026-12-14/（本报告组）
├─ ops/               e2e 脚本 + cad README
├─ .zcode/            zcode WIP 计划（传输批量+上传策略+合并失败修复）
└─ .agent-teams/      上一次重读任务的归档（无活动队列）
```

## 3. 后端：模块职责与关键逻辑

### 3.1 model（27 表，AGENTS.md 称 19 已过时）
users、user_groups、policies、file_hashes、file_hash_copies、upload_sessions、shares、recycle_items、user_stars、user_shares、file_versions、tasks、update_logs、notifications、user_settings、site_settings、audit_logs、system_apps、file_tags、file_taggings、recent_opens、api_tokens、file_texts、webhooks、webhook_deliveries、photo_exifs、push_subs。
- **seed()**：管理员 CP_ADMIN_USER/PASSWORD 优先，否则 "admin"+16 位随机 hex 仅打印一次；guest 随机 32 hex 幂等补建；访客组 `visitor_group_synced` 标记（存量部署绝不覆盖访客组画像）；C/D/E 本地盘 200G/1000G/500G 预置一次；SystemApp 按 Manifest 补种（缺失才建、已存在只更新 Version 绝不覆盖 Enabled）；quota_mb 新列一次性回填 0→-1。
- **S3Key 修复在位**：model.go:52-54 `*string` + uniqueIndex NULL（旧非空 string 默认 '' 致 MySQL 1062）。
- appperm 三级解析：个人 > 组 > 默认允许（读 User/UserGroup 的 AppPerms JSON，全局开关经 appstate 缓存）。

### 3.2 middleware
- **auth.go**：JWT Claims{UID,Role,Ver,Kind}；access 7d / refresh 30d（游客 24h/7d）；Kind 分离防访问令牌续期；`?t=` 兼容；`cpt_` API 令牌独立分支（SHA-256 存储、ro 拒写、改密不失效）。TokenVer 四处自增：改密/TOTP/reset-admin/rename-admin。**代码无任何服务端登出端点**（登出仅前端清 sessionStorage，旧 JWT 到期前仍有效）。
- **guest.go**：default-deny，16 条精确白名单 + `/api/upload/` 前缀，与 router.go 一一对应无失配（已核实）。
- **security.go**：动态 CSP（10s 缓存），无 unsafe-eval/https: 通配；`/vendor/{mindmap,pdfjs,drawio}` + `/webapps/` frame-ancestors 'self'；ace/photopea/cad/picasa 子树 unsafe-eval 例外；日志脱敏 `t/token/st/pt` + `/s/<token>`；IP 令牌桶 + 10min GC。
- **SSRF（ssrf.go）**：三层防线（解析后 IP 校验 + 拨号层复检 + 重定向校验），清单基本严谨但缺 240.0.0.0/4 与 IPv6 过渡段。

### 3.3 fscore（核心抽象）
- **秒传台账**（service.go:84-410）：`file_hashes`（索引）+ `file_hash_copies`（物理副本计数）。RegisterHash 事务化写索引+副本行；reconcileHash 用 DB 子查询原子重算 RefCount，**aliveCnt==0 才删索引**（service.go:239-241）——「最后物理副本消失才删索引」已核实。HashPathGone/Renamed/Copied 各有目录遍历分支；目录改名「先全部迁移再对账」防误判悬空。
- **分片上传**：默认 8MB/片；SaveChunk 按会话 sync.Map 加锁+锁内重读 Received（修复全局串行）；CompleteUpload 边组装边算 sha256、大小/哈希双校验、rename-in 落盘、RegisterHash 入账、SaveVersion。service_chunk_test 覆盖 8 会话×16 分片并发记账。
- **解压防护**：20GB 输入/总输出、10 万条目常量在 service.go:863-867，四条解压路径共用 copyArchiveInput。**全部库实现无外部命令**（zip=标准库，tar=gzip/bzip2/xz，7z=bodgit+mholt/archives，rar=mholt/archives）。**但 ExtractZip/Tar/7zRar 均无深度校验——AGENTS.md 称「深度 ≤12」与代码不符**（≤12 只在打包侧和 WalkEntries）。
- **版本**：`.versions/v{MAX+1}_原名`（versions.go:36-37），进程内 mutex 串行分配；SaveVersion 被 InstantPut/CompleteUpload/Office 回写调用。
- **adminview.go**：AdminLocalDriver 包裹 own/full 两个 LocalDriver 按路径第一段路由；ShareView(noMerge) 修复游客见他人目录名泄露（TEST-REPORT 第 34 章隐私漏洞）。

### 3.4 handler（48 文件，按报告分组）
- **核心业务**（04）：router.go 路由表；fs.go 2403（列表/写入/回收站/配额）；upload.go 591（strategy skip|overwrite|rename :198-222、quotaWouldExceed fail-fast :464-470、mergeSem=4 :127）；tasks.go 932（sweepUploads 三段宽限 :298-329：completed/aborted 立即、uploading 24h、merging 2h；启动 merging→uploading 回滚 :41-43）；share.go 894（外链分享：提取码 verify 失败专用码 4007；E2E 服务端只见密文+盐 24 字符校验+强制 allowEdit=false；dlink HMAC 无状态直链 302+20MB/s 限速）。
- **分享/管理/通知**（05）：usershare.go 717（用户分享独立体系 /api/usershare/*，owner_id=创建者占其配额）；admin.go 802；secrets.go（ResetAdminPassword :65 / RenameAdminUsername :86，CLI 调用，均 TokenVer+1）；notify.go 367（SSE：?t= JWT 鉴权、15s 心跳、缓冲满丢弃+30s 轮询兜底）；push.go 348（B9 Web Push 纯 stdlib RFC 8291/8188/8292）；apps/wallpaper/collect/tags/storage/speedtest。
- **媒体/系统**（07）：contentsearch（file_texts 表 LIKE %kw% 懒索引，非 FTS）；system（仪表盘+网络统计）；update（自更新）；dlink；office.go 1097 + office_ds（ONLYOFFICE DS：token=b64url(JSON).HMAC-SHA256 24h、docKey=sha256(policy|path|mtime)[:20] 跨视图合并协作、60s 健康探活按 priority 故障切换）；媒体管线（转码调外部 ffmpeg，qsv/nvenc/vaapi 实测探测、renderD128 硬编码；EXIF 纯手工解析；预览边车浏览器生成服务端零 ffmpeg；OCR 浏览器 tesseract.js）；filelock（B13 协作检出锁：内存注册表、90s TTL、423 拦截写路径）；clip（网页剪藏非剪贴板）；readability（正文提取）。
- **协议/终端**（06）：sshfs.go 851（**SSH 客户端桥**非服务端 SFTP 监听：连接配置 AES-256-GCM 存 UserSetting `ssh_conns`、远程浏览/上传/下载 REST、连接池空闲 5min 回收）；terminal.go（本地 shell 仅 admin :164、槽位 4/8/全局 32、Windows ConPTY 优先 4s 校验失败回退管道、sshDial DNS 复检+TOFU+169.254 封禁）+ terminal_unix/windows；bt.go（anacrolix/torrent v1.61.0 NoUpload 离线下载）；s3.go/s3fs.go（S3 兼容接口）；browser.go（代理票据 pt=base64url(uid|ver|exp).HMAC-SHA256 TTL 30min 载荷带 TokenVer）；webhook.go；webdav.go；throttle.go。
- **认证周边**（02）：handler/auth.go、tokens.go、totp.go、util.go、passkey 已彻底移除（全目录零命中）。

### 3.5 driver（外部网盘）
- **common.go**：工厂/缓存/策略公共层。**pan123**：MD5 etag+`reuse` 秒传、无 refresh_token（secret 直取）。**aliyun**：SHA-256+`rapid_upload`、token 轮换已落库（:97）。**baidu**：access_token 全走 URL query（厂商约定）、无上传实现、token 轮换已落库（:95,97）。**tianyi**：纯占位（仅 cookie 存在性校验，12 方法全 notReady，零网络调用）。
- 云盘秒传靠厂商侧；fscore SHA-256 台账只服务本地盘（PhysicalOf/LocalRoot 双重门禁）。

## 4. 前端：模块职责与关键逻辑

### 4.1 核心层（09）
- **router/index.ts**（32 行）：hash 模式。同步 /boot /login /register /desktop；懒加载 /s/:token、/office、/s/:token/office、/app/:app；守卫 NEED_AUTH=['/desktop','/office']。
- **api/http.ts**（129 行）：axios baseURL /api；sessionStorage 双 token（cp_token/cp_refresh）；成功拦截器解包；**401 单飞 refresh**（裸 axios POST /api/auth/refresh，三态语义：新令牌/否定/暂时故障保凭证）；428 强制两步验证 toast。`/api/auth/refresh` 不在 modules.ts（仅扫模块会漏）。
- **api/modules.ts**（600 行）：24 个模块 + ?t= 自由函数（rawUrl/coverUrl/pvUrl/downloadUrl）。
- **stores/apps.ts**：35 项窗口注册表（≠manifest 31 个后端 key——前端注册表含 thispc/recycle/settings/admin 等无后端 key，非缺陷）；22 个 feature key 全在 manifest，另 7 个 manifest key 无桌面应用（纯接口门控）。
- **stores/appstate.ts**：未 loaded 一律 false；401 保持未决、其他失败放行（防桌面清空无恢复入口，后端 AppGate 兜底）；admin 直接 true。
- **stores/session.ts**：三态深色偏好（cp_dark 存量迁移）+ 站点主题同步；**logout 纯客户端不打后端**。
- **stores/weather.ts + utils/weather.ts**：与 2026-09-20 计划 1:1 落地（Open-Meteo 一次请求+30min TTL+reqSeq 防竞态）。
- **sw.js 存在**（82 行，B9 波次）：明确不预缓存；只拦 POST /share-target→formData 入 IndexedDB cp_share/queue→303 回桌面；push 弹通知；notificationclick 聚焦+postMessage cp-notify-open。TEST-REPORT L1084「不加 SW」已过时。

### 4.2 shell 层（10）
- **ShellHost** 不实例化应用组件——registry.ts 用 defineAsyncComponent；preloadApps 经 requestIdleCallback 分级错峰（PRELOAD_SKIP 15 个大应用不预热）。
- **useWindowChrome**：窗口 chrome 三主题共用；style 显式 `zIndex: w.z`（store topZ 递增）——「无 z-index 靠 DOM 顺序」的说法不属实（WeatherWidget 自身无 z-index，靠 DOM 顺序+窗口内联层级压住）。
- **SharePage E2E**：PBKDF2-SHA256 100000 轮 + AES-256-CBC 客户端解密（utils/crypto.ts:8），服务端只存密文+encSalt，无解密捷径 ✓。
- **zcode WIP 前端 16/16 落实**：skipped 状态（transfer.ts:17）；UploadPrefs.conflict 默认 skip+upload_conflict 服务端同步；init.skipped 不排边车/OCR；complete 退避 BACKOFF=[2,4,8,16,30]s×5+非 transient 不重试；waitMerge 连败≥5 熔断；pauseAll/resumeAll/retryFailed+计数；TransferPanel「已跳过」灰显；UploadOptionsDialog 显式入口接线（Explorer/SharedBrowser），拖拽与 PWA 备份直调不弹窗；SettingsApp「同名文件」下拉。唯一出入：waitMerge 熔断文案与计划措辞不同（实现更准确，无害）。
- **transfer.spec.ts 对 WIP 新逻辑零覆盖**。

### 4.3 explorer（11）
- **Explorer.vue 实际 2963 行**：窗口化 >300 项启用（VIRTUAL_THRESHOLD=300、GRID_ROW_H_FALLBACK=118、measureView 从 DOM 量真值、.file-grid.virtual 固定行高 112px）；橡皮筋画框用内容坐标、命中用视口坐标；UploadOptionsDialog 完整接线（非 WIP）；pollEditing 只上报渲染窗口+选中项（30s，EDIT_EXTS=OFFICE_EXTS 去 pdf）。
- explorer/ 21 文件（任务书称 24）：menus.ts 六个纯函数（newEntries/archiveFormatItems/blankMenu/isExtractable/itemMenu/policyMenu）；tabs.ts 多标签页签纯逻辑（history 上限 60）；virtualWindow/paths/sortEntries/selection/fileNames/fileIcons + 8 个 spec。
- **SharedBrowser**：共享上传 owner_id 语义前后端一致（前端 shareId 路由 /shared/:id/upload/init，后端以 sh.OwnerID 落盘属主占其配额）。

### 4.4 admin/设置/任务（12）
- AdminConsole.vue 75 行 + admin/ 21 文件（state.ts 模块级单例+14 vitest）；**updMode 修复在位**（state.ts:106-113 updModeOverride+format.ts:115 resolveUpdMode，三组断言）；AdminPolicyRow 在 modules.ts:27-33。
- SettingsApp.vue 981 行：同名文件下拉（:288-293）、TOTP 三态+恢复码、改密（enableTotp 换发令牌 TokenVer 自增）、mobile_layout 逃生口。
- AppCenter：清单=GET /apps（router.go:255）当前 31 项（简报「29」过时）；仅 isAdmin 可 toggle。
- PermsDialog：三态网格（继承=delete 键）与后端 appperm.go 优先级链完全对应。

### 4.5 媒体/办公应用（13）
- **三个死代码文件**：ImageViewer.vue、PdfReader.vue、ImageEditor.vue 均未在 registry 注册且全库无 import；替代：图片→webapps/picasa、PDF 阅读→webapps/pdfjs、图片编辑→webapps/tui_image。PdfBox 是现役 pdfcpu 工具箱（与旧 PdfReader 不同功能）。
- StorageAnalysis（/fs/analysis 四页签、dup-purge）、ShareCenter（双页签 /api/shares+/api/usershares、E2E 优先徽标）、OfficeEditor（ONLYOFFICE DS+静态回退：xlsx 可编辑表格 300×100 限、sanitizeSheetHtml XSS 兜底）、Browser（pt 票据 25min 刷新、iframe 无 allow-same-origin）、SpeedTest（下载并发 3/上传 2、crypto 随机 payload 防压缩虚高）、Whiteboard（依赖 dist chunk 两处手工补丁，重装 node_modules 须重打）。
- 相册备份链路：usePwaShell（startBackupLoop→runBackup→transfer 泵，10 分钟循环+进桌面 20s 首扫）+ SettingsApp 手动；**Photos.vue 不参与**。

### 4.6 终端/webapp 桥（14）
- Terminal.vue 容器：isAdmin 才可选 local（后端 WS 对非 admin local 直接 403，双端一致）；TermPanel xterm.js 连 `/api/terminal/ws?mode=&t=`，二进制帧=PTY 透传、文本帧=JSON 控制（hello/exit/resize）、manualClose 防旧 ws onclose 覆盖新会话；恒深色调色板。
- ConnDialog：SSH 连接 CRUD，凭证编辑留空=保持不变（后端合并语义闭环），AES-256-GCM（密钥=服务器 secret.key），TOFU。SftpPanel：fsList/fsOp/fsUpload(XHR 进度)/fsDownload。
- **bridge.ts**：window.$v9os（file.selectFile 返回 saveData{policyId,path,name}、saveFile 空 blob=仅选目录、saveFileNoSelect、webDataPost 前缀 `app.<code>.`、wallpaper.set、invoke('$wins','closeWindow')）；saveBlob：文本<2MB 走 POST /fs/text，否则单分片上传泵；两级桥（photopea 嵌套 iframe ↔ cloudpan.js ↔ 顶层 $v9os）。

### 4.7 主题（15/16）
- **registry.ts**：APP_LOADERS 35 键（25 直接 import+10 webappLoader）；空闲预加载实际 18 chunk（任务书「26」过时）；404 自动 reload 一次（cp_chunk_stale 防重入）；webapp 工厂注释明示不能走 defineAsyncComponent（只解包真 ESM default）；未知主题回落 win12（resolveTheme :19-21）。
- **win12**：WinDateBox 380px 天气条+干支/农历+节假日副标签（调休「班」优先）✓；CalendarCard 42 格+labelKind 优先级（work>label>初一/lunarShort）✓；WxCard 已接共享 weather store ✓、计算器已删 ✓；WinSearchWin P3.8 已落实（fileIcon+AppIcon 零硬编码）✓；win.css 入场 scale(0.96)（原 0.7 回弹过大已调）；**widgets 系 scoped 样式全为浅色硬编码=最大缺口**（外壳已 token 化）。
- **macOS**：MacMenuBar 搜索接 GlobalSearchPanel（⌘+K）、铃铛 v-if notifyAvail ✓；红绿灯在左、snapEdges:false、标题栏 28px。
- **Deepin**：.dde-tb-center clip-path 溢出修复在位（deepin.css:57-60）；标题居中 40px、有 SnapFlyout；geometry deepin 0/48、mac 24/78、win12 0/50，与 CSS --shell-* 一致 ✓；mobile.css 显式覆盖两主题 ✓。
- 三主题桌面统一挂 WeatherWidget/TransferPanel/ContextMenu。

### 4.8 utils/杂项（17）
- **crypto.ts**（77 行+spec）：PBKDF2-SHA256 10 万轮 keySize 8=256bit、AES-256-CBC+PKCS7、随机 16B IV、格式 `base64(iv):base64(ct)`——与红线一致。
- **shareEncrypt.ts**：createEncryptedShare（genEncSalt→POST /shares(encrypted:true)→/fs/list 递归收集≤500→逐文件拉原文→本地加密→encrypt-file 上传密文）。**>MAX_FILES 报错为死代码（实际静默截断前 500）**。
- **sha256.ts**（162 行）：算法库（一次性+增量类+subtle 优先兜底非安全上下文）；hash.worker 负责文件流式。
- **mobileBackup.ts**：备份媒体到网盘 /手机备份；游标存 IndexedDB cp_backup；**先记游标再上传，失败文件永久跳过（注释承认）**。
- **notify.ts**：门控三层落实（startPolling 早退+permWatcher+铃铛 v-if）；**缺口：运行中权限被收回时 watcher 不生效，轮询/SSE 不停，持续 403**。
- **dialog.ts**：刻意 any（逆变注释）属实；resolver 泄漏缺口（覆盖旧对话框时旧 Promise 永挂）。

## 5. 核心数据流与调用链

1. **认证**：login → issueTokens{access 7d, refresh 30d} → sessionStorage；资源 URL 带 `?t=`；401 → http.ts 单飞 refresh（三态）；改密/TOTP/reset-admin → TokenVer+1 全旧 JWT 失效；`cpt_` API 令牌走独立分支。
2. **上传**：sha256（worker 流式）→ init（秒传比对 file_hashes；strategy skip/overwrite/rename；quotaWouldExceed fail-fast 403）→ 8MB 分片 → complete（组装+sha256+大小/哈希双校验+rename-in+RegisterHash+SaveVersion+边车/OCR 排队）→ sweepUploads 三段宽限清垃圾。前端 transfer.ts 泵并发 3+退避重试+waitMerge 熔断。
3. **秒传台账**：RegisterHash（索引+副本行）→ 重命名 Renamed/复制 Copied/删除 HashPathGone → 最后副本消失才删索引 → 启动 reconcileHash 兜底（DB 子查询原子重算 RefCount）。
4. **分享**：外链（share.go：提取码/E2E/收集）与用户分享（usershare.go 独立体系）正交；E2E=客户端 PBKDF2+AES，服务端只存密文+盐；dlink=HMAC 无状态直链 302+限速；直链签发经 ShareView(noMerge) 收口分享者本人可见范围。
5. **桌面/应用门控**：ShellHost → registry（35 应用懒加载+空闲预热+404 reload）→ useWindowChrome（z=topZ）→ 三主题；前端 appstate 显示门控 + 后端 AppGate 强制（default-deny 游客）；PermsDialog 三级（个人>组>默认）。
6. **Office**：OfficeEditor → /office/config → ONLYOFFICE DS（HMAC token、docKey 跨视图合并）→ 保存回调后端归档旧版本（.versions）→ 60s 健康探活故障切换。
7. **终端**：Terminal.vue → WS /api/terminal/ws（local 仅 admin+ConPTY / SSH 桥 sshfs.go AES-256-GCM 连接+TOFU）。
8. **webapp**：StandaloneApp/WebAppHost iframe → bridge.ts $v9os → 文件选择/保存/壁纸/KV/窗口控制。
9. **通知**：Notify() 同时驱动 SSE（notify.go）+ webhook/邮件 + Web Push（push.go VAPID）；前端 notify store 门控消费。
10. **自更新**：update.go 拉取产物 → extractBinary → 关 listener → syscall.Exec（main.go 显式 listener+SetUpdateListener 配对）→ update_logs。

## 6. 改动痕迹（无 .git，均取自注释/文档/代码矛盾）

- **zcode WIP 计划**（.zcode/plans/plan-sess_7a0bb79b…「传输批量操作+百度式上传策略+合并失败修复」）：后端侧（sweepUploads 三段宽限、fail-fast、mergeSem 2→4、strategy）与前端侧（16/16）全部落实；残留：upload.go:485 旧注释仍写 mergeSem=2；WidgetsPanel taskState 映射漏 'skipped' 分支（WIP 展示层适配漏一处）。
- **AGENTS.md 多处过时**：19 表→实际 27；「解压深度 ≤12」→代码无深度校验；部署路径 /www/wwwhdd/cloudpan 与镜像 /www/wwwroot/yun.johngko.com 漂移；「登出→TokenVer+1」→无服务端登出。
- **TEST-REPORT.md 过时点**：L1084「不加 SW」与 sw.js 存在矛盾；AppCenter「29 项」实际 31。
- **Explorer.vue:2963 遗留 `/* ZTESTMARKERQWX 9f3a */` 测试标记**。
- **死代码**：ImageViewer/PdfReader/ImageEditor 三文件；assets/wallpapers.ts 的 WALLPAPERS 导出无人用；filelock.go rejectIfEditLockedUID/editLockHolders 无调用方；usershare List 的 rootPrefix；bridge.ts wallpaper.set 死契约面（birdpaper 已下线但文档 6.1 仍记载）。
- **半成品残留**：pan123 `_ = preID`、`_ = i`、`_ = newPath`；tianyi 全占位；terminal.go:510 `_ = client`。
- **Whiteboard** 依赖 dist chunk 两处手工补丁（重装 node_modules 须重打）。
- **历史修复注释密集**：B7 sprite、B8、B9 SW/Push、B13 文件锁、B14 哈希 worker、A3 TOTP、C1 S3、C3 EXIF、C4、P3.8 图标统一、share 泄露修复（adminview）、speedtest 并发 rand panic、CalendarCard 负取模、win 入场 scale 0.96、dde-tb-center clip-path、updMode DOM 不回写等。
- **passkey 彻底移除**（server/ 全目录 grep 零命中，96919fb）。
- 计划文档引用的旧行号已漂移（transfer.ts 等）。

## 7. 潜在问题清单（交叉汇总，按严重度；行号以当前磁盘代码为准）

### 高（正确性/安全，均已证实）
1. **pan123 `curPathOf` 空壳**（pan123.go:150-153 直接返回父路径）→ resolveID 把子项 id 写到父目录缓存键下 → 后续解析命中污染值，误报路径不存在或操作错对象。
2. **pan123 CreateFile 大文件静默截断**：>sliceSize 只传 `data[:sliceSize]` 第一片、无分片循环，complete 仍报全量 size/MD5；PUT 不查状态码。
3. **aliyun 分片循环 `chunk := data`**：每个 part URL 重传整个文件，多片必坏。
4. **三家 driver token() 无并发锁** + persistPolicyOpt 读改写非原子 → 并发刷新最坏授权永久失效。
5. **persistPolicyOpt 静默吞所有 DB 错误、无日志** → 落库失败即重演「重启后 refresh_token 丢失」事故。
6. **contentsearch.go:122/165 budget 只检查从不递减** → 「限量 200 防拖死」失效，单次搜索最多每盘读 300 文件×全部可见本地盘，partial 提示永假。
7. **system.go:180-192 网络字段 Rx/Tx 整体互换**（RxTotal: c.BytesSent）→ 仪表盘上下行反向。
8. **update.go 更新砖化路径**：extractBinary 对非 ELF/非 zip/tar.gz 盲信为裸二进制（:418）+ .bak 在 selfExec 成功前已删（:388）+ 无校验和 → 坏更新后旧二进制无备份，下次重启即死；`req, _ :=` 忽略错误可致 nil req panic 崩进程。
9. **webhook.go SSRF 缺口**：投递用自建 http.Client（:219）非 ssrfHTTP，缺拨号层 DNS 复检；域名解析到内网即可收 payload（与文件头「三层防护」宣称矛盾）；:127 停用门控疑似写反（admin actor 事件仍投递）。
10. **TaskPool.Zips 从未初始化**（main.go:126 只传 svc+btDir）→ runCompress（tasks.go:603）临时 zip 落进程 CWD；CWD 不可写时压缩任务全灭。
11. **office.go Callback/saveCallbackBody 全静默**：保存失败仍回 DS error:0 且零日志 → 用户编辑可无声丢失。
12. **baidu errno 从不检查**：200+errno 业务错误被当成功（错误映射最弱）；Capabilities.Upload 与 CreateFile 恒失败矛盾。

### 中（功能缺陷/数据一致性）
13. downloadToTemp 缓存键不含策略/账号 → pan123 与 aliyun 跨策略同路径串内容；缓存永不失效/清理；并发竞写（pan123.go/aliyun.go）。
14. dlink.go 沿用 office.go 已淘汰的 `|` 分隔载荷 → 路径含 `|` 时 exp 解析失败→直链永不过期；:63 注释「0=永久」与代码（≤0 强制 24h）矛盾；Serve 不复查策略状态/属主禁用（最长 720h 有效）。
15. 配额判定第 4 份手抄（ownerQuotaPrecheck usershare.go:632 / quotaExceeded fs.go:592 / quotaWouldExceed upload.go:95 / commitQuotaCore fs.go:653）——判定式一致但未复用共享函数，正是 fs.go:588 注释警告的风险；离线/归档任务配额预检无组时跳过+提交非原子。
16. usershare UploadInit 缺 Capabilities().Upload/ReadOnly 检查；B13 锁检查位置与 upload.go 不同（改名前原名 vs 改名后新路径）。
17. fs.go:1181 ReadText 单次 Read 无循环 → 网络 reader 短读截断 2MB 内文本；fs.go:546-571 entryBytes 列目录出错静默返回部分和。
18. router.go:200 SaveToDrive 未挂 AppGate("share")（router.go:177 /fs/text 注释称需 AppGate 未挂）。
19. bt.go：setTaskMsg 把进度写进 Task.error 列；imported 在 CreateFile 前累加且 defer accountQuota 失败路径也执行（失败任务可能扣配额）。
20. notify store：运行中权限被收回时 watcher 不生效（回调只看 loaded）→ 轮询/SSE 不停持续 403。
21. SharedBrowser.vue:66 history 为普通数组 → canBack computed 永不失效 → 返回按钮恒禁用（实锤）。
22. CalendarCard.vue:22 `d===1?'初一'`：d 是公历日，任何月公历 1 日都显示「初一」（如 2026-12-01 实为农历十月廿二）；且与 WinDateBox.subOf 不一致（WinDateBox:46 注释却声称一致）。
23. WidgetsPanel taskState 映射漏 'skipped' → 小组件面板显示英文原文。
24. globalSearchTick 死信号：WinTaskBar:140/154、MacMenuBar:84、DeepinDock:90 都在 watch 但全仓无写入方；useShellHotkeys.ts:19 注释与代码矛盾（⌘+K 实际 ++ 的是 paletteTick:102）。
25. DeepinLauncher catIds 含 'music'，实际 id 为 'musicplayer' → 影音分类漏音乐播放器。
26. E2E 分享 CBC 无 MAC（无认证加密）；PBKDF2 主线程阻塞。
27. mobileBackup 先记游标再上传 → 失败文件永久跳过；ocrQueue 空文本图不写 done 游标 → 重传重识别；mediaPrep fetchWave/fetchSprite 重复请求同一 json。
28. admin：UserDialog:7 密码无 type=password 明文显示；UsersTab/SharesTab 无分页（100 上限静默截断）；DashTab:86 存储进度条分母硬编码 10GB（totalBytes 在手边未用）；PolicyToggle 不校验 status；PolicyDelete 不查 UserShare 引用；UserUpdate 可自我降权；Dashboard「最近 7 天新增用户」注释无实现；loadAll 注释「9 路并发」实为串行。
29. collect chunk 端点无 IP 限速（init/complete 有 30/min）。
30. push loadOrCreateVapid 密钥校验失败时静默换钥覆盖、无日志 → 旧订阅失效无感知。
31. auth：Refresh 无轮换/重用检测（旧刷新令牌 30 天可无限续期）；Register（auth.go:254）吞 issueTokens 错误可能返回 OK+空 token；totp.go:70-71 恢复码消费双重写库非原子（并发可双消费）；loginFails 计数永不清理+非原子。
32. AppEnabled 未知 key 默认 true + 匿名默认 true → 新 key 漏挂 AppGate 即无门控；appperm.go 注释称「全局开关含管理员」但代码 admin 分支提前 return true——全局开关实际管不住管理员；seed 只增不删（birdpaper 残留幽灵行）；web.go fs.Sub 失败静默 return（前端全 404 无告警）。
33. baidu List 无分页（>1000 项截断）；pan123 Mkdir 缓存字段 fileID/fileId 大小写不一致；DriverFor 持 s.mu 全程构造工厂（可能含 I/O）阻塞全局；跨根 Move 非原子；CreateFile 临时名固定 `.cp-part` 有并发踩踏窗口；AbortUpload 只认 sess.UserID（共享场景上传者无法取消）；versionPolicyOf KeepVersions=0 被当未设置回落默认 10；MigrateVersions 全量加载再内存过滤。
34. FileList :key="f.path" 缺 letter 后缀（FileGrid 有）→ 跨盘搜索重复 key 风险；menus.ts starItem 图标疑似反转（已收藏→'star'、未→'starFill'）；isExtractable 与 ARCHIVE_EXTS 口径不一致（txz/7z/rar 不可解压）；fileIcons.ts:29 'fileVidio' 拼写；tabs.spec 期望缺 contentMode:false（该用例应失败，未运行验证）。
35. SharePage 收集模式绕过 transfer 泵（无重试/续传、chunkSize 硬编码 4MB，与 AGENTS「不造轮子」约定有张力）；ContextMenu 子菜单无键盘导航；百度 URL 硬编码 3 处（useGlobalSearch:168、CommandPalette:137）；cont 的 received.includes O(n²)；cancel 无法中止在途 putChunk。
36. FilePickerHost saving 标志残留（「保存中…」永不显示）；bridge TEXT_EXT 含 'txtx' 疑笔误；ConnDialog 用原生 confirm()；WebAppHost postMessage '*' 且 URL 含 token（当前同源可接受）；stringEqual 非常数时间；Explorer 传 terminal 的 {policyId,path} props 被忽略（死参数）。
37. terminal：runSSH 退出码恒 0/1；sshfs.go FSUpload 无大小/配额上限；s3.go:197 `if u.Disabled` 死代码（:129 已过滤）；SigV4 不绑定请求体；s3fs.go:109 `err==gofakes3.ErrNoSuchBucket` 等值比较 vs policyFor 返回包装 BucketNotFound（需对 gofakes3 v1.2.0 源码确认）。
38. sw.js：注释引用不存在的 useShareInbox（实际 drainShareInbox）；manifest 的 title 字段被丢弃；add() 同毫秒冲突风险；cp_share schema 在 pwa.ts/sw.js 双处定义。
39. dialog.ts resolver 泄漏缺口；shareEncrypt >MAX_FILES 死代码（静默截断前 500）。
40. 其他：readability 按字节截断可切碎 UTF-8 且测试无断言；wallpaper.go:90 陈旧注释与 :53 实际矛盾；tags 同名查重依赖 DB collation、TagUpdate 无查重；MacMenuBar:111 三元两分支同值「访达/访达」；mobile.css `.mac-ctrl` 死选择器（mac 钮实为 .tl，44px 触控规则失效）；两桌面 'cp-close-window' 监听从不移除；MacLock 日期无年份；win.css 死 CSS（.w12-lb-text/.w12-news-card/.w12-search-item img）；ClockCard「秒针平滑扫动」注释无 transition 实际跳变；WinControl dark/lock 磁贴不关面板；session.user!/res.token!/THEMES.win12! 非空断言；DSEndpoint 把 DS JWT 密钥明文返回前端；SSRF 清单缺 240.0.0.0/4 与 IPv6 过渡段（磁力 tracker 仅建任务时查 DNS）；AppGate 拒绝返回 HTTP 200+body code 403 非标准；throttle take(n) n>bps 理论死循环；CLI 管理员密码 8 位 vs 网页 6 位口径不一；SQLite 回落部署下全文搜索 %/_ 关键字失效（MySQL 反斜杠转义生效）；ui.ts 名实不符（实为 ctxmenu/clip）；确认框 alert/原生/uiDlg 三风格混用；GET /tasks limit 50 无加载更多。

## 8. 仍需用户确认的疑点

1. **部署路径**：AGENTS.md 写 /www/wwwhdd/cloudpan，镜像内脚本指向 /www/wwwroot/yun.johngko.com——哪个是现行生产路径？AGENTS.md 是否应更新（连同 19→27 表、解压深度 ≤12、登出语义三处过时）？
2. **git 历史**：镜像无 .git，zcode 改动只能从注释推断。能否提供仓库访问以便 diff 核对「计划 vs 实际」？
3. **高危 bug 修复优先级**：§7 高severity 12 项是否要我出修复方案？特别是 pan123/aliyun/baidu 三个 driver——这三家云盘在生产是否实际在用（若在用，问题 1-5 是数据正确性级别）？
4. **TaskPool.Zips 未初始化**：生产进程 CWD 可写吗？若可写，压缩任务实际在用但临时文件落错位置；若不可写，压缩功能已全灭。
5. **contentsearch budget 不递减、system.go Rx/Tx 互换**：是否立即修（都是几行的改动）？
6. **update.go 砖化路径**：是否加校验和+保留 .bak 至新二进制验证通过后？
7. **webhook SSRF 缺口**：投递改走 ssrfHTTP 即可，是否修？
8. **E2E 分享 CBC 无 MAC**：属设计取舍还是遗漏？（改 GCM 会破坏已分享文件的兼容性，需要迁移策略。）
9. **Office Callback 静默**：至少加日志？还是修保存链路？
10. **死代码处置**：ImageViewer/PdfReader/ImageEditor、assets/wallpapers.ts WALLPAPERS、filelock 两死函数等——删除还是保留？
11. **transfer.spec 对 WIP 新逻辑零覆盖**、tabs.spec 一个应失败的用例：是否补测试？
12. **前端实锤小 bug**（SharedBrowser canBack 恒禁用、CalendarCard「初一」、WidgetsPanel skipped、globalSearchTick 死信号、DeepinLauncher 'music'）：是否一并修？
13. **admin 体验**（UserDialog 密码明文、列表无分页、DashTab 分母硬编码）：是否修？
14. **认证策略**：Refresh 无轮换/重用检测、无服务端登出端点——是有意简化还是待补？
15. **s3fs.go:109 的 gofakes3 错误等值比较**：需要拉 gofakes3 v1.2.0 源码确认 ErrNoSuchBucket 是否被包装——我可以查，但会引入外部依赖信息，是否允许？