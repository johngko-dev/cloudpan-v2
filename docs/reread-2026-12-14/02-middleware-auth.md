# CloudPan 代码重读报告 02 —— 中间件与认证授权

- 重读日期：2026-12-14；依据：本地镜像磁盘文件（`C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r`）
- 范围：`server/internal/middleware/` 5 文件 + `server/internal/handler/` 8 文件（auth/totp/tokens/secrets/ssrf/throttle/util）
- 行数以磁盘实测为准（与任务书约数略有出入，已在各节标注）

---

## 一、middleware 包

### 1. server/internal/middleware/auth.go（实测 251 行）

**职责**：JWT 签发/解析、API 令牌（`cpt_` 前缀）鉴权、登录态注入、管理员门、用户组缓存、审计日志。

**对外接口**：
- `type Claims struct { UID uint; Role string; Ver uint; Kind string; jwt.RegisteredClaims }`（L18-24）
- 常量 `TokenKindAccess = "access"`、`TokenKindRefresh = "refresh"`（L30-33）
- `MakeToken(uid uint, role, kind string, ver uint, secret []byte, ttl time.Duration) (string, error)`（L35）——HS256，带 ExpiresAt/IssuedAt
- `ParseToken(tokenStr string, secret []byte) (*Claims, error)`（L41）
- `Auth(secret []byte) gin.HandlerFunc`（L90）——核心鉴权中间件
- `CurrentUser(c *gin.Context) *model.User`（L150）——nil 安全，未挂载/类型不符均返回 nil
- `AdminOnly() gin.HandlerFunc`（L159）——非 admin 返回 403（`dto.Fail`）
- `InvalidateGroupCache()`（L224）、`GroupOf(c) *model.UserGroup`（L231）、`Audit(c, action, detail string)`（L245）
- 私有：`apiTokenAuth(raw string) (*model.ApiToken, *model.User)`（L64）、`groupByID`/`defaultGroup`（L189/L206）

**关键逻辑**：
- **Auth 三种载体**（L90-146）：① `Authorization: Bearer` 头；② 无头时回退 `?t=` 查询参数（拼成 `Bearer ` + t，供 img/video/a 直链）；③ token 以 `cpt_` 前缀区分 API 令牌分支（与 JWT 互斥）。
- **API 令牌**：库内只存 SHA-256（`key_hash` 索引），呈现值哈希比对；检查 `ExpiresAt`、用户存在且未禁用；`Scopes == "ro"` 时非 GET/HEAD/OPTIONS 一律 403（L110-117）；`LastUsedAt` 写库经 `apiTokenUseMu` + map 节流 ≥60s 一次（L58-61、L77-83），防每请求一行 UPDATE。**改密（TokenVer+1）不影响 API 令牌**——注释明确这是应用专用密码的通用语义（rclone 无法跟随改密轮转），撤销走令牌管理页。
- **TokenVer 校验**（L138-142）：`user.TokenVer != claims.Ver` → 401「登录状态已失效」。存量令牌无 ver 字段解析为 0，与默认 TokenVer 一致（注释 L138）。
- **Kind 校验**（L128-132）：`claims.Kind == TokenKindRefresh` 的令牌不得当访问令牌用（401「令牌类型错误」）；**空 kind = 存量访问令牌，兼容放行**。设计目的（L26-29 注释）：泄露的访问令牌无法续成新的长期刷新令牌。
- **用户组缓存**（L175-228）：`groupCache map[uint]groupCacheEntry`，TTL 30s（`groupCacheTTL`，L187）；哨兵键 0 = 默认组（`is_default=true` 查询结果缓存在 key 0）；`InvalidateGroupCache` 整表清空，由 admin.go 三处调用（admin.go:249/268/286）。`GroupOf` 逐级回落：用户组 → 默认组 → 空 `UserGroup{}`（保证非 nil）。
- **Audit**（L245-251）：用户缺失静默跳过；写 `model.AuditLog`（含 ClientIP）。

**异常点/疑点**：
- `apiTokenUseAt` map 只增不减：令牌撤销后其 LastUsedAt 条目残留（uint 键，量级小，属轻微泄漏）。
- `groupByID` 对 DB 查询失败**不缓存负结果**（L197-199 直接 return false），组记录缺失时每请求都打一次 DB——缓存穿透面小但存在。
- `?t=` 传 token 意味着凭据进 URL：会出现在浏览器历史/服务器访问日志；日志侧靠 AccessLogger 脱敏兜底（见 security.go），但浏览器历史无解，属已知设计取舍。
- 无死代码；无 TODO/FIXME；无 passkey 残留（全 server/ grep `(?i)passkey|webauthn` 仅命中 `server/internal/web/dist/webapps/ace/src-min/ace.js` 压缩产物，非本包代码，见第六节）。

---

### 2. server/internal/middleware/auth_test.go（实测 43 行）

**职责**：P1.1 防护回归测试——未经过 Auth 时不得 panic/500。
- `TestCurrentUserNilSafe`：无 user 上下文、以及 `c.Set("user", "not-a-user")` 类型不符时，`CurrentUser` 均返回 nil 不 panic（依赖 L155 `u.(*model.User)` 的 comma-ok 写法）。
- `TestAdminOnlyWithoutUserReturns401`：无登录访问挂 `AdminOnly()` 的路由 → 401。
- `TestAuditWithoutUserDoesNotPanic`：`model.DB` 为 nil 时 `Audit` 不触达 DB（用户缺失先 return）。
**异常点**：无。测试与实现一致。

---

### 3. server/internal/middleware/guest.go（实测 78 行）

**职责**：游客共享账号的**账号级 default-deny 写拦截**。

**对外接口**：`GuestReadOnly() gin.HandlerFunc`（L57）。私有：`guestWriteAllowed(fullPath string) bool`（L68）。

**关键逻辑**：
- 判定条件（L59）：`Method != GET && model.IsGuestUser(CurrentUser(c)) && !guestWriteAllowed(c.FullPath())` → 403「游客为临时空间身份，不能执行该操作」。注意用 `CurrentUser`（nil 安全）与 `FullPath()`（注册路由模式，`:id` 等占位符原样）。
- **精确白名单** `guestWriteAllow`（L29-50）：自己盘文件管理 `/api/fs/{mkdir,rename,move,copy,cross-copy,cross-move,delete,text}`、`/api/recycle/{restore,purge}`、`/api/fileversions/restore`；离线下载 `/api/offline`（POST 创建）、`/api/offline/:id`（DELETE 取消）；显式 rw 共享 `/api/shared/:id/{mkdir,upload,upload/init,delete}`。
- **前缀白名单** `guestWriteAllowPrefix = ["/api/upload/"]`（L53-55）：覆盖动态分片路径 `/api/upload/chunk/:sid/:idx` 及 init/complete/abort/status。
- 挂载点：router.go 的 `ug`/`ug2` 组（`middleware.Auth(cfg.Secret)` 之后紧跟 `middleware.GuestReadOnly()`，router.go:64、293）。
- 24h TTL：由 `fscore`/`handler/tasks.go` 的 `TaskPool.sweepGuestWorkspace()`（tasks.go:169-174，tasks.go:56/63 定时调用）清理游客工作区，本文件只是注释引用。

**与 router 对照核验**：白名单 16 条精确路径全部能在 router.go 找到对应注册（fs 组 L90-98、upload 组 L133-137、recycle L140-141、fileversions L130、offline L217/219、shared L248-252），无失配、无多余。
**异常点/疑点**：
- 白名单按路径匹配、**不区分方法**：`/api/fs/text` 同时在白名单且 router 有 GET/POST 两条（FullPath 相同）——GET 本就被放行，POST 是有意放行（记事本保存），无实际漏洞，但「按路径放行」意味着将来若同路径新增危险方法会被自动放过，与「新增写端点默认关闭」的注释承诺存在细微缝隙（新端点必须是新路径才受 default-deny 保护）。
- `/api/offline` 在 guest 白名单内，但 router 上该 POST 还挂 `middleware.AppGateAny("offline_http","bt")`（router.go:217）——两道门叠加，语义正常。

---

### 4. server/internal/middleware/security.go（实测 318 行）

**职责**：动态 CSP + 安全响应头、访问日志脱敏、IP 令牌桶限流。

**对外接口**：
- `SecurityHeaders() gin.HandlerFunc`（L108）
- `AccessLogger(redactParams ...string) gin.HandlerFunc`（L218）——包装 `gin.LoggerWithConfig` 自定义 Formatter
- `type IPRateLimiter struct{...}`、`NewIPRateLimiter(ratePerMin int, burst int) *IPRateLimiter`（L269）、`(l).Allow(ip string) bool`（L275）、`RateLimit(l *IPRateLimiter) gin.HandlerFunc`（L310，超限 429）
- 私有：`dsOrigins() []string`（L21）、`buildCSP(origins []string) string`（L69）、`frameableVendorPath(p string) bool`（L172）、`redactQueryValues`（L180）、`redactShareToken`（L200）

**关键逻辑**：
- **dsOrigins**：读站点设置 `onlyoffice_dses`（JSON 数组，优先）回退 `onlyoffice_url`；只取 scheme://host，校验 scheme 必须 http/https，去重。
- **buildCSP 收紧规则**（L63-105 注释+实现）：基线 `default-src 'self'`；移除旧版 `'unsafe-eval'` 与 script/style/connect/frame 的 `https:` 通配；`script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'`（wasm-unsafe-eval 供同源 tesseract.js OCR wasm，注释明确不等价 unsafe-eval）；`style-src 'self' 'unsafe-inline' data:`（TOAST UI data:text/css 主题）；`img-src 'self' data: blob:`；`media-src 'self' blob:`；`connect-src 'self' blob: https://api.open-meteo.com https://air-quality-api.open-meteo.com`（天气小组件按主机精确放行）；`worker-src 'self' blob:`；`frame-src 'self'`；`frame-ancestors 'none'`；`object-src 'none'`；`base-uri 'self'`；`form-action 'self'`。DS origin 非空时用 `strings.ReplaceAll` 把各指令的 `'self'` 段追加 origin。
- **动态例外**（SecurityHeaders 内，按请求路径）：
  - `frameableVendorPath`（L172-177）：`/vendor/mindmap/`、`/vendor/pdfjs/`、`/vendor/drawio`、`/webapps/` → `X-Frame-Options: SAMEORIGIN` + CSP `frame-ancestors 'none'; ` → `'self'; `（仅首次替换）。其余页面 XFO DENY。
  - `/webapps/ace/`：script-src 加 `'unsafe-eval'`（Emmet eval）+ 追加 `; worker-src 'self' blob:`（L139-142）
  - `/webapps/photopea/`：加 `'unsafe-eval'`（pp.js 23 处 eval；其字体 CDN st0.dancf.com **有意不放行**，缺字体降级）（L146-148）
  - `/webapps/cad/`：加 `'unsafe-eval'`（LibreDWG emscripten 胶水）（L153-155）
  - `/webapps/picasa/`：加 `'unsafe-eval'` + 追加 worker-src（libheif wasm）（L160-163）
- 固定头：`X-Content-Type-Options: nosniff`、`Referrer-Policy: strict-origin-when-cross-origin`、`Permissions-Policy: camera=(), microphone=(), geolocation=()`。CSP 10s TTL 缓存（闭包内 mutex，L109-121）避免每请求查库。
- **日志脱敏**（L179-252）：`redactQueryValues` 对 query 指定键置 `=***`；`redactShareToken` 把路径中 `/s/<token>` 段打码为 `/s/***`。main.go:122 实际装配 `AccessLogger("t","token","st","pt")` + `Recovery` + `SecurityHeaders`。Formatter 镜像 gin v1.12 defaultLogFormatter（注释 L216-217 说明为何只能在 Formatter 层做：gin Logger 在请求开始即读 RawQuery，无法中间件先行脱敏）。
- **IPRateLimiter**：内存令牌桶，`rate = ratePerMin/60` 令牌/秒，突发上限 burst；新 IP 直接 `tok = burst-1` 放行；`gc()` goroutine 每 10 分钟回收 10 分钟未活动桶（L296-307）。router.go 用于 login/register/guest/refresh/分享验证/收文件等（各有独立 limiter 实例）。

**异常点/疑点**：
- ace/picasa 分支 `csp = csp + "; worker-src 'self' blob:"`（L141、162）——**基线 CSP 已含 `worker-src 'self' blob:`**，此处追加是重复指令（浏览器取后者，无功能影响，属冗余/疑似历史遗留）。
- `gc()` 用 `time.Tick` 永不退出：进程生命周期内可接受，但无停止手段（轻微）。
- `/webapps/` 整体前缀进 frameableVendorPath：任何未来放进 webapps 的页面自动获得 SAMEORIGIN 嵌入许可，属"按目录授权"的宽松面（注释称自包含第一方静态应用）。
- buildCSP 的 ReplaceAll 依赖基线字符串精确匹配（如 `"connect-src 'self'"`），若日后有人改动基线写法而不同步替换目标，会出现**静默不生效**（无告警）——维护脆弱点。
- `frame-ancestors` 替换只发生一次（`Replace(...,1)`），且要求基线中该段恰为 `"frame-ancestors 'none'; "`（带分号空格）——当前成立。

---

### 5. server/internal/middleware/appgate.go（实测 57 行）

**职责**：功能级门控（SystemApp 开关 + 用户组/个人权限）。

**对外接口**：
- `UserOrNil(c *gin.Context) *model.User`（L13）——与 `CurrentUser` 语义几乎相同（未登录/无 Auth 返回 nil）
- `AppGate(key string) gin.HandlerFunc`（L23）——`model.AppAllowed(key, u)` 不通过则 403
- `AppGateAny(keys ...string) gin.HandlerFunc`（L39）——任一 key 放行即通过

**语义**：
- `AppAllowed` 实现于 `model/appperm.go:63`，`AppEnabled` 于 `model/appstate.go:32`（全局停用维度）。
- 提示语二分（L27-30）：功能全局停用 →「该功能已被管理员停用」；功能开着但该用户（组/个人）无权限且非 admin →「你的账号无权使用此功能」。
- **注意：拒绝时 HTTP 状态码是 200**，业务码 403 放 body（`AbortWithStatusJSON(http.StatusOK, dto.R{Code:403,...})`，L31、L55）——前端按 body.code 判断，属项目约定而非标准用法；对非浏览器客户端（脚本）不友好。
- AppGateAny 的提示语逻辑（L48-54）：只要有任一 key 是"启用但无权限"，就报「账号无权」。
- 游客与 guest：`AppAllowed(key, nil)` 对游客返回什么由 appperm.go 决定（本文件不展开）；guest 的写拦截另有 GuestReadOnly 兜底。router.go 中读端点按需挂 AppGateAny（如 `/fs/analysis`、`/offline` POST 用 `AppGateAny("offline_http","bt")`）。

**异常点**：`UserOrNil` 与 `CurrentUser`（auth.go:150）功能重复，两处并存（轻微冗余，行为一致）。

---

## 二、handler 包（认证授权相关 8 文件）

### 6. server/internal/handler/auth.go（实测 384 行）

**职责**：登录/注册/游客登录/刷新/个人资料/改密/WebDAV 密码/我的日志；登录防爆破与时序均衡。

**对外接口**：
- `type AuthHandler struct{ Secret []byte }`（L17）
- 方法（路由挂载见 router.go）：`Login`(POST /api/auth/login)、`Refresh`(POST /api/auth/refresh)、`GuestLogin`(POST /api/auth/guest)、`Register`(POST /api/auth/register)、`Me`(GET /api/me)、`UpdateMe`、`ChangePassword`、`SetWebdavPassword`、`MyLogs`
- 私有：`issueTokens(u *model.User) (string, string, error)`（L22）、`loginLocked/loginFail`（L56/L69）、`dummyCompare`（L52）、`hashPassword`（L327）、`validNewUsername`（L336）

**关键逻辑**：
- **issueTokens**（L22-33）：访问令牌 7 天、刷新 30 天；**游客 24h / 7 天**。二者共用 Claims 结构与 TokenVer——改密后旧刷新令牌同样失效。
- **登录防爆破**（L35-82）：`loginFails sync.Map`，key = `IP|小写用户名`；**15 分钟内失败 5 次锁定 15 分钟**（错误码 4291）。锁定键规范化（L94-97 注释）：MySQL utf8mb4_unicode_ci 大小写不敏感，直接用原始输入可轮换大小写绕过计数，故先 `lowercase(trim)` 建 preKey，命中用户后再用规范用户名建 lockKey 二次检查。
- **时序均衡**（L43-54）：`dummyPasswordHash` 启动时生成一次；用户不存在（L104）与账号禁用（L116）路径都执行 `dummyCompare(in.Password)`，抹平与 bcrypt 失败路径 ~50ms 的耗时差，防按响应时长枚举用户名。
- **枚举防护**：禁用与密码错误返回完全一致的「用户名或密码错误」（4001）。
- **TOTP 联动**（L125-137）：口令通过且 `u.TOTPEnabled` 时——无码 → `dto.OK({needTotp:true})`（前端弹码）；码错 → 与口令错误同形响应 + 计入锁定桶。
- 成功后：删两个锁定键、更新 `last_login_at`、签发令牌对、写审计（action=login）、返回 `{token, refreshToken, user, isGuest}`。
- **Refresh**（L154-183）：解析刷新令牌 → 只接受 `Kind == refresh`（访问令牌不得续期，L167-171）→ 用户存在、未禁用、`TokenVer == claims.Ver` → 重签令牌对。**不轮换 refresh token 本身、无重用检测**（同一旧刷新令牌在 30 天内可反复使用，见疑点）。
- **GuestLogin**（L188-208）：无需凭据；前置 `guest_login != "false"`（默认开）且 guest 账号存在未禁用（`model.GuestUsername = "guest"`，model.go:608；`IsGuestUser` 按用户名精确匹配，model.go:611）；失败一律 403「游客登录未开启」（不区分原因，防探测）。
- **Register**（L210-256）：用户名 2-32、密码 ≥6；`validNewUsername` 收紧（禁首尾空白/空白/控制字符/保留名 guest——`EqualFold` 大小写不敏感匹配）；`register_open != "true"` 拒绝（4003）；邀请码非空时比对（4004）；重名 4005；入默认组（is_default）；注册即签发令牌。
- **ChangePassword**（L290-311）：验旧密码（4006）→ `password_hash` + **`token_ver: u.TokenVer + 1`** 原子更新 → 该用户其余会话旧 JWT（含刷新令牌）全部失效；写审计。**当前会话令牌也立即失效**（前端需重新登录，代码未做"当前会话豁免"）。
- **SetWebdavPassword**（L314-325）：独立 `webdav_password_hash`，不动 TokenVer。
- **MyLogs**（L360-384）：本人审计日志，严格 `user_id = u.ID` 过滤，支持关键字 LIKE、分页。

**异常点/疑点**：
- **无服务端登出端点**：全 server/ grep `(?i)logout` 零命中（Go 代码）。AGENTS.md 写「改密/登出 → TokenVer+1」，但代码中 TokenVer 自增只发生在：改密（auth.go:307）、开启 TOTP（totp.go:180）、reset-admin/rename-admin（secrets.go:79/105）。**"登出"只是前端清 sessionStorage，已签发的 JWT/刷新令牌在有效期内仍然可用**——文档与代码不符（或登出语义本就只在前端）。
- `loginFails` 无 GC：仅"计数中"（until 为零值）的条目永不清理，只有过期锁定条目在被访问时删除（L62-64）。大量唯一 `IP|用户名` 探测会造成 map 缓慢增长（轻微内存泄漏面；有 15 分钟锁定但计数条目本身不删）。
- `loginFail` 非原子（Load/Store/++ 无锁）：并发登录失败可能少计（竞态窗口小，防爆破强度略打折）。
- `Register` 中 `token, rt, _ := h.issueTokens(&u)`（L254）**吞掉错误**：签发失败仍返回 OK 且 token 为空串（其余路径都有 500 处理，此处不一致）。
- `ChangePassword` 不校验新旧密码相同、不校验最小复杂度（仅 ≥6）；改密后当前会话也被踢（产品语义选择，非 bug）。

---

### 7. server/internal/handler/totp.go（实测 267 行）

**职责**：A3 两步验证（TOTP + 一次性恢复码）、站点强制 2FA 写拦截。依赖 `github.com/pquerna/otp`。

**对外接口**（均挂 Auth + AppGate("totp")，router.go:75-79）：`TotpStatus`、`TotpSetup`、`TotpQrcode`、`TotpEnable`、`TotpDisable`、`TotpRegen`；私有 `totpGetKey(u) (*otp.Key, bool)`（L32）、`totpVerify(u, code string) bool`（L47）、`genRecoveryCodes() (shown, hashes []string)`（L81）、`enforceTotpWrite(c *gin.Context)`（L245）。

**关键逻辑**：
- **密钥存储**：`sealSecret(key.URL())` 密封落 `users.totp_seed`（复用 secrets.go 的 AES-GCM 加密，见第 9 节）；`openSecret` 解密后 `otp.NewKeyFromURL` 解析（存完整 otpauth URI 保证二维码与手输一致）。解析失败记日志并按未绑定处理。
- **绑定流程**：Setup（已启用则拒绝，防旧设备无声失效）→ 二维码 PNG（240×240，`Cache-Control: no-store`，png.Encode 直写）→ Enable 校验当前验证码 → 生成 10 个恢复码（10 字节随机 → 16 位 base32，8+8 分组展示；库存 SHA-256 hex）→ **`token_ver+1` 踢全部旧会话**（开启 2FA 视为安全状态变更），当前会话重签令牌随响应返回 → 审计。
- **totpVerify**（L47-77）：归一化（去空格/连字符/tab）；TOTP 用 `ValidateCustom` 以 `{-30, 0, +30}` 秒三点校验（Period 30、Skew 0、6 位、SHA1）——即 ±1 周期窗口容忍时钟漂移；再匹配恢复码：SHA-256(输入) 与库存 hex 比对，**命中即从数组删除并落库**（一次性）。
- **Disable/Regen**：均需当前验证码或恢复码（防会话被盗后一键摘 2FA）；Disable 清空 seed/recovery；Regen 旧码全作废。
- **enforceTotpWrite**（L245-267，挂 ug 组，router.go:65）：GET/HEAD/OPTIONS 放行；站点设置 `totp_enforce != "true"` 放行；未登录/已启用/**游客**（系统托管账号无口令无法绑定）放行；自助路由前缀 `/api/me/totp`、`/api/users/me`、`/api/auth/` 放行；其余写请求 → **HTTP 428** + 提示文案，并 `c.Abort()`（L266 注释明确：不 Abort 会二次写 body）。

**异常点/疑点**：
- **恢复码消费有双重写库冗余**：L70 `Model(&model.User{}).Where("id = ?", u.ID)` 与 L71 `Model(u)` 对同一列 `totp_recovery` 连写两次相同值——无害但明显是编辑残留。
- **恢复码消费非原子**：读取-删除-写回无事务/无行锁，并发两个请求可同时消费同一恢复码（竞态窗口小）。
- `TotpEnable` 用 `totp.Validate`（默认窗口），而 `totpVerify` 用 ±30s 三点——启用时刻的校验严格度与登录时不一致（影响极小）。
- `TotpSetup` 中 `u.TOTPSeed = sealSecret(key.URL())`（L118）重复调用 sealSecret（L117 已算过一次）——纯冗余计算。
- enforceTotpWrite 白名单前缀 `/api/users/me` 较宽：该前缀下所有端点（含改密等）在强制 2FA 期间都放行——这是有意的（改密/资料需要可用），但意味着攻击者拿到未 2FA 账号会话仍可改密；属产品决策记录。

---

### 8. server/internal/handler/tokens.go（实测 108 行）

**职责**：API 令牌（应用专用凭据）管理：列表/创建/撤销。凭据格式 `cpt_ + 32 hex`（16 字节 crypto/rand）。

**对外接口**：`type TokenHandler struct{}`、`List`、`Create`、`Delete`；私有 `tokenPrefixOf(raw string) string`（L27，取前 10 字符 + "…"）；常量 `maxTokensPerUser = 20`（L22）。

**关键逻辑**：
- **Create**（L42-95）：名称 1-40 字符（rune 计）；scopes 只认 `rw`/`ro`，其他一律回落 `rw`（**不报错，静默改写**）；`expireDays` 0-3650（0 = 永久，`AddDate` 计算 ExpiresAt）；每用户上限 20 条；库内只存 SHA-256（`KeyHash`，model.go:328 有 `json:"-"`，List 不泄露哈希）；明文仅响应返回一次；写审计。
- **Delete**（L98-108）：`id + user_id` 双条件（属主校验），不存在 404；写审计。
- 鉴权入口不在本文件：`middleware.Auth` 的 `cpt_` 分支（auth.go:104-122）；ro 令牌拒绝非 GET 也在那里。注释（L20）说明游客创建/撤销由 GuestReadOnly 挡（`/api/tokens` 不在 guest 写白名单 → default-deny，已对照 router 核验：tokens 路由在 ug 组内，guest 非白名单路径被 403）。
- `List` 直接返回全部行（含 Prefix/Scopes/ExpiresAt/LastUsedAt），无分页（上限 20 条，可接受）。

**异常点**：scopes 非法值静默回落 rw 而非报错（宽容策略，可能掩盖前端 bug）；无其他问题。

---

### 9. server/internal/handler/secrets.go（实测 107 行）

**职责**：站点敏感设置静态加密（SMTP 授权码等）、历史明文迁移、管理员运维兜底 CLI 函数。

**对外接口**：
- `sealSecret(plain string) string`（L19）：明文 → `"enc:v1:" + base64(AES-GCM)`；空串/已带前缀原样返回；**加密失败返回空串**（按明文拒存，记日志）
- `openSecret(val string) string`（L32）：带前缀 → 解密；**无前缀按历史明文原样透传**（惰性迁移兼容）；解密失败返回空串并记日志（密钥轮换兜底，避免坏密文外发）
- `migrateSiteSecrets()`（L46）：启动时把 `notify_email_pass` 的历史明文一次性密封，幂等（带前缀跳过）；在 router.go:261 调用（注释：依赖已注入的服务器密钥）
- `ResetAdminPassword(newPass string) error`（L65）：≥8 位；取 **id 最小的 admin**；bcrypt + `token_ver+1` 注销全部会话。仅供本机 CLI `cloudpan reset-admin`
- `RenameAdminUsername(newName string) error`（L86）：`model.IsValidAdminUsername`（model.go:652，2-32 位字母/数字/下划线/短横线）校验、查重、同样 `token_ver+1`。仅供 `cloudpan rename-admin`

**加密实现位置**：`encryptBlob/decryptBlob` 定义在 `handler/sshfs.go:74/90`（AES-GCM，密钥由 TerminalHandler 构造时注入，secrets_test.go 用 32 字节测试密钥调 `NewTerminalHandler` 初始化）——**secrets.go 的加密能力寄生在终端模块的密钥注入上**，跨文件耦合点。

**异常点/疑点**：
- 加密/解密失败都**静默降级**（返回空串）：密钥不匹配时 TOTP seed 解析失败表现为"未绑定 2FA"、SMTP 密码为空——有日志但无告警面。
- `migrateSiteSecrets` 只迁移 `notify_email_pass` 一个键；若还有其他敏感 SiteSetting 键则不在密封范围（当前代码口径如此）。
- `ResetAdminPassword`/`RenameAdminUsername` 用 `Order("id").First` 取"首个管理员"：多管理员场景下改的不是当前登录者，注释已声明运维兜底定位。
- `ResetAdminPassword` 密码下限 8 位，而网页注册/改密是 6 位——口径不一致（CLI 更严，合理但值得记录）。

---

### 10. server/internal/handler/secrets_test.go（实测 38 行）

`TestSecretSealRoundTrip`：往返一致、前缀存在、密文≠明文、重复密封幂等、历史明文透传、空串原样、坏密文（`enc:v1:not-base64!!`）返回空串。前置调用 `NewTerminalHandler([]byte("0123456789abcdef0123456789abcdef"))` 注入测试密钥。**无异常点**；与实现完全一致。

---

### 11. server/internal/handler/ssrf.go（实测 184 行）

**职责**：离线下载（代下载 + 磁力链 tracker）的 SSRF 三层防护。

**对外接口**（包内私有函数，供 offline handler 调用）：
- `ssrfBlocked(ip net.IP) bool`（L23）
- `validateFetchURL(raw string) error`（L58）——建任务时：仅 http/https、host 非空、IP 字面量不落在受拒段
- `validateMagnetTrackers(magnet string) error`（L80）——解析 magnet 的 `tr=` 参数：udp/websocket/wss 放行（不走服务器 HTTP）；http/https tracker 的 IP 字面量判段、**域名在创建时 DNS 解析并逐结果判段**；其他协议拒绝
- `ssrfCheckRedirect(req, via)`（L122）——重定向复检：≤10 次、仅 http/https、IP 字面量判段
- `ssrfHTTP *http.Client`（L140）——代下载专用客户端

**关键逻辑**：
- `ssrfBlocked` IPv4 受拒段：0.0.0.0/8、10/8、100.64/10（CGNAT）、127/8、169.254/16（含云元数据 169.254.169.254）、172.16/12、192.168/16、224.0.0.0/4（组播+保留）。IPv6：Unspecified/Loopback/LinkLocal(单播+组播)/Multicast、fc00::/7（`ip[0]&0xfe == 0xfc`）。
- **三层防线**（L13-20 注释）：① 建任务校验（协议+IP 字面量）；② 重定向逐一复检（防公网 302 回内网）；③ 拨号层 DialContext 复检（L148-182）：先解析域名，**任一解析结果落在受拒段即整体拒绝**（严格策略，防 DNS rebinding），然后逐 IP 手动拨号（`net.JoinHostPort`），30s 拨号超时。`Proxy: nil` 禁用环境变量代理（防 HTTP_PROXY 劫持）。TLS 握手 15s / 响应头 60s / 空闲连接 60s。
- 重定向后的新请求仍走同一 Transport 的 DialContext，故域名类重定向目标同样被第③层兜住。

**异常点/疑点**：
- **240.0.0.0/4（Class E 保留段）未列入 IPv4 受拒清单**（224/4 只覆盖组播）；IPv6 的 2002::/16（6to4）、Teredo 等过渡段也未覆盖。实际风险低（这些段不可路由到内网服务），但清单自称"保留"而不完整。
- `validateMagnetTrackers` 的 DNS 校验发生在**建任务时**，BT 客户端后续实际连接 tracker 时不再复检——存在创建后 rebinding 窗口（注释未明示此残留面；磁力链本体不经服务器，风险限于 http tracker）。
- `ssrfCheckRedirect` 对重定向目标只查 IP 字面量、不查域名解析结果——依赖拨号层兜底（设计如此，但两层校验强度不对称）。

---

### 12. server/internal/handler/throttle.go（实测 88 行）

**职责**：带宽限速器（漏桶），用于下载限速与直链出口限速。

**对外接口**：
- `leakyBucket`：`newLeakyBucket(bps int64)`、`take(n int)`（阻塞式消耗 n 字节令牌）、`reset()`（Seek 后清零重累积）
- `throttleReader`：包装 `fscore.ReadSeekCloser`，实现 Read/Seek/Close（兼容 `http.ServeContent` 的 Range 请求）
- `wrapThrottle(rc fscore.ReadSeekCloser, kbPerSec int64) fscore.ReadSeekCloser`（L62）——`kbPerSec<=0` 原样透传，否则 `kbPerSec*1024` B/s
- `dlinkBucket = newLeakyBucket(20 << 20)`（L70）——**全局共享**直链桶，20MB/s（硬编码魔法数字，注释 L72「全局 20MB/s」）；`wrapDlink(rc)` 包装

**关键逻辑**：`take(n)` 循环：补令牌（速率 bps/秒，上限 1 秒流量即 bps 字节防大突发）→ 不足则算睡眠时长、**解锁后 sleep 再重试**（不持锁睡眠）→ 够则扣减返回。`Seek` 后 `reset()` 重累积。

**异常点/疑点**：
- **`take(n)` 在 `n > bps` 时无限循环**：tok 上限为 bps，若单次 Read 的 len(p) 超过 bps 字节，`tok < n` 永真 → 死循环睡眠。实际 Read 缓冲 ≤32KB 远小于 20MB/s 桶容量，触发不了，但属潜在隐患（若有人用大 buffer 读且调低 bps）。
- 直链桶全局共享：所有用户的免登录签名直链共抢 20MB/s，单用户大文件下载可拖慢全部直链（设计即如此，注释已声明目的）。

---

### 13. server/internal/handler/util.go（实测 66 行）

**职责**：handler 包通用小工具。
**接口**：`urlEscape`（PathEscape）、`sha256Hex`、`genID16`（8 字节随机 hex）、`tempZipName`（os.TempDir 随机名）、`osRemove`（吞错）、`jsonMarshal`、`nowUnix`、`bcryptCompare(hash, pwd string) error`、`httpServe`（http.ServeContent 包装）、`lastIndexByte`、`endsWith`。
**被依赖**：`bcryptCompare`/`dummyCompare` 被 webdav.go:195/201 用于 WebDAV 基础认证的时序均衡与密码比对（WebDAV 也走 loginFails 锁定，webdav.go:207）。其余供各 handler 广泛使用。
**异常点**：`genID16` 吞掉 `rand.Read` 错误（理论可能全零，实际无碍）；`jsonMarshal` 是 `json.Marshal` 的无谓包装（薄死代码倾向，但可能有历史调用方）。无 TODO/FIXME。

---

## 三、组内调用关系与外部接口点

**组内**：
- `handler.AuthHandler` → `middleware.MakeToken/ParseToken/TokenKind*/CurrentUser/Audit`（auth.go、totp.go、tokens.go）
- `handler.totp.go` → `handler.secrets.go` 的 `sealSecret/openSecret`（TOTP seed 密封）；→ `handler/auth.go` 的 `issueTokens`（TotpEnable 重签）
- `handler.secrets.go` → `handler/sshfs.go` 的 `encryptBlob/decryptBlob`（密钥由 NewTerminalHandler 注入）；→ `model.IsValidAdminUsername`
- `handler.tokens.go` → `middleware.Audit`；鉴权消费端在 `middleware/auth.go` apiTokenAuth（ cpt_ 分支）
- `middleware/guest.go` → `model.IsGuestUser`；24h TTL 清理在 `handler/tasks.go` sweepGuestWorkspace
- `middleware/appgate.go` → `model.AppAllowed/AppEnabled`；`middleware/auth.go` 用户组缓存 → `model.UserGroup`
- `handler/auth.go` Login → `totp.go` totpVerify；webdav.go 复用 auth.go 的 dummyCompare/loginFails/bcryptCompare
- `handler/router.go` 是全部装配点：`ug := api.Group("", middleware.Auth(cfg.Secret), middleware.GuestReadOnly())` + `ug.Use(enforceTotpWrite)`（router.go:64-65）；main.go:122 全局 `AccessLogger("t","token","st","pt") + Recovery + SecurityHeaders`

**与外部模块接口点**：
- `dto.R`/`dto.Fail`/`dto.OK`/`dto.FailHTTP`/`dto.PageIn/PageOut`：统一响应体（业务码与 HTTP 码解耦，AppGate 用 HTTP 200 + code 403，enforceTotpWrite 用 HTTP 428）
- `model`：User（TokenVer/TOTPEnabled/TOTPSeed/TOTPRecovery/Disabled/GroupID/WebdavPasswordHash）、ApiToken、AuditLog、SiteSetting、UserGroup、GuestUsername/IsGuestUser
- 第三方库：`golang-jwt/jwt/v5`（HS256）、`golang.org/x/crypto/bcrypt`、`pquerna/otp`（TOTP）
- 前端约定（AGENTS.md 对照）：sessionStorage 双 token、401 单飞 refresh、资源 URL `?t=` 传 token——与后端 `?t=` 兼容路径、Refresh 端点一一对应

## 四、改动痕迹（代码内证据）

- TokenKind 分离（access/refresh）是后加的安全增强：注释明说"存量令牌无 kind 字段…兼容处理"（auth.go:26-29、128）。
- `enforceTotpWrite` 的 Abort 注释（totp.go:266「必须终止链…二次写 body」）说明修过一个响应双写 bug。
- 登录锁定键规范化注释（auth.go:94-96）提到 MySQL 排序规则绕过——针对真实绕过手法打的补丁。
- CSP 注释（security.go:63-68）明说"相对旧版收紧、移除 https: 通配"——历史上曾放宽过。
- secrets.go 的"历史明文透传 + 惰性迁移"结构说明加密是后加的（migrateSiteSecrets 一次性迁移）。
- totp.go:70-71 双重写库、:117-118 重复 sealSecret、security.go:141/162 重复 worker-src——疑似编辑/合并残留。

## 五、疑点清单（汇总，按重要性）

1. **文档与代码不符**：AGENTS.md 称「改密/登出 → TokenVer+1」，但代码无任何服务端登出端点（grep logout 零命中）；登出仅前端行为，旧 JWT 到期前仍有效。
2. **Refresh 无轮换/重用检测**：旧刷新令牌 30 天内可无限次换新令牌对（只要 TokenVer 不变）；泄露的刷新令牌难以被发现/作废（除改密外）。
3. **Register 吞 issueTokens 错误**（auth.go:254）：可能返回 OK + 空 token。
4. **恢复码消费竞态 + 双重写库**（totp.go:70-71）：并发可双消费同一码；冗余 UPDATE。
5. **loginFails 无清理**：计数条目永存，缓慢内存增长；loginFail 非原子。
6. **SSRF 清单缺口**：240.0.0.0/4、IPv6 过渡段未拒；磁力 tracker DNS 校验仅建任务时一次。
7. **throttle take(n) 当 n > bps 时死循环**（实际缓冲大小触发不了）。
8. **CSP 基线字符串 ReplaceAll 脆弱**：改基线不同步改替换目标会静默失效；ace/picasa 追加的 worker-src 与基线重复。
9. **AppGate 拒绝用 HTTP 200 + body 403**：非标准，脚本客户端易误判。
10. **guest 白名单按路径不分方法**：同路径未来新增方法会被自动放行（与 default-deny 承诺有缝隙）。
11. **secrets 加解密失败静默降级为空串**：密钥轮换故障表现为功能悄悄失效（仅日志）。
12. 小项：`UserOrNil` 与 `CurrentUser` 重复；`apiTokenUseAt`/`loginFails` map 无界；`groupByID` 不缓存负结果；scopes 非法静默回落 rw；`jsonMarshal` 薄包装；CLI 管理员密码 8 位 vs 网页 6 位口径不一。

## 六、Passkey 残留检查（commit 96919fb 相关）

对 `server/` 全目录执行 `(?i)passkey|webauthn` 检索：**Go 源码（含本组全部 13 文件）零命中**。唯一命中在 `server/internal/web/dist/webapps/ace/src-min/ace.js`（第三方压缩产物，属 Ace 编辑器库内部字符串，非本项目应用代码，且 dist 为构建产物不入版本库）。**结论：本组文件及后端 Go 代码中无 passkey 死代码或残留引用，移除干净。**
