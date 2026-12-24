# CloudPan 代码重读报告 01：基础设施与数据模型

重读日期：2026-12-14。依据：本地镜像磁盘文件（`C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r`），未访问网络/远程。行数以 read 工具实测为准。

## 0. 文件总览（实测行数）

| 文件 | 实测行数 | 任务书约数 | 差异 |
|---|---|---|---|
| server/go.mod | 170 | — | — |
| server/main.go | 158 | ~158 | 一致 |
| server/internal/config/config.go | 58 | ~50 | 略增 |
| server/internal/dto/dto.go | 49 | ~40 | 略增 |
| server/internal/model/model.go | **787** | ~630 | **+157 行，明显增长** |
| server/internal/model/appstate.go | 53 | ~45 | 略增 |
| server/internal/model/appperm.go | 85 | 新文件 | 与描述一致（应用权限） |
| server/internal/web/web.go | 114 | ~100 | 略增 |
| server/internal/apps/manifest.go | 62 | ~52 | 略增 |

---

## 1. server/go.mod（170 行）

- **模块名**：`cloudpan`（非 URL 形式，纯本地模块名）；**go 1.27.0**。
- **直接依赖（22 个，require 块 L5-28）**：
  - Web/框架：`gin-gonic/gin v1.12.0`、`gorilla/websocket v1.5.0`
  - ORM/数据库：`gorm.io/gorm v1.31.2`、`gorm.io/driver/mysql v1.6.0`、`go-sql-driver/mysql v1.8.1`、`glebarez/sqlite v1.11.0`（纯 Go SQLite，GORM 驱动；底层 `glebarez/go-sqlite v1.21.2` → `modernc.org/sqlite v1.23.1` 均为 indirect）
  - 认证：`golang-jwt/jwt/v5 v5.3.1`、`pquerna/otp v1.5.0`（TOTP）、`golang.org/x/crypto v0.58.0`（bcrypt）
  - 网盘/压缩：`mholt/archives v0.1.5`、`bodgit/sevenzip v1.6.5`、`ulikunitz/xz v0.5.15`、`anacrolix/torrent v1.61.0`（BT 离线下载，连带大量 pion/webrtc、quic-go、anacrolix/* indirect 依赖）
  - S3/WebDAV：`johannesboyne/gofakes3 v1.2.0`、`pkg/sftp v1.13.11`、`creack/pty v1.1.24`（终端）
  - 其他：`pdfcpu/pdfcpu v0.16.3`（PDF 工具箱）、`shirou/gopsutil/v3 v3.24.5`（系统监控）、`golang.org/x/image|net|sys|text`
- **疑点**：
  - `go 1.27.0`——非常新的 Go 版本指令（与依赖里 2026 年时间戳的 pseudo-version 一致，说明依赖近期大量升级）。
  - indirect 依赖里有 `stretchr/testify`、`go.opentelemetry.io/otel`、`go.mongodb.org/mongo-driver/v2`、`zombiezen.com/go/sqlite`、`go.etcd.io/bbolt` 等，均为传递依赖（torrent/gofakes3 等引入），项目本身不直接 import。
  - go.mod 中无任何 `replace`/`exclude` 指令。

## 2. server/main.go（158 行）

- **职责**：进程入口。子命令分发、驱动工厂注册、中间件装配、路由组装、显式 listener（自更新用）。
- **导出接口**：无（package main）。内部函数：
  - `fsService(cfg *config.Config) *fscore.Service`（L25-44）：注册 5 个驱动工厂——`local`（管理员走 `fscore.NewAdminLocalView(p.RootPath, fscore.UserDirOf(u))`；普通用户 `filepath.Join(p.RootPath, fscore.UserDirOf(u))` 实现每用户隔离子目录，对应 AGENTS.md「本地盘按用户隔离」不变量）、`pan123`/`aliyun`/`baidu`/`tianyi`（云盘忽略用户参数 `_ *model.User`）。返回 `fscore.NewService(cfg.Sub("upload_tmp"), cfg.Sub("recycle"), cfg.Sub("thumbs"), cfg.Sub("ziptmp"))`。
  - `runResetAdmin()`（L47-63）：`cloudpan reset-admin <新密码>`，密码至少 8 位否则退出码 1；调 `handler.ResetAdminPassword(newPass)`。
  - `runRenameAdmin()`（L66-82）：`cloudpan rename-admin <新用户名>`；调 `handler.RenameAdminUsername(newName)`。
- **main() 流程（L84-158）**：
  1. 子命令拦截（reset-admin / rename-admin 后 return）。
  2. `config.Load()` → `model.InitDB(cfg.DataDir)` → `model.LoadAppCache()` → `handler.StartSystemMonitor()`（NAS 监控采样）→ `handler.StartDSHealthChecker()`（多 Document Server 健康检查，注释标 60s）→ `gin.SetMode(gin.ReleaseMode)`。
  3. **CP_TRUSTED_PROXIES**（L105-120）：逗号分隔 CIDR/IP 白名单，`r.SetTrustedProxies(proxies)`；配置无效时 log 告警并回退不信任；未设置时显式 `SetTrustedProxies(nil)`（默认不信 XFF，防伪造 IP 绕过限速）。与任务书描述一致。
  4. 中间件：`middleware.AccessLogger("t","token","st","pt")`（日志脱敏参数名与 AGENTS.md 一致）+ `gin.Recovery()` + `middleware.SecurityHeaders()`；`r.MaxMultipartMemory = 64 << 20`（64MB，魔法数字）。
  5. 组装：`handler.SiteHandler{Cfg, Fs, ZipTmp}` → `handler.InitTaskPool(site.Fs, cfg.Sub("bt_tmp"))` → `handler.Setup(r, cfg, site)` → `handler.RegisterDav(r, site.Fs)` → `handler.RegisterS3(r, site)` → `web.Register(r)`。与任务书描述一致（5 个驱动工厂、显式 listener、Setup/RegisterDav/RegisterS3/web.Register 均核实存在）。
  6. **显式 listener**（L132-138）：`net.Listen("tcp", ":"+cfg.Port)` 而非 `r.Run`，注释说明供系统更新 `syscall.Exec` 继承 FD 表；`handler.SetUpdateListener(ln)` 持引用以便 exec 前关闭。
  7. `http.Server` 超时：ReadHeaderTimeout 30s、ReadTimeout 30min、IdleTimeout 5min；**刻意不设 WriteTimeout**（保护 SSE/通知长连接，注释明确）。
  8. `Serve(ln)` 出错时：`errors.Is(err, net.ErrClosed)` → 视为更新自重启，log 后 `time.Sleep(10 * time.Second)` 给 exec 留接管时间再 return；否则 `log.Fatalf`。
- **异常点**：
  - 子命令分支在 `config.Load()` 之前各自调 `config.Load()`+`model.InitDB`，与主路径重复但无害。
  - `runResetAdmin`/`runRenameAdmin` 不校验 `os.Args` 之外的参数（多余参数被忽略）。
  - Sleep(10s) 是经验值魔法数字；若 exec 失败（更新回滚），进程静默退出无进一步处理。
  - 无 graceful shutdown 信号处理（依赖 listener 关闭路径）。

## 3. server/internal/config/config.go（58 行）

- **职责**：环境变量→运行配置；数据目录与 JWT/签名密钥管理。
- **导出**：
  - `type Config struct { Port string; DataDir string; Secret []byte; PublicURL string; PublicURLOverridden bool }`
  - `func Load() *Config`：`CP_PORT`（默认 `"18322"`，与 AGENTS.md 一致）；`CP_DATA`（默认 `./data`，转绝对路径，`MkdirAll 0o755`）；`CP_PUBLIC_URL` 显式设置时 `PublicURLOverridden=true`，否则 `http://localhost:<port>`；**secret.key**：读 `DataDir/secret.key`，存在且 ≥32 字节则直接用，否则 `crypto/rand` 生成 32 字节写盘（0o600）。
  - `func (c *Config) Sub(name string) string`：`DataDir/name` + MkdirAll，返回路径。
- **依赖**：仅标准库。被 main.go、handler 等广泛使用。
- **异常点**：
  - `Secret` 读取只判 `len(b) >= 32`，>32 字节的旧文件会整段当密钥用（无截断/哈希归一）——不算 bug 但不严谨。
  - `filepath.Abs` 失败时静默回落相对路径（L29-31），几乎不可触发。
  - **数据库方言配置（CP_DB/CP_MYSQL_*）不在本文件**——由 model.go 直接读环境变量（见 §5）。config 层对 MySQL 零感知，属分层不一致点。
  - 无配置校验/日志（端口格式、DataDir 可写性均不检查）。

## 4. server/internal/dto/dto.go（49 行）

- **职责**：统一 API 响应与分页契约。
- **导出**：
  - `type R struct { Code int; Msg string; Data interface{} }`（json: code/msg/data,omitempty）
  - `func OK(c *gin.Context, data interface{})`：HTTP 200 + `{code:0,msg:"ok"}`
  - `func Fail(c *gin.Context, code int, msg string)`：HTTP 200 + 业务错误码
  - `func FailHTTP(c *gin.Context, httpCode int, msg string)`：真实 HTTP 状态码 + `code:-1`
  - `type PageIn struct { Page, Size int; Keyword string }`（form 绑定）；`func (p *PageIn) Normalize() (offset, limit int)`：page<1→1；size<1 或 >200→20（**上限 200 为魔法数字**）；返回 `(page-1)*size, size`
  - `type PageOut struct { Total int64; Items interface{} }`
- **异常点**：`Fail` 一律 HTTP 200（前端按 code 分支），`FailHTTP` 一律 code:-1——两种错误风格并存，需 handler 层自觉选择。Normalize 对 size>200 直接压回 20 而非 200（钳制语义可商榷）。

## 5. server/internal/model/model.go（787 行）★核心

### 5.1 导出符号

- `var DB *gorm.DB`（全局单例，全包依赖）
- `func InitDB(dataDir string)`；`func DbType() string`（内部 `var dbType string`）
- `const GuestUsername = "guest"`；`func IsGuestUser(u *User) bool`
- `func IsValidAdminUsername(s string) bool`（字母/数字/`_`/`-`，2-32 位）
- `func BackfillHashCopies()`（升级回填，见下）
- 各模型结构体方法：`(g *UserGroup) PolicyIDList() []uint`、`CanUsePolicy(pid uint) bool`、`(p *Policy) Opts() PolicyOptions`、`(s *UploadSession) ReceivedList() []int`、`(s *Share) Available() bool`
- `type PolicyOptions map[string]string`

### 5.2 GORM 模型全清单（AutoMigrate L592-594 共 **27 个结构体 = 27 张表**）

**⚠️ 表数核实：AGENTS.md 声称「19 张表」，磁盘实际 AutoMigrate 27 个模型 → 27 张表，差 8 张（文档过时）。** 按声明顺序：

| # | 结构体 | 默认表名 | 关键字段/要点 |
|---|---|---|---|
| 1 | User | users | Username uniqueIndex；PasswordHash/WebdavPasswordHash(bcrypt, json:"-")；Role(admin\|user)；GroupID；QuotaMB(<0 随组/0 不限/>0 专属)；AppPerms JSON(size:512)；TokenVer(改密+1 废旧 JWT)；TOTPSeed(enc:v1 密封)/TOTPEnabled/TOTPRecovery(sha256 hex 数组)；S3Key `*string` uniqueIndex（**指针是修复**：旧版非空 string+默认 '' 导致第二个无 S3 账号建号撞 MySQL 1062，注释明确记载）；S3Secret(密封)/S3Scope(rw\|ro) |
| 2 | UserGroup | user_groups | Name uniqueIndex；QuotaMB(默认 10240，-1 不限)；AllowShare/AllowWebdav/AllowArchive/AllowOffline；ShareAllowDownload；ReadOnly(只读组)；DownloadSpeedKB；RecycleRetentionDays；KeepVersions(默认 10)；VersionRetentionDays；AllowedPolicyIDs JSON；AppPerms JSON；IsDefault |
| 3 | Policy | policies | Letter uniqueIndex(虚拟盘符)；Type(local\|builtin\|pan123\|aliyun\|baidu\|tianyi)；RootPath；Options JSON json:"-"(云盘 token)；Status(active\|error\|disabled)+StatusMsg；ReadOnly(内置资源库双防线)；QuotaBytes(0=自动 statfs)；TotalBytes `gorm:"-"`(按请求算不落库) |
| 4 | FileHash | file_hashes | Hash sha256 uniqueIndex；SourcePath(首份存活副本)；RefCount(0 时整条删除)——秒传台账索引侧 |
| 5 | FileHashCopy | file_hash_copies | Hash index；PhysPath uniqueIndex——每物理副本一行，最后一副本消失才删索引（百度语义） |
| 6 | UploadSession | upload_sessions | ID string(40) 主键；OwnerID(共享盘上传落盘属主)；ChunkSize/TotalChunks/Hash；Received JSON []int；Status(uploading\|merging\|completed\|aborted)；ShareToken(文件收集匿名上传绑定) |
| 7 | Share | shares | Token uniqueIndex(40)；PasswordHash；ExpiresAt；RemainDownloads(-1 不限)；AllowEdit(默认 true)；CollectOnly(收集模式)；Encrypted+EncSalt(E2E 分享，PBKDF2 派生 AES，服务端只见密文)；Views/Downloads |
| 8 | RecycleItem | recycle_items | UserID(删除者)/OwnerID(文件属主，退款回退)；OrigPath/TrashPath |
| 9 | UserStar | user_stars | 收藏；IsDir 默认 true |
| 10 | UserShare | user_shares | TargetType(user\|group\|all)；Perm(ro\|rw)；Views/Downloads 审计计数 |
| 11 | FileVersion | file_versions | Version 从 1 起；PhysicalPath(.versions/)；Operator |
| 12 | Task | tasks | Type(offline\|compress\|decompress\|transfer)；Status(queued\|processing\|error\|canceled\|finished)；Progress 0-100；Props JSON |
| 13 | UpdateLog | update_logs | From/To/URL/Bytes/Status(success\|failed)——系统更新记录 |
| 14 | Notification | notifications | Type(task\|quota\|system)；Cleared 软清除(管理员可审计)；注释：每用户最多 200 条由 emitter 裁剪 |
| 15 | UserSetting | user_settings | UserID+Key index，Value text——用户 KV 设置 |
| 16 | SiteSetting | site_settings | Key 主键(64)，Value text——站点 KV 设置 |
| 17 | AuditLog | audit_logs | UserID/Username/Action(index)/Detail/IP |
| 18 | SystemApp | system_apps | Key 主键；Enabled 默认 true；Version——应用中心开关表 |
| 19 | FileTag | file_tags | UserID index；Name+Color(#rrggbb 默认 #3b91d8) |
| 20 | FileTagging | file_taggings | 复合索引 idx_tagging_obj(UserID,PolicyID,Path)；Name/IsDir 冗余(聚合免回源) |
| 21 | RecentOpen | recent_opens | 复合唯一 idx_recent_obj(UserID,PolicyID,Path)；OpenedAt |
| 22 | ApiToken | api_tokens | KeyHash sha256 uniqueIndex(库内只存哈希)；Prefix(cpt_xxxx 展示)；Scopes(rw\|ro)；ExpiresAt nil=永久；改密 TokenVer+1 **不影响** API 令牌 |
| 23 | FileText | file_texts | 全文检索懒索引：复合唯一 idx_ft_obj(PolicyID,Path)；Text longtext(截断 256KB)；ModTime unix ms(size+modtime 一致=内容未变)；只索引本地盘 |
| 24 | Webhook | webhooks | UserID=0 全局钩子；URL/Secret/Events JSON/PathRegex/Enabled |
| 25 | WebhookDelivery | webhook_deliveries | 持久化投递队列：Status(pending\|delivered\|failed)、Attempts、NextTry index——重启续投 |
| 26 | PhotoExif | photo_exifs | 复合唯一 idx_pex(UserID,PolicyID,Path)——**唯一键必须含 UserID**(本地盘按用户隔离虚拟路径)；ShotTime EXIF 原串 |
| 27 | PushSub | push_subs | 复合唯一 idx_pushsub(UserID,Endpoint)；P256dh/Auth——Web Push 订阅 |

（无模型定义于其他被迁移文件；appperm.go/appstate.go 只复用 User/UserGroup/SystemApp。）

### 5.3 InitDB 与方言切换（L564-603）

- `dbType = strings.ToLower(TrimSpace(os.Getenv("CP_DB")))`，空→`"sqlite"`；**非 "mysql" 一律走 SQLite**（无其他方言分支）。
- **MySQL 分支**（`openMySQL` L528-562）：`CP_MYSQL_DSN` 优先（完整 DSN 覆盖）；否则 `CP_MYSQL_HOST`(默认 127.0.0.1)/`CP_MYSQL_PORT`(3306)/`CP_MYSQL_USER`/`CP_MYSQL_PASSWORD`/`CP_MYSQL_NAME`(默认 cloudpan)，用 `gomysql.Config` 结构化构造 DSN（避免密码特殊字符转义问题；utf8mb4_unicode_ci、ParseTime、Loc=Local、连接/读写超时 10s/60s/60s、AllowNativePasswords）。打开后设连接池 MaxOpen 50 / MaxIdle 10 / ConnMaxLifetime 1h（注释：长驻高并发 IO 负载）。
- **SQLite 分支**：`glebarez/sqlite`（纯 Go）打开 `DataDir/cloudpan.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)`——WAL 与 AGENTS.md 一致。
- 失败 `log.Fatalf`；成功设全局 `DB`，log「数据库类型: %s」（即 start.sh 验证用的日志行）。
- **迁移后一次性回填**：`quotaColNew := !HasColumn(&User{}, "quota_mb")` 在 AutoMigrate **之前**判定；迁移后若新列则 `quota_mb IS NULL OR =0 → -1`。注释解释：SQLite 加列把存量行填 0(=不限量)，须回填 -1(=随组)。⚠️ 语义 caveat：0 本意是「不限量」，回填把「显式不限量」与「加列默认 0」混同，但仅在列首次新增时执行一次，风险可接受。
- `BackfillHashCopies()`（L163-181）每次启动执行：SourcePath 空/文件不存在/大小不符 → 删索引行自愈；否则无副本行时补一行 FileHashCopy。全表扫描，表大时是启动开销点。

### 5.4 seed(dataDir)（L665-787）完整逻辑

1. **用户组**：`UserGroup` 计数=0（全新部署）→ 建「默认用户组」(QuotaMB 10240、AllowShare/Webdav/Archive/Offline 全 true、IsDefault、AppPerms=`{"terminal":false}`——终端默认禁用是安全加固) + 建「访客」组(`visitorGroupProfile()`)。
   计数>0（存量部署）→ **绝不覆盖访客组任何字段**（注释记载历史 bug：旧版每次启动幂等刷新访客组画像，把管理员改动静默还原，即「访客权限改不了」根因；未来升级画像须写一次性迁移，禁止恢复启动期覆盖）。只做：① 把访客组 ID 写入 `site_settings[visitor_group_synced]` 标记（组改名后按名查找失配的兜底；解析顺序=标记优先、按名「访客」回退）；② 默认组 AppPerms 缺 `terminal` 键时幂等补 `false`（已显式设置的尊重管理员）。
2. **管理员账号**（User 计数=0 时）：用户名优先 `CP_ADMIN_USER`（start.sh 初始化向导写入），经 `IsValidAdminUsername` 白名单校验，非法回落 `admin` 并 log；密码优先 `CP_ADMIN_PASSWORD`（须 ≥8 位），否则随机生成 `"admin"+randomToken(8)`（16 位 hex）——**随机密码仅打印一次启动日志**，env 密码不打日志。GroupID 取 IsDefault 组。
3. **游客账号**（幂等，每次启动检查）：`visitorGroupID()` 非 0 且无 `guest` 用户时，建 Username=guest、密码 `randomToken(16)`（32 hex，不可知）、Role=user、QuotaMB=-1、组=访客组。登录只经 /auth/guest；自管理由 middleware.GuestReadOnly 拦截。
4. **站点默认设置**（SiteSetting 计数=0 才种）：site_name=「CloudPan 网盘」、register_open=false、register_invite_code=""、onlyoffice_url=""、onlyoffice_jwt=""、webdav_enabled=true、announcement=""、guest_login=true、site_theme=win12（与 AGENTS.md「未知主题回落 win12」呼应）。
5. **默认存储策略预置**（`default_policies_seeded` 标记只做一次）：Policy 计数=0 时建 C/D/E 三个本地盘（RootPath=`dataDir/storage/{c,d,e}`，MkdirAll，标称 QuotaBytes C=200G/D=1000G/E=500G，CreatedBy=首个 admin ID）；已有策略的部署只落标记不触碰。
6. **SystemApp 补种**：遍历 `apps.Manifest`——表中无该 key → 按 `def.DefaultEnabled` 创建；已有 → **只更新 Version 字段，绝不覆盖 Enabled**（管理员启停状态跨升级保留）。

### 5.5 其他要点

- `hashPwd`=bcrypt DefaultCost；`randomToken(n)`=crypto/rand→hex(2n 字符)。
- Share.Available()：过期或 RemainDownloads==0 不可用（-1 不限；负数其他值未防护）。
- Policy.TotalBytes 用 `gorm:"-"` 表达「计算字段不落库」。
- 无软删除（未用 gorm.DeletedAt）；无外键约束（GORM 标签均无 references，关联靠 ID 字段+应用层）。

## 6. server/internal/model/appstate.go（53 行）

- **职责**：SystemApp 功能开关的进程内读缓存。
- **导出**：`var ErrAppUnknown`；`func LoadAppCache()`（启动全量读 SystemApp→map）；`func AppEnabled(key string) bool`（**未知 key 默认启用**，向前兼容清单外功能）；`func SetAppEnabled(key, on bool) error`（DB Updates + 缓存同步；RowsAffected==0 → ErrAppUnknown）。
- **并发**：`sync.RWMutex` 保护 map；读多写少。
- **异常点**：`SetAppEnabled` 的 SQL 用反引号 `` `key` ``（MySQL 风格）——SQLite 恰好也接受反引号标识符，故两方言都能跑，但属方言耦合写法；`LoadAppCache` 忽略 Find 错误（DB 未初始化时静默空缓存→AppEnabled 全 true）。

## 7. server/internal/model/appperm.go（85 行，新文件）

- **职责**：应用级权限三级解析。文件头注释声明优先级：**全局开关(SystemApp) > 用户个人覆盖(User.AppPerms) > 用户组(UserGroup.AppPerms) > 默认允许**；只存显式设置键，键缺失=继承下一级；个人层可双向覆盖组层。
- **导出**：`ParseAppPerms(s string) map[string]bool`（空/非法→空 map，Unmarshal 错误吞掉）；`AppPermsJSON(m) string`（空 map→空串=「未设置」语义）；`InvalidateAppPermCache(groupID uint)`（保存用户组时调用）；`AppAllowed(key string, u *User) bool`。
- **内部**：`appPermGroupCache sync.Map`（groupID→map）；`groupAppPerm(groupID)` 查库带缓存，groupID==0 或查组失败返回 (nil,false) **不缓存**（失败组每次重查——轻微性能点，也意味着删组后缓存自动失效正确）。
- **AppAllowed 逻辑（L63-85）**：① `u.Role=="admin"` → **直接 true**；② `!AppEnabled(key)`（全局开关）→ false；③ u==nil（匿名/公开分享）→ true；④ 个人 AppPerms 显式键优先；⑤ 组权限显式键；⑥ 默认 true。
- **⚠️ 注释与代码矛盾（重要疑点）**：文件头 L13 写「管理员不受组/个人限制（**全局开关对所有人生效，含管理员**）」，但代码里 admin 分支在 AppEnabled 检查**之前** return true——实际行为是**全局开关对管理员也不生效**（函数自身注释 L61「管理员不受全局开关与组/个人权限约束」与代码一致，与文件头矛盾）。三处注释两处说一套。需产品层确认意图：若全局开关应压制管理员（如紧急下线 terminal），当前代码做不到。
- 依赖：仅本包 DB/User/UserGroup + encoding/json + sync。被 middleware/appgate（据 AGENTS.md「三级应用门」）与 handler 调用。

## 8. server/internal/web/web.go（114 行）

- **职责**：`//go:embed all:dist` 嵌入前端构建产物，挂到 gin NoRoute，SPA fallback。
- **导出**：`func Register(r *gin.Engine)`。
- **逻辑**：`fs.Sub(distFS,"dist")` 失败静默 return（不注册任何路由——dist 缺失时服务照常起但前端全 404，无告警，异常点）。NoRoute 内：路径前缀 `/api`、`/dav` → JSON `{code:404,msg:"接口不存在"}`（防 SPA fallback 吞接口 404）；目录路径（尾 `/`）优先 `<dir>index.html`（对齐 http.FileServer 目录索引，如 /vendor/drawio/）；文件存在 → `serveAsset`；否则 SPA 兜底 `index()`。
- **缓存策略**（setCacheHeaders）：`assets/` → `public, max-age=31536000, immutable`（Vite 内容哈希）；`fonts/ vendor/ icons/ wallpapers/ excalidraw-assets/ webapps/` → 1 天 max-age + Last-Modified 协商；index.html → `no-cache`。
- **serveAsset**：Open 失败回落 index（SPA）；非 ReadSeeker → 500；`http.ServeContent` 处理 Range/304。
- **安全**：embed FS 天然拒绝 `..` 穿越；`trimSlash("/")`→index.html。无 Content-Type 显式设置（ServeContent 按扩展名 sniff，embed Stat 无 Mode 时可能回落 application/octet-stream——对 html/js 依赖扩展名判断，一般正确）。
- **异常点**：`fs.Sub` 错误静默吞掉；`index()` 中 index.html 不存在时提示「前端资源未构建」——构建产物 .keep 占位存在但空 dist 时会走到这。

## 9. server/internal/apps/manifest.go（62 行）

- **职责**：SystemApp「已内置」清单（应用商店数据源 + seed 补种源 + AppGate 门控 key 字典）。包注释：新增功能 = 此处登记 + 路由挂 `middleware.AppGate(key)`。
- **导出**：`type Def struct { Key, Name, Icon, Desc, Version string; DefaultEnabled bool }`——**DefaultEnabled 带 `json:"-"` 不序列化**（默认启停意图只进 seed，不下发前端）；`var Manifest = []Def{...}`；`func Find(key string) *Def`（线性扫描，未命中 nil）。
- **清单共 31 项**：app_center、offline_http、bt、webdav、office、archive_view、mindmap、whiteboard、flowchart、image_editor(v2.0)、pdf_reader(v2.0)、pdf_toolbox、thumbnail、version、notify、global_search、storage_analysis、share、usershare、browser、system_monitor、terminal(**唯一 DefaultEnabled:false**，v2.0)、speedtest、music_player、picasa、epub_reader、code_editor、svg_editor、eml_viewer、photopea、cad_viewer。
- 注释记载：music_player/picasa 为「v9os 商店移植」批次 1，epub/code/svg/eml 批次 2，photopea/cad 批次 3；birdpaper（小鸟壁纸）已下线（与壁纸中心重复+依赖第三方 API，system_apps 旧行留部署方清理）——**seed 只补种不删除，故旧库可能残留 birdpaper 行**（AppEnabled 对未知 key 默认 true 不受影响，但应用中心若按表驱动展示会显示幽灵项——疑点，取决于 handler 是否按 Manifest 过滤）。
- AGENTS.md 提到海报应用已下线（2026-09-19），Manifest 中确无 poster 相关项，一致。

## 10. 组内调用关系与外部接口点

```
main.go ─→ config.Load() ─→ Config.Sub()
       ─→ model.InitDB(dataDir) ─→ openMySQL / glebarez sqlite
       │        └─→ AutoMigrate(27 模型) → BackfillHashCopies → seed(dataDir)
       │               └─→ apps.Manifest（补种 SystemApp）
       │               └─→ ParseAppPerms/AppPermsJSON（appperm.go，组权限幂等补 terminal:false）
       ─→ model.LoadAppCache()（appstate.go）
       ─→ fsService(cfg)：fscore.RegisterDriver ×5 + driver.New{Pan123,Aliyun,Baidu,Tianyi}
       ─→ middleware.AccessLogger/SecurityHeaders；handler.Setup/RegisterDav/RegisterS3/
          InitTaskPool/StartSystemMonitor/StartDSHealthChecker/SetUpdateListener/
          ResetAdminPassword/RenameAdminUsername；web.Register(r)
appperm.go：AppAllowed ←(middleware/appgate)；InvalidateAppPermCache ←(handler 保存用户组)
appstate.go：AppEnabled ← appperm.AppAllowed / appgate；SetAppEnabled ← handler 应用中心
web.go：仅依赖 gin + embed；manifest.go 零依赖（纯数据）
dto.go：仅 gin；被 handler 层使用
```

**与外部模块接口点**：model 是唯一持有全局 `DB` 的包；fscore（驱动注册表/Service）、driver（4 云盘）、handler（路由+运维函数）、middleware（AccessLogger/SecurityHeaders）、apps（清单）均在 main 装配点交汇。config 与 model 之间**无直接依赖**（方言配置绕过 config 层）。

## 11. 改动痕迹（新近加入/风格观察）

- **model.go 从文档口径 ~630 行涨到 787 行**：新增部分集中在 User 的 TOTP(A3)/S3(C1) 字段、FileText、UserShare、FileVersion、Webhook/WebhookDelivery(B16)、PushSub(B9)、PhotoExif(C3)、SystemApp、seed 的访客组同步标记与默认策略预置——带字母编号注释（A3/C1/B16/B9/C3）表明是分批功能迭代加入。
- **appperm.go 是新文件**（任务书确认），风格与 model 一致（密集中文注释+防御性回落），但存在文件头注释与代码矛盾（§7）。
- **两处「bug 修复史」注释**（S3Key 指针 1062 修复、访客组启动期覆盖修复）写法详细，属近期修复痕迹；visitor_group_synced 标记机制明显晚于按名查找。
- 注释质量整体高（解释 why 而非 what），未见 TODO/FIXME 标记（9 个文件中零个）。
- 风格无突变：统一 tab 缩进、中文注释、`log.Printf("[CloudPan] ...")` 前缀一致。

## 12. 疑点列表（按严重度）

1. **appperm.go 文件头注释与代码矛盾**：注释称全局开关对管理员生效，代码 admin 分支绕过 AppEnabled 直接放行。若属有意（管理员全量豁免），头注释应改；若属 bug，紧急下线功能时管理员不受控。（L13 vs L64-66）
2. **AGENTS.md「19 张表」过时**：实际 27 张（差 8：约对应 FileHashCopy/UserShare/FileVersion/FileTag/FileTagging/RecentOpen/ApiToken/FileText/Webhook/WebhookDelivery/PhotoExif/PushSub 中后期加入者）。文档需更新。
3. **seed 补种 SystemApp 只增不删**：birdpaper 等已下线功能在存量库残留 system_apps 行；应用中心展示若以表为准会出现幽灵项（需查 handler 是否按 Manifest 交集过滤——不在本组文件范围）。
4. **quota_mb 回填语义混同**：列新增时把 0(不限量)一律改 -1(随组)，无法区分曾显式设 0 的用户；仅一次性，影响面小但值得记档。
5. **web.Register 的 fs.Sub 失败静默 return**：dist 损坏时服务「看似正常」但前端全 404，无日志告警。
6. **groupAppPerm 失败不缓存**：无效 groupID 每次请求查库（AppAllowed 热路径），恶意/脏数据 GroupID 可造成重复查询放大。
7. **AppEnabled 未知 key 默认 true** + **AppAllowed 匿名(u==nil)默认 true**：两处「默认放行」叠加，新 manifest key 忘记挂 AppGate 时等于无门控（安全依赖开发自觉，与 AGENTS.md 红线「新增写接口必须挂 AppGate」互相印证）。
8. **Share.RemainDownloads 仅判 ==0**：负数（除 -1 语义外的意外负值）会被当可用。
9. **main.go MaxMultipartMemory=64MB、Sleep(10s)、ReadTimeout 30min** 等魔法数字（注释已解释大半，风险低）。
10. **dto.Fail 与 FailHTTP 双轨**、**PageIn.Normalize 超 200 压回 20**：契约小瑕疵，前端需适配。
11. **config 层不含 DB 配置**：CP_DB/CP_MYSQL_* 由 model 直读环境变量，配置分散两处（config.go 与 model.go），运维排障时容易漏看（AGENTS.md 也侧面印证：裸启二进制回落 SQLite 的事故根源）。
12. **go.mod `go 1.27.0`**：构建环境须匹配极新工具链；indirect 依赖树庞大（torrent/pion/quic 全家桶），单二进制体积与供应链面较大（设计使然，非缺陷）。

—— 报告完（be-infra 子代理，2026-12-14）