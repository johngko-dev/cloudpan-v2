# 06 — handler 协议接入层重读报告（terminal / s3 / webdav / sshfs / browser / webhook / bt）

- 重读日期：2026-12-14
- 依据：本地磁盘镜像 `C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r`（无 .git，无法核对提交历史；以代码为准）
- 覆盖文件 10 个，全部完整读取；行数以磁盘实测为准（任务书约数普遍偏小，见各节①）

## 总览

| 文件 | 实测行数 | 职责一句话 |
|---|---|---|
| server/internal/handler/terminal.go | 524 | Web 终端：本地 shell（PTY/ConPTY）+ 远程 SSH 终端的 WebSocket 端点、槽位限额、SSRF/TOFU 安全 |
| server/internal/handler/terminal_unix.go | 40 | `!windows` 构建：creack/pty 本地 shell 实现 |
| server/internal/handler/terminal_windows.go | 266 | `windows` 构建：ConPTY 优先 + 管道回退的本地 shell 实现 |
| server/internal/handler/s3.go | 302 | S3 兼容网关入口：SigV4 自验签、路由、凭据自助管理 |
| server/internal/handler/s3fs.go | 326 | gofakes3 Backend：对象 key ↔ 网盘虚拟路径的映射实现 |
| server/internal/handler/webdav.go | 293 | WebDAV 文件系统映射（仅 local 策略）+ Basic Auth 鉴权 + RegisterDav |
| server/internal/handler/sshfs.go | 851 | **客户端** SFTP 桥：SSH 连接配置管理（加密落库）+ 远程文件浏览/上传下载 REST + SSH 连接池；TerminalHandler 结构体定义处 |
| server/internal/handler/browser.go | 373 | 内置浏览器代理：服务端代取 + HTML 重写 + pt 短时效票据 |
| server/internal/handler/webhook.go | 455 | 出站 Webhook：文件/分享事件持久化队列 + 投递 worker + 签名 + SSRF 校验 |
| server/internal/handler/bt.go | 248 | BT/磁力链离线下载（anacrolix/torrent 纯 Go 客户端）+ 导入网盘 |

---

## 1. terminal.go（524 行，任务书约 465）

**① 路径与行数**：`server/internal/handler/terminal.go`，524 行。

**② 职责**：Web 终端功能的协议主干。两类终端共用一个 WebSocket 端点：
- `mode=local`：在服务器本机起真实 shell（Unix=creack/pty PTY；Windows=ConPTY/管道，见 §2/§3）——**仅管理员**；
- `mode=ssh`：连接用户保存的远程 SSH 服务器（golang.org/x/crypto/ssh 客户端），开 PTY 会话。
前端 xterm.js ↔ 本端点：二进制帧=原始 PTY 字节双向透传；文本帧=JSON 控制消息（hello/resize/error/exit/closed，`wsMsg` 结构 terminal.go:96-107）。

**③ 对外接口**：
- `GET /api/terminal/platform` → `(*TerminalHandler).Platform`（terminal.go:123）：返回 `{os, shells[], defaultShell}`；Windows 固定 cmd/powershell，Unix 探测 /bin/bash、/bin/sh、/usr/bin/zsh、/usr/bin/fish 存在性。
- `GET /api/terminal/ws?mode=local[&shell=] | mode=ssh&connId=` → `(*TerminalHandler).WebSocket`（terminal.go:154）。router.go:262 挂 `middleware.Auth + AppGate("terminal")`。
- 内部导出面：`localShell` 结构（terminal.go:30-37，read/write/resize/kill/wait/close 五个函数指针 + killAndWait 方法）、`startLocalShell(cmd)`（由平台文件实现）、`termAcquire/termRelease`、`sshDial(cc *sshConnCfg) (*ssh.Client, error)`（sshfs.go 与 terminal.go 共用）、`sshHostBlocked(ip)`。
- 槽位常量：`maxLocalPerUser=4`、`maxSSHPerUser=8`、`maxTermTotal=32`（terminal.go:49-52），全局 `termSlots map[string]int` + `termTotal`，超限 WS 前 429 且打 DENY 日志（terminal.go:62-93）。

**④ 依赖与被依赖**：
- 依赖：gorilla/websocket、x/crypto/ssh、dto、middleware（Audit）；`sshConnCfg`/`getSSHConn`/`updateSSHConn`/`encodePublicKey`/`decodePublicKey` 来自 sshfs.go；`ctxOf`/`ctx3` 来自 fs.go:220-225；`startLocalShell` 来自 terminal_unix.go / terminal_windows.go。
- 被依赖：router.go:260 `th := NewTerminalHandler(cfg.Secret)`、:262-263 路由；sshfs.go 定义 TerminalHandler 本体。

**⑤ 关键逻辑与数据流**：
- WebSocket 握手前置检查（terminal.go:154-172）：mode 校验 → local 模式要求 `x.user.Role == "admin"`（:164，注释明确安全边界：普通用户即使有「终端」功能权限也只能 SSH 连自己的服务器，不得拿到宿主 shell）→ `termAcquire` 槽位 → Upgrade。
- 写路径单写者串行化：`write` 闭包持 `wmu` 互斥锁 + 10s 写 deadline（:182-188）；心跳 30s ping / 90s 无 pong 判死（:194-215）；读上限 1MB（:179）。
- runLocal（:242-315）：shell 白名单 `localShells()`（:225-230，与 Platform 的候选清单是**两份独立硬编码**）→ `startLocalShell` → Audit → hello 帧 → 输出 goroutine（32KB 缓冲）→ 主循环读 WS：文本帧只处理 resize（cols/rows>0），二进制帧写 shell；断开后 `killAndWait` 取退出码，发 exit 帧。
- runSSH（:317-423）：connId → `getSSHConn` → `sshDial`（**独立连接，不进连接池**，注释 :331）→ TOFU 主机密钥回写（:338-340，`cc.HostKey != ""` 时 `updateSSHConn` 落库）→ NewSession → `RequestPty("xterm-256color", 32, 120)`（:349-354，modes 里 ECHO:10、ISPEED/OSPEED:14400 为魔法数字）→ StdinPipe/StdoutPipe → `sess.Shell()`；resize 走 `sess.WindowChange`（注意参数顺序 rows, cols，:404）；退出码只有 0/1（:417-420，`sess.Wait()` 出错即 1，丢失真实退出码）。
- SSRF 防线（:425-467）：`sshBlockedCIDRs` = 0.0.0.0/8、169.254.0.0/16（云元数据）、224.0.0.0/4、::1/128、fe80::/10、ff00::/8；域名解析后对**全部 IP** 复检（防 DNS rebinding，:455-467）。允许内网/公网（SSH 本就要连内网服务器）。
- TOFU（:493-503）：首连记录 `encodePublicKey`，此后密钥 Marshal 比对不一致即拒（提示删除连接重建）；`stringEqual` 为手写常量式比较（:514-524，未用 subtle.ConstantTimeCompare，主机密钥比对场景影响小）。

**⑥ 异常点**：
- terminal.go:510 `_ = client`——纯死代码（sshDial 成功路径上的遗留赋值）。
- wsMsg 的 Mode/OS/Shell/Host/User 字段服务端只发不收：客户端没有 hello 解析，模式全靠 query 参数——结构体双向复用但客户端→服务端方向这几个字段永不生效。
- runSSH 退出码语义丢失（恒 0/1）。
- Platform 候选清单与 localShells() 重复维护，两处可能漂移。
- CheckOrigin：Origin 为空直接放行（:114-115，非浏览器客户端场景）；有 Origin 时仅比对 `u.Host == r.Host`（含端口的 Host 对 Host，严格同源，合理）。
- ECHO:10 / 14400 / 32x120 等魔法数字无注释出处。

---

## 2. terminal_unix.go（40 行，任务书约 35）

**①**：`server/internal/handler/terminal_unix.go`，40 行，`//go:build !windows`。

**② 职责**：Unix 本地 shell 实现：creack/pty（openpty + setsid），完整 PTY 体验。

**③ 接口**：`startLocalShell(cmd *exec.Cmd) (*localShell, error)`（:13）。

**④ 依赖**：github.com/creack/pty v1.1.24（go.mod 确认）；被 terminal.go runLocal 调用。

**⑤ 逻辑**：工作目录=用户 HomeDir（:14-16）；环境追加 `TERM=xterm-256color`（:17）；`pty.StartWithSize` 初始 32 行×120 列（:18）；resize=`pty.Setsize`（注意回调签名 cols, rows → Winsize{Rows: rows, Cols: cols}，映射正确 :25）；kill=`cmd.Process.Kill`；wait 取 `*exec.ExitError.ExitCode()`，非 ExitError 记 1；close=关闭 pty 文件。

**⑥ 异常点**：未见明显问题。kill 只杀直接子进程（shell 的子孙进程可能残留，普通 PTY 方案通病）。

---

## 3. terminal_windows.go（266 行，任务书约 239）

**①**：`server/internal/handler/terminal_windows.go`，266 行，`//go:build windows`。

**② 职责**：Windows 本地 shell 实现，两级策略：**ConPTY 优先**（CreatePseudoConsole，完整终端体验）→ 校验失败**永久回退普通管道**（`conptyBroken atomic.Bool` :24 一次失败后不再尝试，避免每次连接白等 4s 校验）。

**③ 接口**：同签名 `startLocalShell(cmd *exec.Cmd) (*localShell, error)`（:28）。内部：`startConptyShell`（:42）、`startPipeShell`（:200）。常量 `conptyVerifyTimeout = 4s`（:20）。

**④ 依赖**：golang.org/x/sys/windows（CreatePipe/CreatePseudoConsole/ResizePseudoConsole/CreateProcess/ProcThreadAttributeList 等）；被 terminal.go runLocal 调用。

**⑤ 关键逻辑**：
- ConPTY 路径（:42-194）：两条管道（in: 父写→PC 读；out: PC 写→父读）；`CreatePseudoConsole(Coord{120,32}, inR, outW)` 后经 `PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE` 属性 `CreateProcess` 启动（不设 STARTF_USESTDHANDLES，:128）；**父进程立即关闭已交给 PC 的 inR/outW 两个管端**（:95-100，注释：否则子进程退出后父进程仍握输出管写端 → outR 收不到 EOF → 输出 goroutine 挂死 → WS 处理器不返回 → **槽位泄漏**——与 Windows Terminal conpty.c 同款做法）；随后**校验**：阻塞读 + 4s 超时（:137-157），无输出即 `TerminateProcess` + cleanup + 返回错误（判定该环境 ConPTY 未生效）；成功则返回带 pending 缓冲的 localShell（校验时抢读的首块数据不丢，:148-155、:166-174，读写共用一把 mu）。
- 管道回退（:196-266）：普通 os.Pipe 承载；启动成功后父进程关闭子进程侧副本（尤其 outW，:221-225，同样是防 EOF 挂死/槽位泄漏）；**不做服务端回显**——cmd/PowerShell 以管道读 stdin 时自行回显整行（注释称探针验证），服务端再回显会重影；代价是回车前按键不可见；write 中把 `\r` 统一转 `\n`（:228-246，管道模式 cmd/PowerShell 只认 `\n` 行终止符，xterm 回车发 `\r`；`\r\n` 折叠为单个 `\n`）；resize 为空操作（:247）。
- 环境追加 `TERM=xterm-256color` 与 `ANSICON=140-0`（:32）。

**⑥ 异常点**：
- 校验超时的 goroutine（:143-147）在超时后仍阻塞在 `readF.Read`；cleanup 关闭 readF 可解锁，ch 有缓冲不会卡 goroutine——但**首块校验数据若在读到前超时**（4s 内无输出但 ConPTY 其实正常）会 TerminateProcess 误杀；这是设计取舍（注释 :18-19 说明判据）。
- cleanup 闭包与 close 复用同一函数（:192），重复调用安全（置 nil/0 判空）。
- `ANSICON=140-0` 为硬编码经验值，无出处注释。

---

## 4. s3.go（302 行，任务书约 267）

**①**：`server/internal/handler/s3.go`，302 行。

**② 职责**：**S3 兼容协议网关**（研究文档 C1）：把用户网盘挂载为 S3 bucket 对外服务（rclone/SDK 可接）。协议/XML 层用 gofakes3 v1.2.0（纯 Go），文件语义映射 fscore（s3fs.go）。端点 path-style：`https://<站点>/s3/<bucket>/<key>`；bucket = `disk-<策略字母小写>`。鉴权为**自实现的 AWS SigV4 逐请求验签**（gofakes3 自身不做签名校验），±15min 时窗（`s3TimeSkew`，:33）。

**③ 对外接口**：
- `RegisterS3(r *gin.Engine, h *SiteHandler)`（:214）：GET/HEAD/PUT/POST/DELETE/OPTIONS × `/s3`、`/s3/*rest`，套独立 IP 限流 `NewIPRateLimiter(60, 20)`；main.go:129 调用。
- `(*SiteHandler).S3Serve`（:100）：网关入口（站点设置 `s3_enabled` 门控）。
- 每用户凭据自助 API（router.go:82-85）：`GET /api/me/s3`（S3Status，无 AppGate）、`POST /api/me/s3/create|reset|delete`（AppGate("s3")）→ `S3Create/S3Reset/S3Delete`（:288-302），核心 `s3IssueNew(c, mustExist)`（:261）。
- 内部：`s3HandlerFor(u, svc) http.Handler`（:41，每用户缓存 gofakes3 实例）、`awsEscape/hmacSHA256/s3SigningKey/s3CanonicalQuery`（SigV4 原语）、`s3KeyOf`、`s3RandStr`。

**④ 依赖与被依赖**：
- 依赖：gofakes3、dto、fscore（h.Fs）、middleware（CurrentUser/IPRateLimiter）、model（User.S3Key/S3Secret/S3Scope/S3CreatedAt、AuditLog）、`openSecret`（secrets.go:32，解密 enc:v1 密封的 secret）。
- 被依赖：main.go:129；router.go:82-85；s3fs.go 提供 Backend。
- **commit 96919fb 修复痕迹（重点核实）**：镜像无 .git，无法直接核对提交；但修复痕迹明确在位——model.go:52-54 注释「S3Key 用指针：未配置存 NULL（MySQL 唯一索引允许多个 NULL），非空 key 仍由唯一索引保证不重复。`S3Key *string gorm:"size:32;uniqueIndex"`」；同组文档 01-infra-model.md:102 记载「旧版非空 string + 默认 '' 导致第二个无 S3 账号建号撞 MySQL 1062」。handler 层配套痕迹：`S3Delete` 写 `"s3_key": nil` 并注明「s3_key 写 NULL，避免撞唯一索引」（s3.go:298）；查询侧 `s3KeyOf` 对 nil 返回 ""（:240-245）。**现状确认**：S3 网关=把网盘策略以 bucket 形式对外（不是独立存储），bucket 即策略字母，无动态建桶。

**⑤ 关键逻辑与数据流**（S3Serve，:100-211）：
1. `s3_enabled` 站点设置检查 → 403；
2. Authorization 头必须 `AWS4-HMAC-SHA256` 前缀，解析 Credential/SignedHeaders/Signature（:110-126，Credential 须 5 段且末段 aws4_request）；
3. 按 `s3_key = ? AND disabled = false` 查用户（:129）→ `openSecret` 解密 secret（失败提示密钥轮换）；
4. 只读凭据挡写：非 GET/HEAD/OPTIONS 且 `S3Scope == "ro"` → 403（:140-148）；
5. X-Amz-Date（或 Date 头）解析，±15min 时窗（:149-163）；
6. 组装 canonical request：method + EscapedPath + 规范化 query + 签名头列表（host 特殊取 Request.Host，:169-170）+ payload hash（无 X-Amz-Content-Sha256 头时用空串 sha256，:181-184）→ StringToSign → 派生签名密钥（date/region/service/aws4_request 四级 HMAC，:74-79）→ `subtle.ConstantTimeCompare` 比对（:192）；
7. 失败打日志（含「若刚轮换过密钥，请更新客户端配置」提示，:193）；
8. 剥 `/s3` 前缀（:202-208）交给该用户缓存的 gofakes3 实例。
凭据生成（:261-286）：ak = `strings.ToUpper(s3RandStr(13))[:20]`（13B→base32 26 字符取前 20，AWS AccessKeyId 惯例长度）；sk = `s3RandStr(30)`（base32 48 字符）；secret 以 `sealSecret` 密封落库，**明文只在响应出现一次**；写 AuditLog。轮换即覆盖，旧密钥立即失效。

**⑥ 异常点**：
- **s3.go:197 `if u.Disabled` 为死代码**：:129 查询已带 `disabled = false`，该行永不可达。
- **SigV4 验签不绑定请求体**：payload hash 取客户端声明的 X-Amz-Content-Sha256（或默认空串哈希），服务器不读 body 校验其哈希——签名实际未约束 PUT body 内容（持有有效签名的中间人可换 body）。也意味着不支持 `STREAMING-AWS4-HMAC-SHA256-PAYLOAD`（chunked 上传）的验签语义。
- `s3RandStr` 在 `rand.Read` 出错时返回 ""，调用侧有 `ak == "" || sk == ""` → 500 兜底（:276-279），可接受。
- `strings.ToUpper(s3RandStr(13))`：base32.StdEncoding 输出本就大写，ToUpper 冗余。
- 未知 access key 与签名失败都回 403（区分度低，防枚举角度合理），但日志记录了未知 key（:130）——key 本身非机密，无碍。

---

## 5. s3fs.go（326 行，任务书约 289）

**①**：`server/internal/handler/s3fs.go`，326 行。

**② 职责**：gofakes3.Backend 实现——S3 协议语义到 fscore Driver 的翻译层。对象 key ↔ 虚拟路径（`keyToVP`，:78-84）；桶 ↔ 存储策略字母（`disk-<letter>` ↔ Policy.Letter）。**与 s3.go 的分工**：s3.go 管 HTTP/路由/SigV4 鉴权/凭据 CRUD；s3fs.go 管桶存在性、列表、对象读写删拷贝。每用户一个实例（s3.go 按 userID 缓存），本地盘按用户隔离经 `svc.DriverFor(p, u)`（内部走 UserDirOf）。

**③ 对外接口**（gofakes3.Backend 契约，编译期断言 :42 `var _ gofakes3.Backend = (*s3Backend)(nil)`）：
`ListBuckets/BucketExists/CreateBucket/DeleteBucket/ForceDeleteBucket/ListBucket/HeadObject/GetObject/PutObject/DeleteObject/DeleteMulti/CopyObject`（:86-326）。内部辅助：`s3BucketName/s3LetterFromBucket/policyFor/driverFor/limitedCloser`。

**④ 依赖**：fscore（Driver 的 List/Stat/Open/CreateFile/Delete）、model（Policy/UserGroup）、gofakes3；被 s3.go 的 `s3HandlerFor` 实例化。

**⑤ 关键逻辑**：
- `policyFor`（:45-63）：桶名→字母→查 `letter = ? AND status != 'disabled'`；**非 admin 不可用 builtin 策略**（:54-56）；再经 `policyUsable(u, group, p)`（fs.go:233，与 Web 同一套策略可用性判断）。任何失败统一回 `gofakes3.BucketNotFound`（对 S3 客户端隐藏"存在但无权"）。
- CreateBucket（:119-124）：已存在回 `ErrBucketAlreadyExists`（映射为 AlreadyOwnedByYou 语义），否则 `ErrNotImplemented`——**桶即策略字母，不允许动态建桶**。DeleteBucket/ForceDeleteBucket 一律 NotImplemented（:126-127）。
- ListBucket（:131-198）：前缀+分隔符语义交给 `gofakes3.Prefix.Match`；从 prefix 的目录层起递归下降剪枝（:142-147，避免全树遍历）；**跳过一切点开头隐藏条目**（:155-157，.versions/.thumbs 等系统目录不经 S3 暴露）；目录条目不下发为 Contents（无 size 语义）只继续下钻；`List` 出错静默跳过该层（:152 注释）；**分页参数忽略，返回全量**（:130 注释：自建网盘规模可接受）。
- GetObject（:222-252）：先 head（Stat）再 Open；**支持单区间 Range**（rclone 断点续传依赖，:221 注释），`Seek + LimitReader + limitedCloser` 组合；多区间未实现。
- PutObject（:261-274）：空 key → ErrInvalidArgument；写走 `d.CreateFile(vp, input)`——**保留秒传台账与路径净化规则**（文件头注释 :6）；meta 参数被忽略（不存元数据）。
- DeleteObject/DeleteMulti（:276-306）：直删，**S3 语义无回收站**（文件头注释 :6）；删不存在的键回成功（Stat 复核区分真错误，:282-285、:298-300）。
- CopyObject（:308-326）：跨桶流式拷贝（src Open → dst CreateFile），支持跨策略。

**⑥ 异常点**：
- **s3fs.go:109 `BucketExists` 用 `err == gofakes3.ErrNoSuchBucket` 等值比较**，而 `policyFor` 返回的是 `gofakes3.BucketNotFound(bucket)`（包装函数）。若 gofakes3 v1.2.0 的 BucketNotFound 是包装错误（fmt.Errorf/%w 或自定义类型），等值比较将失配，BucketExists 会把"桶不存在"当错误返回（影响 HEAD bucket / rclone 探测路径的 404 语义）。**本地无 vendor 目录、无 Go module 缓存，无法核实 gofakes3 源码——列为疑点**（若需确证需上游源码：github.com/johannesboyne/gofakes3 v1.2.0 errors.go）。
- ListBucket 对 `d.List` 错误静默返回 nil：坏目录表现为"空目录"而非报错（注释知情）。
- ro 拦截不在本层（s3.go 按 HTTP 方法挡 PUT/POST/DELETE），CopyObject 等依赖上游方法门——分层上可接受但耦合在 s3.go。
- CopyObject 不校验源==目标同名覆盖行为（S3 允许自拷贝覆盖，CreateFile 语义下行为取决于 driver）。

---

## 6. webdav.go（293 行，任务书约 266）

**①**：`server/internal/handler/webdav.go`，293 行。

**② 职责**：WebDAV 接入：把**本地存储策略**映射为 `/{盘符字母}/...` 文件系统（仅 `type='local'` 策略，:38——与 S3 网关可用任意 driver 不同，WebDAV 只做本地盘）。多用户隔离：物理路径 = Policy.RootPath + `fscore.UserDirOf(u)`（:52-58）。

**③ 对外接口**：
- `RegisterDav(r *gin.Engine, svc *fscore.Service)`（:266，main.go:128 调用）：注册 13 个方法动词 × `/dav/*rest`：GET/HEAD/POST/PUT/DELETE/OPTIONS/PROPFIND/PROPPATCH/MKCOL/COPY/MOVE/LOCK/UNLOCK（:285）；另 `GET /dav` 返回说明文本（:289-291）。
- `DavHandler(svc) http.Handler`（:241）：根路径 `/` 自定义为盘符列表语义（PROPFIND 根仅回 200 空体，:249-253）；盘符存在性预检（`letter AND type='local' AND status != 'disabled'`，:254-260）后交 `webdav.Handler`（golang.org/x/net/webdav，LockSystem = `webdav.NewMemLS()` 内存锁，:246）。
- `DavAuth() gin.HandlerFunc`（:170）：Basic Auth 鉴权中间件（注册时被 dav 闭包逐请求调用，:279）。
- `DavFS` 实现 webdav.FileSystem 子集：Mkdir/OpenFile/RemoveAll/Rename/Stat（:88-147）+ `davFileInfo`（:150-167，供盘符目录展示）。

**④ 依赖**：golang.org/x/net/webdav、fscore（NewLocal/UserDirOf/Physical）、middleware（IPRateLimiter/Audit 未用）、model（Policy/UserGroup.AllowWebdav/.ReadOnly、User.WebdavPasswordHash）；`davRejectIfEditLocked` 依赖 filelock.go 的 `cleanLockPath`（:136）/`editLockHeldByOther`（:96）——B13 编辑锁与 Web 端写路径**同一注册表**；`loginLocked/loginFail/loginFails/dummyCompare` 依赖 auth.go:36-69（与 Web 登录共享失败锁定）。

**⑤ 鉴权与关键逻辑**（DavAuth，:170-239）：
1. 站点设置 `webdav_enabled` 门控（:172-177）；RegisterDav 闭包另有 `model.AppEnabled("webdav")` 功能门（:271-274）+ 独立 IP 限流 `NewIPRateLimiter(30, 10)`（:268）。
2. Basic Auth → 与 Web 登录同一套失败锁定：lockKey = `ClientIP|lower(username)`，5 次失败锁 15 分钟（:185-192，注释：用户名规范化防大小写轮换绕过）；用户不存在时 `dummyCompare(pass)` 抹平耗时差防时序枚举（:195）。
3. **独立 WebDAV 密码**：`bcryptCompare(u.WebdavPasswordHash, pass)`（:201）——与登录密码分设（router.go:71 有 `PUT /users/me/webdav-password` 自助设置）。
4. 用户组门：`g.AllowWebdav` 必须开（:210）；**只读组挡写动词** PUT/DELETE/POST/MKCOL/COPY/MOVE/PROPPATCH（:216-223）。
5. 路径前缀校验：`/dav/{username}/...` 的 username 必须与登录用户一致（:224-230，"只能访问自己的目录空间"）；随后把 URL.Path 剥掉 `/dav` 与 `/{username}` 前缀（:231-234），用户注入 request context（`davUserKey{}`，:236）供 DavFS.physical 做用户目录隔离。
- 写路径编辑锁（B13，:67-86）：OpenFile 带写 flag（O_WRONLY|O_RDWR|O_APPEND）、RemoveAll、Rename 源路径均先查 `editLockHeldByOther(p.ID, vp, uid)`，被他人持锁则报错「423 locked: 文件正被 X 编辑…」。
- physical（:47-65）：resolve（首段=盘符字母，查 `letter AND type='local'`）→ RootPath + UserDirOf → `fscore.NewLocal(root)` → `ld.Physical(rest)`（路径清洗/越界防护在 fscore 内）。

**⑥ 异常点**：
- **锁实现为 MemLS（内存）**：WebDAV 协议层 LOCK 令牌重启即失；业务层的编辑锁（filelock）是另一套持久注册表，两者并存但互不感知。
- `davRejectIfEditLocked` 返回的 error 文案写「423 locked」，但注释自承「由 webdav 库转为 5xx」（:68）——客户端实际收到 500 而非 423，文案与状态码不符。
- `resolve()` 查询不过滤策略 status（:38 只查 type='local'）；禁用策略的拦截依赖 DavHandler 入口的盘符预检（:256），单看 DavFS 会服务已禁用盘——分层兜底但脆。
- `RemoveAll` 的尾斜杠检查（:120）放在 physical 解析**之后**，顺序反常（先解析再拒绝），无实害。
- DavAuth 每请求构造一次中间件闭包（:279 `DavAuth()(c)`），轻微浪费。
- WebDAV 不走 middleware.GuestReadOnly/AppGate（非 /api 路由），门控完全靠 settings + AppEnabled("webdav") + 组 AllowWebdav/ReadOnly——与 /api 面的 AppGate 体系平行，需双处维护。

---

## 7. sshfs.go（851 行，任务书约 787）

**①**：`server/internal/handler/sshfs.go`，851 行。

**② 职责**：**不是服务端协议监听器**——是「用户自带的远程服务器」的**客户端**桥接层：
1. SSH 连接配置的 CRUD（凭证 AES-256-GCM 加密存 UserSetting KV）；
2. 基于 SFTP 的远程文件浏览/上传/下载 REST API（前端「终端」应用的 SFTP 文件页）；
3. SSH 连接池（SFTP 复用；WS 终端会话用独立连接）；
4. **TerminalHandler 结构体定义处**（:32）——terminal.go 的所有方法挂在它上面。
监听方式：无独立端口/监听，全部走主 HTTP 服务的 /api 路由。

**③ 对外接口**：
- `NewTerminalHandler(secret []byte) *TerminalHandler`（:35）：把服务器密钥写入包级全局 `termSecret`（凭证加密用）。
- 连接管理（router.go:264-268，均 `middleware.Auth + AppGate("terminal")`）：`GET/POST /api/terminal/conns`（ConnList/ConnSave）、`PUT/DELETE /api/terminal/conns/:id`（ConnUpdate/ConnDelete）、`POST /api/terminal/conns/:id/test`（ConnTest）。
- SFTP 文件（router.go:269-272）：`GET /api/terminal/fs/list`（FSList）、`POST /api/terminal/fs/op`（FSOps：mkdir/delete/rename/move）、`GET /api/terminal/fs/download`（FSDownload，支持 ?t= 令牌直链）、`POST /api/terminal/fs/upload`（FSUpload，原始字节流）。
- 内部：`sshConnCfg`（:47-57）、`loadSSHConns/saveSSHConns`（:111-146）、`getSSHConn/updateSSHConn`（:148-173）、`getSSHClient`（:466，池化）、`withSFTP`（:540）、`sshDial` 的 TOFU/加密原语 `encodePublicKey/decodePublicKey/encryptBlob/decryptBlob`。

**④ 依赖**：x/crypto/ssh、pkg/sftp v1.13.11、fscore（SanitizeSegments/SanitizeNameStrict）、model（UserSetting `ssh_conns` 键）、middleware（Audit/CurrentUser）；被 terminal.go（sshDial/sshConnCfg/getSSHConn）与 router.go 依赖。

**⑤ 关键逻辑与数据流**：
- 凭证加密（:72-107）：AES-256-GCM，密钥 = `termSecret`（= cfg.Secret，即服务器 secret.key，router.go:260 注入）；整值 JSON 加密存 UserSetting（:127-146，存在性检查带 user_id 的注释）。API 响应一律用 `sshConnView`（:177-188，只含 ID/Name/Host/Port/Username/AuthType，**不含任何凭证**）；sshConnCfg 的 json 标签仅为请求绑定服务（:44-46 注释）。
- ConnSave（:240-275）：防伪造 ID/HostKey（:247-248）；上限 32 个连接（:258）；ID = max+1（:262-267）。
- ConnUpdate（:278-335）：**合并语义**——凭证字段留空=保持原值（:295-316）；保存后 `sshPoolEvict` 踢池强制重连（:332）。
- ConnTest（:367-409）：拨号 + `sftp.NewClient` 验证子系统 + 顺手读 `/etc/os-release` 的 PRETTY_NAME 作信息量（:394-404）；回延迟毫秒。
- 连接池（:416-503）：`sshPool map["uid:connId"]*sshPooled`；sweeper 每 2min 扫、空闲 >5min 关闭（`sshPoolOnce` 单例，:434-454）；`getSSHClient` 命中更新 lastUsed，未命中拨号后**双检**入池（:490-499）；TOFU 密钥回写同 terminal.go。
- withSFTP（:540-562）：池化 SSH 连接上**每请求新开 SFTP 会话**；错误分类——非 `*sftp.StatusError`（协议级）视为连接已坏，evict 强制重连（:553-557）。
- FSUpload（:775-851）：请求体=原始文件字节流（前端 XHR 直传，进度可上报）；文件名禁含 `/`（:786）；**目标机 OS 未知（可能 Windows）→ 无条件 `fscore.SanitizeSegments(dir)` + `SanitizeNameStrict(name)` 规范化**（:790-802，注释：避免 Windows 267「找不到目录」类错误）；`overwrite=1` 才允许覆盖；**目标预检**（:811-820）：OpenSSH 对已存在文件冲突只回 SSH_FX_FAILURE 无 "exists" 字样，故先 Lstat 区分「同名目录不可覆盖」与「文件已存在需勾选覆盖」；1MB 缓冲流式写远端。
- FSDownload（:718-753）：RFC5987 文件名（`rfc5987ASCII` 非 ASCII 转 `_` 回退，:756-771）。
- sftpClean（:506-514）：强制绝对路径 + `path.Clean` 折叠 `..`（防路径穿越到目标机任意位置——注意：这只是规范化，**不是** chroot，用户凭证本就能到目标机任意可写处）。

**⑥ 异常点**：
- **FSUpload 无大小上限、无配额检查**：与 upload.go 的分片泵（并发 3、秒传比对）不同，此处直传远端目标机，服务器只做流转发——大文件只耗带宽与远端磁盘，本地无记账。可能是有意（目标是用户自己的服务器），但与网盘上传路径的行为差异值得注意。
- `maskSSHErr`（:412-414）只替换字面 "password"——对其它形态的凭证回显（如用户名+主机串）无防护，掩码能力弱。
- FSDownload 的失败路径：闭包内已 `c.Status(200)` 并开始 io.Copy 后若中途出错，`withSFTP` 仍会尝试 `dto.Fail` 写 JSON——响应头已发出时会在流尾部追加 JSON 垃圾（:729 注释只讨论了"响应头未发出"的情形，未覆盖中途断流）。
- `termSecret` 为包级可变全局（:40），构造函数注入——测试/多实例不友好。
- `sortSFTPEntries`（:632-650）为 O(n²) 插入排序（注释自认目录条目通常不多）。
- FSUpload 先 `path.Base(name)` 再查原 query 含 `/`（:785-788）——检查与取值对象不一致，逻辑上冗余但安全。
- ConnSave 的 ID 生成基于 max+1，删除最大 ID 后再建会复用旧 ID（若 WS 终端/池还持有旧 ID 引用，理论上可撞——池按 uid:connId 键控，evict 只在 Update/Delete 时发生，Delete 已 evict，故实际安全，但属隐式依赖）。

---

## 8. browser.go（373 行，任务书约 321）

**①**：`server/internal/handler/browser.go`，373 行。

**② 职责**：内置「浏览器应用」的**服务端代取代理**：公网站点多带 X-Frame-Options / CSP frame-ancestors 拒绝被 iframe 嵌入，故由服务器代取页面并**重写全部资源地址**为代理路径，使内容可在同源 iframe 中展示。文件头注释（:1-22）完整陈述设计边界与 v1 已知限制。

**③ 对外接口**：
- `BrowserHandler{ Secret []byte }`（:49）；router.go:277 `bh := &BrowserHandler{Secret: cfg.Secret}`。
- 路由（router.go:278-280，独立分组 `bg`：`bh.auth` + `AppGate("browser")` + `RateLimit(NewIPRateLimiter(300, 100))`）：
  - `GET /api/browser/session` → `Session`（:135）：签发代理票据 pt；
  - `GET /api/browser/p/:b64` → `Proxy`（:287）：:b64 = base64url(目标绝对 URL)。
- `bh.auth`（:103-132）：代理路由专用鉴权——登录 JWT（Authorization 头或 **?t= 查询参数**）与短时效票据 **?pt= 二者皆可**；均校验用户存在、未禁用、TokenVer 匹配（:114、:124）；拒绝 refresh kind 令牌（:111）。普通 /api 路由仍只认 JWT，pt 仅在本组路由有效（:101-102 注释）。
- pt 机制（:58-99）：`pt = base64url(uid|ver|exp) . base64url(HMAC-SHA256(secret, payload))`；TTL 30min（`proxyTokenTTL`，:54）；载荷带 TokenVer——**改密后存量票据随之失效**（与 JWT 同语义，:59 注释）。这回答了任务书问题：是的，webapps 浏览器应用走「票据 pt + t 参数」双通道；iframe 子资源请求没有 Authorization 头，故用 pt 拼在 URL 上（:14-16 注释）；访问日志对 pt 打码（main.go AccessLogger 清单，注释引用）。

**④ 依赖**：`validateFetchURL`（ssrf.go:58）与 `ssrfHTTP`（ssrf.go:140，拨号层 DNS 复检 + 重定向复检 + 禁环境代理）——复用离线下载 SSRF 三层防线（:12-13 注释）；middleware（ParseToken/Audit 未用/CurrentUser）；golang.org/x/text 字符集库；dto。被 router.go 依赖。

**⑤ 关键逻辑**：
- Proxy（:287-373）：**所有响应先覆盖全局 SecurityHeaders**——`X-Frame-Options: SAMEORIGIN` + 删除 CSP 头（:290-292，否则代理页自身被 frame-ancestors 'none' 锁死，连错误页都无法在 iframe 内渲染）；解码 :b64 → `validateFetchURL`（SSRF 第一层）→ GET-only 请求（:11 注释：不代提交表单/写操作）→ 伪装 UA（Chrome 126）+ Accept/Accept-Language 降 CDN 防盗链 403（:311-314）→ `ssrfHTTP.Do`（含重定向复检 + 拨号层 DNS 复检）→ 以**重定向后最终 URL** 为重写基准（:323-327）。
- HTML 分支（Content-Type 含 html）：`browserMaxHTML = 8MB`（:52）内参与重写——`rewriteBrowserHTML`（:161-231）：删站点 `<base>` 与 CSP meta；重写 data-src/data-href/lowsrc/src/href/action/poster/srcset/meta-refresh 中的地址（相对地址先按页面 URL 解析为绝对；#、javascript:、data:、mailto:、tel:、blob:、about:、ftp:、ws:、wss: 前缀跳过；`//` 补 https:）；**注入 `<base>` 指向代理页自身**（:224，兜底未命中规则的相对地址——相对解析会落在 /api/browser/p/<其他段> 被 400 拒绝，不误取他站资源，:158-160 注释）；每个代理 URL 都拼 `?pt=`（无 JWT 可用时现签一枚，:342-347）。超大页面（>8MB）不重写原样透传（:349-356）。非 2xx HTML：原样透传错误页主体（:360-364，**不做字符集转换**）。
- 字符集（:233-283）：按 Content-Type charset / `<meta charset>`（前 4KB 嗅探）转 UTF-8——GB18030（gbk/gb2312/gb18030）、Big5、UTF-16LE/BE、cp1252、ISO-8859-1；未知字符集按 UTF-8 原样输出（中文站点 GBK 防乱码，:234 注释）。
- 非 HTML：字节透传，`Cache-Control: public, max-age=300`，上限 `browserMaxRes = 128MB`（:53、:368-372）。

**⑥ 异常点**：
- **被代理站点的 JS 在本源上下文运行**：代理页与 CloudPan 同源，目标站脚本可读页面、拿 pt、发同源请求。pt 仅在 /api/browser 组有效且 30min 过期（设计上有界），但「同源执行第三方内容」是本方案的固有风险面，文件头注释未明示这一点（只列了功能限制）。
- 非 2xx HTML 分支不调 toUTF8（GBK 站点的 404 页会乱码）——与 2xx 分支不一致，属小瑕疵。
- 重写用正则而非解析器：内联 JS 中的 URL、CSS url() 等不重写（v1 已知限制 :20-22 有述）。
- `pt` 出现在每个代理 URL 的查询串——服务器访问日志已对 pt 打码（注释引用 main.go），但 pt 会进入目标站脚本可读的 DOM（见上条）。
- Proxy 的 502/400 错误也带 SAMEORIGIN 覆盖头（注释 :288-289 知情：让错误 JSON 能在 iframe 内渲染）。

---

## 9. webhook.go（455 行，任务书约 404）

**①**：`server/internal/handler/webhook.go`，455 行。

**② 职责**：B16 出站 Webhook——把文件/分享变更事件外发成 HTTP POST，供 n8n / HomeAssistant / 自建自动化接管（文件头注释 :1-16，借鉴 Nextcloud Webhooks、Gitea webhooks）。

**③ 对外接口**：
- `WebhookHandler{}`（:318；router.go:188 `wh := &WebhookHandler{}`）。
- 路由（router.go:189-195，均 `AppGate("webhook")`）：`GET/POST/PUT/DELETE /api/webhooks`（List/Create/Update/Delete）、`GET /api/webhooks/events`（ListEvents，:419）、`POST /api/webhooks/test`（TestFire，:424）、`GET /api/webhooks/deliveries`（RecentDeliveries，:439）。
- 事件入口（供其它 handler 调用）：`emitFileEvent(actor *model.User, event string, policyID uint, path string, name string, extra map[string]interface{})`（:123）。
- `startWebhookWorker()`（:258）：投递 worker，**由 tasks.go:51 `sweepLoop` 首行拉起**（与清扫同生命周期，注释 :257）。
- 事件目录（:42-53，10 种）：file.create（上传落盘）、file.mkdir、file.write（文本保存）、file.rename、file.move、file.copy、file.delete、file.restore（版本还原）、share.create、share.cancel；空 Events = 订阅全部。

**④ 依赖与被依赖**：
- 依赖：model（Webhook/WebhookDelivery 表）、dto、middleware（AppEnabled/CurrentUser）、`validateFetchURL`（ssrf.go:58）与 `ssrfCheckRedirect`（ssrf.go:122）、`truncate`（update.go:530）、`parseUintQuery`（office.go:61）。
- 被依赖（emitFileEvent 调用点，实测 13 处）：fs.go:411(mkdir)、453(rename)、540(move)、745(copy)、949(copy/转存)、1048(move/跨策略)、1085(delete)、1234(write)、2275(restore)；upload.go:540(create，秒传合并后)；share.go:153/187(share.create/cancel)；usershare.go:710(delete，共享删除)。
- 投递 worker 挂接：tasks.go:39-46 `InitTaskPool` → `go pool.sweepLoop()` → tasks.go:51 `startWebhookWorker()`。

**⑤ 关键逻辑与数据流**：
- 两层钩子：`user_id=0` 全局钩子（管理员配，对所有人所有事件生效）；`user_id>0` 用户自建（只管自己文件事件）（:7-8 注释）。
- emitFileEvent（:123-194）：事件白名单过滤 → AppEnabled 门（见⑥异常）→ 查 `enabled AND (user_id=0 OR user_id=uid)` 钩子 → 逐钩子按 Events JSON 订阅列表 + PathRegex（`webhookRegex` sync.Map 编译缓存，钩子更新/删除时失效 :387/:399）过滤 → **payload 对同一事件只构造一次**（所有命中钩子内容一致，:144 注释）→ 每命中钩子插一行 `WebhookDelivery{status:"pending", next_try:now}`。失败只影响自身，绝不影响业务响应（:121 注释——实际实现是静默 return，连日志都没有）。
- 持久化队列与投递（:196-279）：worker 每 5s 扫 `pending AND next_try<=now`，Limit 20，按 id 序逐条 `webhookDeliver`；指数退避表 `webhookBackoff = [30s, 2m, 10m, 1h]`（:198）；成功（<300）→ delivered；失败重试到第 5 次判 failed（attempts>4，:246-251，与文件头「5 次后判 failed」一致）；钩子被删/停用 → 直接 failed（:202-209）。
- 投递时**再校验一次 URL**（:210-214，防保存后 DNS 重绑定/配置漂移）；签名：`X-CloudPan-Signature: sha256=hex(HMAC-SHA256(secret, body))`（:232-236，配了 secret 才带，GitHub Webhooks 同款）；另带 `X-CloudPan-Event` 头与 UA `CloudPan-Webhook/1.0`；10s 超时。
- 出站 SSRF（:84-111）：默认 `validateFetchURL`（内网/回环 IP 字面量拒绝）；`CP_WEBHOOK_ALLOW_PRIVATE=1|true` 显式放开同内网（自托管 n8n/HA 常在同局域网；Gitea ALLOW_LOCAL_WEBHOOKS 同款全局运维开关，只影响 webhook 不影响离线下载）——放开时仍拒绝未指定地址与链路本地字面量（云元数据留缝堵死，:95-96 注释）；放开时重定向复检同步放宽（`redirectCheck = nil`，:215-218，注释称"运维知情选择"）。
- 队列保鲜（:271-276）：每 720 tick（~1h）清扫——delivered 超 7 天删除；pending 超 24h 判 failed（陈旧事件重放只会误导自动化）。
- CRUD 权限（`own`，:404-416）：普通用户只能动自己的钩子；管理员可动全局（user_id=0）——**管理员也不能动别人的用户钩子**；Delete 连带把 pending 投递置 failed（:398）；TestFire 走真实队列与签名路径发 `__test__` 事件（:424-436）；RecentDeliveries 最近 50 条（管理员含全局，:439-455）。

**⑥ 异常点**：
- **emitFileEvent 的门控逻辑可疑**（:127-129）：`if !model.AppEnabled("webhook") && (actor == nil || actor.Role != "admin") { return }`——webhook 功能被管理员**全局停用**时，非管理员 actor 的事件被拦，但 **admin actor 触发的事件仍会投递**。语义上「停用」应对所有事件生效；现状是停用后管理员操作照样外发。注释「管理员全局停用（AppGate 同源开关）」未解释为何豁免 admin，疑为逻辑写反或意图不明。
- **文件头注释宣称「与离线下载同一套 SSRF 三层防护」，但投递客户端不是 ssrfHTTP**（:219 自建 `http.Client`，默认 Transport）：`validateFetchURL` 与 `ssrfCheckRedirect` 都只查 **IP 字面量**（ssrf.go:58-74、:121-134），第三层「拨号层 DNS 复检」只存在于 ssrfHTTP 的 DialContext（ssrf.go:148-159）。因此**默认配置下**，一个解析到内网/回环 IP 的域名可以通过保存与投递校验，webhook payload 实际会被 POST 到内网目标——注释与实现不符，属实质 SSRF 缺口（低危：需管理员先配置钩子，但配置者未必意识到域名可解析到内网）。
- `_ = created`（:193）：计数后未使用的死赋值。
- emitFileEvent 的 DB 查询失败静默 return（:136-138），无任何日志——排查「为什么没收到 webhook」时无线索（与 :121「失败只记日志」的注释不符：实际连日志都没记）。
- TestFire 的 `__test__` 事件不在 webhookEvents 目录内——接收端若按事件名分发会收到未知事件（有意为之，便于验证连通）。
- worker 无并发控制：每 5s 最多 20 条串行投递，单条最坏 10s 超时——积压时消化速率有限（<3 条/5s 的稳态上限低于 20 条/tick 的扫描速率，长期积压会排队，可接受但值得知道）。

---

## 10. bt.go（248 行，任务书约 225）

**①**：`server/internal/handler/bt.go`，248 行。

**② 职责**：**BT/磁力链离线下载**（回答任务书问题 7：bt.go 就是 BT 离线下载实现，不是网盘同步）。用 anacrolix/torrent v1.61.0 纯 Go 客户端（DHT+tracker，`NoUpload = true` 纯下载不上传，:52），任务完成后把内容导入网盘。是 TaskPool 体系的一种任务类型（与 offline HTTP 下载、压缩、解压并列）。

**③ 对外接口**（无 HTTP 路由，全部是 TaskPool 内部方法）：
- `(*TaskPool).runBT(t *model.Task) error`（:32）——tasks.go:357-358 `case "bt": err = p.runBT(t)` 派发。
- `(*TaskPool).mkdirChain(d interface{ Mkdir(dir string) error }, vp string) error`（:209，结构化接口参数，任何有 Mkdir 的 driver 均可）。
- `(*TaskPool).setTaskMsg(id, msg)`（:227）、`saveProps(id, props)`（:231）。
- `sniffOfflineKind(url) string`（:237）：magnet: 前缀或 http(s) 且 .torrent 后缀 → "bt"，否则 "http"——tasks.go:860 用它给离线下载请求分型；tasks.go:869-888：kind=="bt" 时要求 `model.AppAllowed("bt", user)` 且任务 type 置 "bt"。
- `btProps` 结构（:20-29）：序列化进 Task.Props（url/policyId/dest/name/kind/rtName/seeds/peers）。

**④ 与 InitTaskPool 的关系（任务书问题 7）**：main.go:126 实际调用为 `handler.InitTaskPool(site.Fs, cfg.Sub("bt_tmp"))`（**任务书写 StartTaskPool，代码实名 InitTaskPool**，tasks.go:39）。`cfg.Sub("bt_tmp")` = 数据目录下 bt_tmp 子目录，注入 `TaskPool.BtDir`（tasks.go:31、:40）。runBT 用 `dataDir = BtDir/<taskID>` 作为 torrent 客户端的 DataDir（:46-47），**defer os.RemoveAll(dataDir)** 任务结束即清理（:48）——bt_tmp 是纯中转盘，内容导入网盘后删除。

**⑤ 关键逻辑与数据流**（runBT，:32-206）：
1. 解析 Props → 查 Policy → `p.Svc.DriverFor(&policy, userOfID(t.UserID))`——**任务结果落回属主隔离目录**（:41 注释）。
2. 种子来源二选一：magnet: → `client.AddMagnet`；http(s) .torrent → **ssrfHTTP.Get**（SSRF 防护客户端）下载，100MB 上限（`maxTorrent = 100<<20`，:68，注释：.torrent 正常 KB 级），落盘 meta.torrent 后 `AddTorrentFromFile`；StatusCode≥400 报错（:77-79）。
3. 等元数据：`<-tr.GotInfo()` 或 **3 分钟超时**（:92-96，磁力链需 DHT/PEX 发现）；取 `BestName()` 回写 props.RTName。
4. **硬性总量上限 20GB**（:102-105，注释：恶意种子可虚报/携带超大内容，先卡死再下载；`total>>20` 的 MB 换算）；**配额预检**（:106-115）：已知总大小且 `quotaExceeded` 则不开始下载（与组配额同一套 fs.go:592 判断）。
5. `tr.DownloadAll()` → 2s 轮询进度循环（:118-134）：取消检查 → 百分比进度 → seeds/peers 计数回写 props。
6. 导入网盘（:136-205）：`defer p.accountQuota(t, &imported)` 配额记账。**单文件种子**：尝试多个物理路径候选（`dataDir/<DisplayPath>`、`dataDir/<info.Name>`、组合路径，:153-172，注释说明 anacrolix 的 API 怪癖——`f.Path()` 含种子名前缀、`DisplayPath()` 才是纯相对路径、物理布局 = dataDir/<info.Name>/<相对路径>）；目标虚拟路径 = `fscore.Join(props.Dest, DisplayPath)`。**多文件种子**：`dest/<RTName>/<相对路径>` 目录树，`mkdirChain` 逐级建（:208-225，已存在报错忽略），逐文件 `importOne`（Open 物理文件 → 计字节 → `d.CreateFile`，保留秒传台账）。
7. 任务失败/取消路径：`defer os.RemoveAll(dataDir)` 清中转；取消在进度循环与多文件导入循环内都检查（:120、:190）。

**⑥ 异常点**：
- **setTaskMsg 把进度消息写进 Task.error 列**（:227-229）——「正在获取种子信息…」这类非错误信息占用 error 字段，schema 语义过载（前端大概按任务状态区分展示）。
- **配额记账时机**：`importOne` 先 `imported += fi.Size()` 再 `d.CreateFile`（:148-151）；`defer accountQuota` 在**任何返回路径**（含错误返回）都会执行——若 CreateFile 失败，已计入的 imported 字节仍会被记账，失败任务也可能扣配额（除非 accountQuota 内部有成功判定，未读 tasks.go 该函数，列为疑点）。
- 进度循环**无整体超时**：无人做种的磁力链会一直挂着（仅靠用户取消 + tasks.go:217 的旧任务清扫 `created_at < cutoff` 删除 offline/bt 任务兜底）。
- 多文件导入中 `fscore.Join` 出错 `continue` 静默跳过该文件（:195-197）——部分文件丢失无显式报错。
- 单文件路径未找到的错误信息把候选路径列表回显给任务 error（:171），信息泄露面极小（属主自己的任务），可接受。
- `mkdirChain` 对每级 Mkdir 错误一律忽略（:222，"已存在会报错"），真错误（如权限）被吞——依赖后续 CreateFile 报错兜底。

---

## 组内调用关系（本批文件之间 + 与周边）

```
main.go
 ├─ :126 handler.InitTaskPool(site.Fs, cfg.Sub("bt_tmp"))   → tasks.go TaskPool
 │        └─ sweepLoop → :51 startWebhookWorker()            → webhook.go 投递 worker
 │        └─ :357 case "bt" → runBT(t)                        → bt.go（ssrfHTTP、fscore.DriverFor、quotaExceeded/accountQuota）
 ├─ :128 handler.RegisterDav(r, site.Fs)                      → webdav.go（DavAuth→auth.go 锁定/loginFails；davRejectIfEditLocked→filelock.go）
 ├─ :129 handler.RegisterS3(r, site)                          → s3.go（openSecret→secrets.go）→ s3fs.go s3Backend → fscore.DriverFor
 └─ web.Register(r) → router.go
      ├─ :82-85  /api/me/s3*            → s3.go S3Status/S3Create/S3Reset/S3Delete（AppGate("s3")）
      ├─ :188-195 /api/webhooks*        → webhook.go（AppGate("webhook")）
      ├─ :260 NewTerminalHandler(cfg.Secret)                   → sshfs.go（termSecret 注入）
      │    ├─ :262-263 /api/terminal/ws|platform               → terminal.go（startLocalShell→terminal_unix/windows.go；sshDial 在 terminal.go）
      │    ├─ :264-268 /api/terminal/conns*                    → sshfs.go（加密落库 UserSetting）
      │    └─ :269-272 /api/terminal/fs/*                      → sshfs.go（withSFTP 池化连接；sshPoolEvict）
      └─ :277-280 /api/browser/*       → browser.go（bh.auth：JWT ?t= 或 pt 票据；validateFetchURL/ssrfHTTP→ssrf.go）

emitFileEvent 生产侧（不在本批）：fs.go×9、upload.go×1、share.go×2、usershare.go×1 → webhook.go
sshConnCfg/sshDial/encodePublicKey/decodePublicKey：定义在 sshfs.go，被 terminal.go 复用
共享安全原语：ssrf.go（validateFetchURL/ssrfCheckRedirect/ssrfHTTP）被 browser.go、webhook.go、bt.go 三方复用
```

## 改动痕迹

1. **S3Key 唯一索引修复（任务书所指 commit 96919fb）**：镜像无 .git 不可直接核对提交号，但修复痕迹完整在位——model.go:52-54 注释明记「旧版非空 string+默认 '' → 第二个无 S3 账号建号撞 MySQL 1062，S3Key 改指针存 NULL」；s3.go:298 S3Delete 写 NULL 并注明「避免撞唯一索引」。同组报告 01-infra-model.md:102 独立佐证同一结论。
2. **ConPTY 修复史**：terminal_windows.go 的 conptyBroken 永久回退闩（:22-24）、父进程关闭已交付管端防槽位泄漏（:95-100、:221-225 两处同款注释）、管道模式 \r→\n 转换注释（:229-230）——均为事故后修复的叙述性注释，痕迹明显。
3. **B 编号研究文档体系**：B13（webdav.go:67 编辑锁）、B16（webhook.go:3 头部）、C1（s3.go:3、s3fs.go:3）——注释与 docs 研究文档编号对应，近期成体系开发。
4. **TOFU 回写时机注释**（terminal.go:507「认证失败类错误不保留 TOFU 密钥」）——安全细节打磨痕迹。
5. 任务书与代码的小出入：`StartTaskPool` 实为 `InitTaskPool`；sshfs.go 实际 851 行（任务书约 787）等行数偏差普遍存在，以本报告实测为准。

## 疑点列表（按严重度排序）

1. **webhook.go SSRF 缺口（注释与实现矛盾）**：文件头宣称「与离线下载同一套 SSRF 三层防护」，但投递用自建 http.Client（:219）而非 ssrfHTTP，缺拨号层 DNS 复检；validateFetchURL/ssrfCheckRedirect 均只查 IP 字面量。**默认配置下域名解析到内网/回环即可收 payload**。建议改用 ssrfHTTP 或补 DNS 复检。
2. **webhook.go:127 停用门控疑似写反**：`!AppEnabled("webhook") && (actor==nil || actor.Role!="admin")` → 功能停用后管理员触发的事件仍投递。意图不明，需产品语义确认。
3. **s3fs.go:109 BucketExists 等值比较**：`err == gofakes3.ErrNoSuchBucket` vs policyFor 返回的 `gofakes3.BucketNotFound(bucket)`；若后者为包装错误则 HEAD bucket/rclone 探测的 404 语义失效。本地无 vendor/模块缓存无法核实，需对 gofakes3 v1.2.0 源码确认。
4. **s3.go SigV4 不绑定请求体**：payload hash 采信客户端声明值、服务器不读 body 验证——签名对 PUT body 无完整性约束；不支持 chunked（STREAMING-*）签名。
5. **bt.go 配额记账**：imported 在 CreateFile 成功前累加，defer accountQuota 在失败路径也执行——失败任务可能扣配额（需核 tasks.go accountQuota 实现）。
6. **s3.go:197 死代码**：u.Disabled 检查不可达（查询已过滤）。
7. **browser.go 同源执行第三方内容**：被代理站点 JS 与 CloudPan 同源运行，可读取页面内 pt（有 30min TTL + 路由组限定，风险有界但未在注释中声明）。
8. **sshfs.go FSUpload 无大小/配额限制**：直传远端目标机，服务器侧无上限（与网盘上传泵的差异，疑似有意）。
9. **sshfs.go withSFTP 双写边缘**：FSDownload 中途断流后 dto.Fail 会在已开始的 200 响应流尾部追加 JSON。
10. **webdav.go**：MemLS 锁重启即失；「423 locked」文案实际被库转为 5xx；resolve 不滤策略 status（靠入口预检兜底）。
11. **bt.go setTaskMsg 占用 error 列**存进度消息（schema 语义过载）。
12. **terminal.go:510 `_ = client` 死代码**；runSSH 退出码恒 0/1；Platform 与 localShells 两份硬编码清单。
13. **webhook.go emitFileEvent DB 失败静默无日志**（与 :121 注释「失败只记日志」不符）。
14. **sshfs.go maskSSHErr 只掩 "password" 字面量**，凭证掩码能力弱。

（报告完）