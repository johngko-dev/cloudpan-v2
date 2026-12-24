# 05 · handler 重读报告：共享 / 管理端 / 通知推送 / 周边

重读日期：2026-12-14。依据：本地镜像磁盘文件（无 .git，无法核对提交状态）。
路径前缀均为 `server/internal/handler/`。行数为磁盘实际行数。

---

## 1. usershare.go（717 行）——站内用户共享

**职责**：把目录共享给其他注册用户/用户组/所有人（ro 只读、rw 可写），以及被共享者的内容访问（列表/预览/下载/分片上传/删除）。

**结构**：`type UserShareHandler struct{ Site *SiteHandler }`

**路由**（router.go:236-252，`ug` = 登录组）：
- `GET /api/users` → `Users`、`GET /api/groups` → `Groups`（无 AppGate，登录即可）
- `POST /api/usershares` → `Create`、`GET /api/usershares` → `Mine`、`DELETE /api/usershares/:id` → `Cancel`（挂 `AppGate("usershare")`）
- `GET /api/usershares/with-me` → `WithMe`（**不挂个人 AppGate**）
- 消费端点（不挂个人 AppGate，仅受 handler 内 `shareFeatureOn` 全局开关约束）：`GET /api/shared/:id/info|list|raw|download` → `Info/List/Raw/Download`
- 写端点（挂 AppGate）：`POST /api/shared/:id/mkdir|upload|upload/init|delete` → `Mkdir/Upload/UploadInit/Delete`
- router.go:237 还把 `ush.loadShareByID` 注入 `office.LoadShare`（Office 编辑器读共享盘文件）。

**关键逻辑**：
- `Create`：非 admin 需组 `AllowShare`；目标类型 user|group|all（空= user 兼容旧客户端）；不能共享给自己；builtin 策略非 admin 不可共享；只共享文件夹；perm 非 "rw" 一律归 "ro"；整盘共享（path="/"）展示名用策略名+盘符；去重条件 = owner+targetType+targetId+policy+path。
- 可见性 `shareVisibleWhere`（:169）：`(target_type='user' OR target_type='') AND target_id=? OR (target_type='group' AND target_id=?) OR target_type='all'`——依赖 AND 优先级高于 OR，语义正确；target_type 空串为历史数据按 user 处理。
- `loadShareByID`（:229）：可见性过滤 → 策略存在且非 disabled → `Fs.DriverForShare(&p, userOfID(sh.OwnerID))` 用**创建者**的隔离目录解析驱动。
- `userShareFull`（:256）：`fscore.Clean` + 前缀包含检查防越界；Path="/" 时任何规整后绝对路径都放行。
- `Upload`（:447）：rw；B13 协作硬锁 `rejectIfEditLocked`；配额按**共享创建者**：`add = fh.Size - existingSize(d, vp)` → `ownerQuotaPrecheck` → 落盘 → `commitQuotaUpload` 条件更新兜底，失败则 `HashPathGone + os.Remove` 回滚。
- `UploadInit`（:516，**WIP 已落地**）：入参含 `Strategy string // 同名策略 skip|overwrite|rename；空=overwrite`。实现（:563-584）：skip 且同名同大小 → 直接返回 `{instant:false, skipped:true, path}`；rename → `uniqueName(d, full, in.Name)` 取 `path.Base` 重 Join；其余/空 → 覆盖。之后 B13 锁、活跃会话上限 10、`ownerQuotaPrecheck`、`Fs.InitUpload(x.user.ID, sh.OwnerID, sh.PolicyID, full, ...)`（会话属主=上传者，配额属主=创建者）；秒传分支复用 `UploadHandler.instantUpload`。
- `Delete`（:656）：rw；B13 锁逐条检查；**删除前**统计释放量（目录用 `entryBytes` 递归，注释明确"否则退款不足"）；清理版本（目录 `PurgeDirVersions`、文件 `DeleteVersions`）；`addQuota(sh.OwnerID, -released)` 对称退还给创建者。
- `ownerQuotaPrecheck`（:632）：查创建者（quota_mb/group_id/used_bytes）+ 创建者的组 → `effectiveQuotaBytes` → `!limited || used+add<=limit` 放行；超限 `NotifyQuotaExceeded` + 403（文案点名"共享创建者"）。

**与 upload.go 的 strategy WIP 核对**：upload.go:198-222 的 Init 有同构实现（skip/rename/overwrite 语义、20GB 上限、分片 [1KB,64MB] 收敛默认 8MB、活跃会话上限 10 全部一致）。两处差异：
1. upload.go 在 strategy 之前查 `p.ReadOnly` 与 `d.Capabilities().Upload`；usershare UploadInit **不查**这两项（只经 loadShareByID 查了策略 status）。
2. B13 锁检查位置不同：upload.go 在 strategy **之前**按原名查锁；usershare 在 strategy **之后**按（可能改名后的）vp 查锁。rename 场景下行为不一致（原名被锁时 upload.go 拒绝、usershare 放行生成新名文件）。
镜像无 .git，无法验证"未提交"状态；只能确认两处代码均已存在且语义同批。

**配额判定一致性（与 storage/upload 体系）**：`ownerQuotaPrecheck` 的判定式 `!limited || u.UsedBytes+add <= limit` 与 upload.go:95 `quotaWouldExceed`（:117 同式）、fs.go:592 `quotaExceeded`（`limited && used+add > limit` 取反）、fs.go:653 `commitQuotaCore` 条件 UPDATE `used_bytes + delta <= limit` **完全一致**；组语义一致（一律按属主所在组，属主无组则仅看个人 QuotaMB）。但 `ownerQuotaPrecheck` 是第 4 份手抄判定式，没有复用 `quotaExceeded`——fs.go:588 注释明言抽 `quotaExceeded` 就是为了"改一处漏一处"，此处仍是重复实现（可改为 `!quotaExceeded(&u,&g,add)`）。

**异常点**：
- :324/:335 `List` 内 `rootPrefix := sh.Path + "/"` 赋值后仅 `_ = rootPrefix`——**死代码**（且 Path="/" 时会得到 "//"）。
- `decorate`（:186）每条共享逐项查 owner/target——**N+1 查询**；对照 admin.go `UserShareAudit` 明确写了批量查询避免 N+1，此处未优化。
- `Users`/`Groups` 向任意登录非游客用户枚举全部用户名/昵称/头像与全部组名——用户枚举面（注释表明是有意，但属隐私敏感）。
- `Cancel`（:215）按 id+owner_id 删除，不校验存在性，恒返回 OK。
- UploadInit 缺驱动上传能力/只读检查（见上）。
- Delete 退款走非原子 `addQuota`（负增量下限钳 0，fs.go:620 `quotaExpr`），与正向提交的原子模式不对称，但负向无超卖风险。

---

## 2. admin.go（802 行）——管理端

**职责**：`AdminHandler{Site}`，仪表盘/用户/用户组/存储策略/站点设置/审计日志/通知记录/分享审计/站内共享审计。全部挂在 router.go:298 `ag := api.Group("/admin", Auth, AdminOnly())` 之后——**权限校验靠路由层中间件**，handler 内不再验角色。

**端点全清单**（router.go:301-348）：
| 路由 | handler |
|---|---|
| GET /admin/dashboard | `Dashboard` |
| GET /admin/system | `SystemInfo`（AppGate system_monitor；实现在别处文件） |
| GET/POST /admin/users；PUT /admin/users/:id；PUT /admin/users/:id/password；DELETE /admin/users/:id | `UserList/UserCreate/UserUpdate/UserResetPassword/UserDelete` |
| GET/POST /admin/groups；PUT /admin/groups/:id；DELETE /admin/groups/:id | `GroupList/GroupSave/GroupSave/GroupDelete` |
| GET/POST /admin/policies；PUT /admin/policies/:id；PUT /admin/policies/:id/status；DELETE /admin/policies/:id | `PolicyList/PolicyCreate/PolicyUpdate/PolicyToggle/PolicyDelete` |
| GET/PUT /admin/settings | `SettingsGet/SettingsSet` |
| GET /admin/transcode/probe | `AdminTranscodeProbe`（别处文件） |
| GET /admin/update/check；POST /admin/update/start；GET /admin/update/status|history | UpdateHandler（别处文件） |
| POST /admin/office-test；GET/POST /admin/office-dses | OfficeHandler（别处文件） |
| GET /admin/logs；GET /admin/logs/export | `LogList/LogExport` |
| GET /admin/notifications | `NotificationList` |
| GET /admin/tasks | `TaskList` |
| GET /admin/shares；DELETE /admin/shares/:id | `ShareAudit/ShareDelete` |
| GET /admin/usershares；DELETE /admin/usershares/:id | `UserShareAudit/UserShareCancel` |
| POST /admin/apps/:key/toggle | `AppToggle`（apps.go） |

**ResetAdminPassword / RenameAdminUsername**：**不在 admin.go**，实际位于 `secrets.go:65 / secrets.go:86`（任务描述与代码位置不符，以代码为准）。由 main.go:58 / main.go:77 的 CLI 子命令（reset-admin / rename-admin）调用。实现：都取 `role='admin' ORDER BY id` 的**首个**管理员；ResetAdminPassword 要求新密码 ≥8 位、bcrypt 哈希、`token_ver+1` 注销全部旧 JWT；RenameAdminUsername 校验 `model.IsValidAdminUsername`（2-32 位字母数字下划线短横线）、查重、`token_ver+1`。注释明确攻击面假设："能碰服务器 shell 的人本就能读写数据库"。

**关键逻辑**：
- 用户：`UserCreate` 用户名合法性 `validNewUsername`（fs.go 等处）、查重、role 白名单（非 admin 归 user）、缺省组回退 `is_default`、配额 `normalizeQuotaMB`（<0→-1 随组，0→不限量，>0 封顶 1PB=1024*1024 MB）。`UserResetPassword` 同步 `token_ver+1`（TokenVer 不变量）。`UserDelete` 仅禁删自己，**只删用户行**，不清理其文件/分享/会话/共享关系。
- 用户组：`GroupSave` 创建/更新一体（ID=0 创建）；更新路径真实错误进日志、接口回通用文案；失效缓存 `model.InvalidateAppPermCache` + `middleware.InvalidateGroupCache`。`GroupDelete` 有用户时拒绝。
- 策略：`PolicyList` 是 admin 专用 DTO，**含 options（密钥）**（普通用户接口不暴露）。`PolicyCreate` 拒绝 builtin；local 盘跨平台路径校验（非 Windows 拒绝反斜杠、必须绝对路径、`fscore.NewLocal` 探测可用）；唯一约束冲突（盘符重复）转友好文案。`PolicyUpdate` 拒绝 builtin；`PolicyToggle` 只挡 builtin。`PolicyDelete` 拒绝 builtin、检查外链 `model.Share` 引用。
- 站点设置：`siteSettingKeys` 白名单（:458-468，含 onlyoffice_jwt、notify_email_*、update_* 等 31 键），先整批校验后写入；`notify_email_pass` 落库前 `sealSecret`（enc:v1: AES-GCM，secrets.go）；写完 `InvalidateSiteSettings`。
- 审计/记录：`LogExport` CSV 流式导出（UTF-8 BOM 防 Excel 乱码，上限 20000 条、批 500）。`NotificationList` 注释记录 GORM 陷阱：**不用 JOIN+Select(\*, users.username)**——实测会把 cleared 列误映射为 true，改为查通知后 Go 内拼装用户名。`UserShareAudit` 批量取属主/目标/策略名避免 N+1。
- `ShareDelete` 先取 token 再删行，并清理 `sharedata/<token>/` 加密目录。

**异常点**：
- `Dashboard`（:26-39）注释写"最近 7 天新增用户"，但代码**没有**该统计——陈旧注释/未完成功能。
- `PolicyUpdate`（:398）status 取自 **query 参数** `c.Query("status")`，而 router 另有 PUT /policies/:id/status → `PolicyToggle` 走 body——冗余/历史遗留入口。
- `PolicyToggle`（:423）`UpdateColumn("status", in.Status)` **不校验取值**（任意字符串可写入；消费端只认 "disabled"）。
- `PolicyDelete` 只查外链 Share，**不查 UserShare 引用**——删除策略会留下悬空站内共享（消费时 loadShareByID 报"存储已失效"，尚可接受但无提示）。
- `UserUpdate` 无自我降权防护：admin 可把自己 role 改成 user（`UserDelete` 有禁删自己，`UserUpdate` 没有对应防护）；也可把最后一个管理员降级。
- `GroupSave` 不强制 is_default 唯一——可存在多个默认组（UserCreate 取 `First(is_default)` 结果不确定）。
- `GroupSave` 创建路径只失效组缓存、未调 `InvalidateAppPermCache`（更新路径有）——新组无成员，影响有限但不一致。

---

## 3. notify.go（367 行）——站内通知 + SSE

**职责**：通知写入（DB）、每用户保留量裁剪、SSE 实时推送、外发（webhook/SMTP 邮件）、配额超限提醒。**实时通道是 SSE（不是 WebSocket）**；终端才是 WS。

**数据流**：`Notify(userID, typ, title, content, refID)`（:70，包级函数，供全代码库调用）→ 内容截 512 rune → 写 `model.Notification` → 每 20 条（`notifyTrimEvery`）异步触发 `trimNotifications`（保留最近 `notifyKeep=200` 条/用户）→ `hub.publish`（内存 SSE 广播，每订阅者缓冲 16，满则**丢弃**，前端 30s 轮询兜底）→ `dispatchOutbound`（异步 goroutine：webhook POST JSON + Bearer token、10s 超时；`notify_email_enabled` 时 SMTP——465 隐式 TLS `smtpSendImplicitTLS`，其余 `smtp.SendMail` STARTTLS；密码经 `openSecret` 解 enc:v1:）→ Title 非空时异步 `pushUser`（push.go，B9 Web Push）。`sweepNotifications` 由 tasks.go:57 sweepLoop 每小时兜底。

**端点**（router.go:224-229，全部挂 `AppGate("notify")`）：
- `GET /api/notify` → `List`（limit 默认 50、上限 200，`cleared=false`）
- `GET /api/notify/unread` → `Unread`
- `GET /api/notify/stream` → `Stream`（SSE：`?t=` JWT 鉴权——EventSource 无法带自定义头，该参数在访问日志脱敏集内；hello 事件 + 15s ping 心跳 + notify 事件；**必须显式 Flush**，注释解释 c.SSEvent 只渲染不 flush 的 4KB 缓冲陷阱）
- `POST /api/notify/read` → `Read`（{id} 单条 / {all:true} 全部）
- `POST /api/notify/clear` → `Clear`（软清除 cleared=true，数据保留供审计，写审计日志）

**异常点**：
- `NotifyQuotaExceeded`（:271）24h 内同用户 type='quota' 去重防刷屏。
- 裁剪触发是**全局计数器** `notifySeq`（每 20 条全局写触发一次该用户裁剪）——稀疏写入用户的 200 条上限实际靠每小时 sweep 兜底；注释已说明，属有意取舍。
- `Stream` 无每用户连接数上限；hub 为单实例内存语义（注释明示）。
- `Unread`/`Read` 用反引号 `` `read` `` 列名——MySQL/SQLite 均兼容，无问题但依赖引号语法。
- 邮件 Subject 双重 base64（RFC2047 ?B? 编码）——正确但非常规；正文纯文本。

---

## 4. push.go（348 行）——B9 Web Push

**职责**：把站内通知实时推到已订阅的浏览器/PWA。纯 stdlib + x/crypto 实现 RFC 8291（aes128gcm）+ RFC 8188（记录分帧，`pushRecordSize=4096`）+ RFC 8292（VAPID ES256 JWT）。VAPID P-256 密钥首启生成、以 hex JWK 存 SiteSetting `vapid_keys`。

**端点**（router.go:104-108）：`GET /api/push/vapid` → `VapidPublicKey`（65B 未压缩点 base64url，无 AppGate）；`PUT /api/push/subscribe` → `Subscribe`（AppGate push；endpoint 必须 https；OnConflict user_id+endpoint upsert）；`DELETE /api/push/subscribe?endpoint=` → `Unsubscribe`（AppGate push）；`GET /api/push/subs` → `Mine`（限 50 条，回 host 脱敏）。

**发送流**：`Notify()` 落库后异步 `pushUser` → 逐订阅 `pushOne`：VAPID JWT（claims aud=端点 origin、exp 12h、sub 硬编码 `https://github.com/johngko/cloudpan`）→ `webpushEncrypt`（HKDF-SHA256：IKM 用 "WebPush: info\0"+uaPub+cePub info，CEK 16B / nonce 12B 派生自 "Content-Encoding: aes128gcm\0" / "Content-Encoding: nonce\0"；明文按 rs-16 分块，块间分隔符 0x01 续 / 0x02 末，整条 AES-GCM；头 salt(16)+rs(4B BE)+idlen(65)+uaPub(65)+cePub(65)+密文）→ POST 端点（TTL 86400、Urgency normal、Authorization: application/jwt=）。404/410 → `pushGone` 类型断言（`asGone`）→ 删除失效订阅；日志只打 host 不打 endpoint 全串（脱敏）。

**异常点**：
- `loadOrCreateVapid`（:50）：已存密钥校验失败（hex 解码/在曲线上）时**静默生成新密钥并 Save 覆盖**，不记日志——旧订阅将随公钥更换而失效且无痕迹。:56 注释记录了另一个坑：必须 hex 解码（big.Int.UnmarshalText 无前缀按十进制解析会静默归零）。
- :229 `if resp.StatusCode >= 400 && (resp.StatusCode == 404 || resp.StatusCode == 410)` 条件冗余（无实害）。
- VAPID `sub` 硬编码 GitHub 仓库 URL——AGENTS.md 规定项目不得推送 GitHub，claim 值与项目政策不一致（仅标识用途，无功能影响）。
- `Subscribe` 无每用户订阅数上限。
- 载荷固定 `Tag:"cloudpan"`、Body 截 200 rune（notify.go:92）。

---

## 5. apps.go（65 行）——系统功能清单

**职责**：应用商店/应用中心的"已内置"清单与启停。
- `GET /api/apps` → `(*SiteHandler).AppList`（:25）：遍历 `apps.Manifest`，合并 `model.SystemApp` 表的 Enabled（缺省用 `def.DefaultEnabled`），输出 key/name/icon/desc/version/enabled/allowed（`model.AppAllowed` 按当前用户组/个人权限解析）。用 `middleware.UserOrNil` 容错取用户。
- `POST /admin/apps/:key/toggle` → `(*AdminHandler).AppToggle`（:46）：`apps.Find(key)` 404 校验 → `model.SetAppEnabled` → 审计。
**异常点**：无明显问题。注意 AppList 定义在 SiteHandler 而 AppToggle 在 AdminHandler，跨结构体拆分是刻意的。

---

## 6. wallpaper.go（135 行）——外部壁纸同源代理

**职责**：`GET /api/fs/wallpaper?p=<base64url(URL)>`（router.go:114，无 AppGate）服务端代取用户自选外部图片，避免为壁纸放宽 CSP img-src。
**SSRF 防护链**：URL 解码后 ≤2048 字符；仅 http/https；`checkWallpaperHost` 拒绝环回/私网/未指定/链路本地/组播 + CGNAT 100.64.0.0/10 + 192.0.0.0/24 + 198.18.0.0/15；重定向 ≤5 跳**逐跳复检**；Transport 复用 `ssrfHTTP.Transport`（ssrf.go:140，拨号层 IP 复检，消除校验后二次解析的 DNS rebinding 窗口）；仅回 `image/*`；`io.CopyN` 截断 20MB；响应带 nosniff + private 缓存 1 天。
**异常点**：
- `checkWallpaperHost` 的文档注释（:90-93）仍写"校验后由默认 Dialer 再次解析 DNS……故不做 IP 钉死"，与 :53 实际复用 `ssrfHTTP.Transport` 拨号层复检**矛盾（陈旧注释）**——代码注释（:53）与函数注释（:91）互相打架，以后者为准。
- `isPublicIP` 未挡 TEST-NET 文档段（192.0.2.0/24、198.51.100.0/24、203.0.113.0/24）与 0.0.0.0/8 非零地址——风险低，记录备查。

---

## 7. collect.go（231 行）——B4 匿名文件收集

**职责**：CollectOnly 外链分享的匿名分片上传（复用普通上传的 UploadSession/分片管道，ShareToken 绑定会话，配额与落盘都归分享创建者，秒传对匿名关闭——hash 传空防探测他人盘）。
**端点**（router.go:41-46，`/api/s/:token` 组，AppGate share）：
- `POST /upload/init` → `(*ShareHandler).CollectInit`（IP 限速 30/min 突发 10）
- `PUT /upload/chunk/:sid/:idx` → `CollectChunk`（**无 IP 限速**）
- `POST /upload/complete` → `CollectComplete`（IP 限速同上）

**关键逻辑**：`guard`（token+提取码）→ 必须 CollectOnly 且 IsDir；单文件上限 **2GB**（严于普通上传的 20GB，注释明示）；分片越界收敛默认 **4MB**（普通上传默认 8MB）；属主组加载失败 → 400；`quotaExceeded` 预检（Init 时点，非原子）；同 share_token 活跃会话上限 `collectActiveCap=5`（429）；`Fs.InitUpload(owner.ID, 0, ...)` 后补写 `share_token` 列。`collectSession` 校验会话的 ShareToken 属于当前分享。Complete：幂等（merging/completed 直接 OK）→ 分片完整性 → CAS `uploading→merging`（RowsAffected=0 视为并发抢先）→ `mergeSem`（容量 4，upload.go:127）满则状态回滚 + 503 → 异步 `up.runMerge(ctx3{user:&owner, group:&g}, sess, &p, oldSize)`（配额在合并链路按属主提交）→ `Notify(owner.ID, "task", "收到收集文件", ...)`。
**异常点**：
- chunk 端点未挂 IP 限速（init/complete 挂了）——匿名者可无限速灌分片字节，仅受会话大小（2GB）约束。
- Init 配额预检用 `quotaExceeded`（读后判），真实提交在 runMerge——TOCTOU 窗口存在，但属全局统一模式（quotaWouldExceed 注释同述）。
- `model.DB.First(&g, owner.GroupID)`：创建者无组（GroupID=0）时 First 必失败 → 400"用户组不存在"，收集功能对无组用户不可用（边缘，未显式处理）。
- 收集文件同名不处理（无 strategy 参数）——直接覆盖语义由 runMerge/SaveVersion 决定（与 UploadHandler.Complete 一致）。

---

## 8. tags.go（241 行）——标签 + 最近打开

**职责**：账号级文件标签（FileTag/FileTagging，不动文件系统；FileTagging 冗余 Name/IsDir 供侧栏聚合）与"最近打开"（RecentOpen）。限额：每用户 30 个标签（`maxTagsPerUser`）、每路径 10 个（`maxTagsPerPath`）、最近记录 50 条（`recentKeep`）、TagObjects 限 2000 条。
**端点**（router.go:156-166）：`GET/POST /api/tags`、`PUT/DELETE /api/tags/:id`、`GET /api/tags/:id/objects`、`POST /api/tags/set`、`GET /api/fs/path-tags`、`GET/POST /api/recent`。均无 AppGate（游客由 guest 写白名单 default-deny 挡）。
**关键逻辑**：`validTagNameColor` 名称 1-32 rune、禁 <0x21 与 0x7f 控制字符；颜色严格 #rrggbb 十六进制。`TagSet` 整组替换语义（先删后建，只接受本人标签，顺带去重）。`RecentRecord` 尽力而为：非法入参静默返回 OK；delete+create upsert；≥50 条时裁剪。
**异常点**：
- `TagCreate`（:91）注释"同名标签（忽略大小写）视为重复"，但 SQL 是 `name = ?`——是否忽略大小写**取决于 DB collation**（MySQL 默认 CI、SQLite CS），跨方言行为不一致，注释与实现不完全对应。
- `TagUpdate` 改名时**不做同名查重**（与 Create 不一致）。
- `TagSet` 删旧建新非事务化——中途失败会留下空标签态（尽力而为语义，可接受）。

---

## 9. storage.go（177 行）——存储分析

**职责**：只读的"空间被什么占了"分析：`GET /api/fs/analysis?policyId=`（router.go:110，AppGateAny storage_analysis）。`fscore.WalkEntries`（上限 `anaMaxEntries=200000` 条目、`anaMaxDepth=12`）→ `BuildAnalysis`（大文件榜 `anaLargestN=50`）→ 本地盘补同内容多副本。
**多副本逻辑**（`localDuplicateGroups`，:80）：仅 local 盘；以**当前用户自己的可见根** `<策略根>/<UserDirOf(u)>` 为前缀过滤 `file_hash_copies JOIN file_hashes`（注释记录管理员也只统计自己文件，防虚拟路径换算越权）；`physToVirtual` 只回虚拟路径，前缀自身/".."越界一律回空串（防泄露服务器绝对路径）；`hardLinked` 用 `os.SameFile` 实测 inode（硬链接=秒传产物不占空间，前端据此提示）；组上限 200、每组路径上限 20；按 Size 降序。
**异常点**：
- :100-102 注释记录已修复的坑：**gorm 的 `Scan()` 返回 *gorm.DB 不是 error**，必须判 `.Error`，否则表达式恒真、永远提前返回"无重复"。
- LIKE 前缀拼接用 `filepath.Separator`——与 phys_path 存储分隔符一致（同机同 OS），跨 OS 迁移库时理论上失配（记录备查）。
- 台账查询失败降级为"无重复"+日志，不拖垮接口（:108-112）。

---

## 10. storage_test.go（57 行）

仅两个单测，覆盖 storage.go 的两个安全关键函数：
- `TestHardLinkedDetectsInode`：硬链接→true；同内容独立副本→false；路径不存在→false（不 panic）；文件系统不支持硬链接时 Skip。
- `TestPhysToVirtual`：前缀内正常映射（含中文目录）、前缀自身→""、前缀之外→""（越权防御）、/etc/passwd→""。
与实现语义一致，无异常。包内**无其他测试文件**（TODO 扫描全 handler 包无 TODO/FIXME/HACK/WIP 标记）。

---

## 11. speedtest.go（76 行）——网络测速

**职责**：内置测速应用（仿 LibreSpeed）。端点（router.go:180-183，全部 `AppGate("speedtest")`）：`GET /api/speedtest/ping` → `Ping`（服务端毫秒时间戳，客户端测 RTT 中位数）；`GET /api/speedtest/download?size=` → `Download`（流式随机数据；默认 `stDefaultDl=40MB`、上限 `stMaxDl=256MB`；块 `stChunk=64KB`；**故意不设 Content-Length** 走 chunked——注释解释声明长度会让 Chromium 在客户端定时 abort 时报 ERR_CONTENT_LENGTH_MISMATCH 噪音）；`POST /api/speedtest/upload` → `Upload`（`io.Copy(io.Discard, LimitReader(body, stMaxUp=128MB))` 回实际接收字节数）。
**异常点**：
- :57-59 注释记录生产事故修复：`rand.New(rand.NewSource(...))` 的源无锁，并发测速连接同时 Read 竞争 RNG 内部状态曾致 panic（生产日志 "index out of range [-1]"），现改用顶层 `rand.Read`（带锁全局源）。
- Download 的 size 参数：负数/非法/0 都回落默认 40MB（`n > 0` 才采纳），超上限钳到 256MB——无越界。
- 客户端断开经 `ctx.Done()` 提前返回，不写满全程。

---

## 组内调用关系（本批文件相关）

- **usershare.go** → `Site.Fs.Resolve/DriverForShare/InitUpload/BuildZip`、`fscore.Clean/Join/Stat/SanitizeName/PhysicalOf/HashPathGone/DeleteVersions/PurgeDirVersions`、`UploadHandler.instantUpload`、`rejectIfEditLocked`（filelock.go:111）、`ownerQuotaPrecheck`/`existingSize`（fs.go:2335）/`commitQuotaUpload`（fs.go:694）/`addQuota`/`effectiveQuotaBytes`、`NotifyQuotaExceeded`（notify.go）、`wrapThrottle`（throttle.go）、`touchUploadTask`（upload.go:314）、`userOfID`（fs.go:250）。被 office.LoadShare 反向依赖（router.go:237）。
- **admin.go** → `model`（User/UserGroup/Policy/SiteSetting/AuditLog/Notification/Share/UserShare）、`middleware.Audit/InvalidateGroupCache`、`secrets.go sealSecret`、`GetSiteSettings/InvalidateSiteSettings`、`hashPassword`、`validNewUsername`、`fscore.StatfsTotalBytes/NewLocal`、`quotaBytesFromGB/normalizeQuotaMB`。
- **notify.go** → `hub`（本文件）→ `push.go pushUser`（pushNotifyPayload）；`dispatchOutbound` → webhook/SMTP；`NotifyQuotaExceeded` 被 usershare.go、upload.go、fs.go commitQuotaCore 调用；`sweepNotifications` 被 tasks.go sweepLoop 调用；admin.go NotificationList 只读同表。
- **push.go** → SiteSetting `vapid_keys`、model.PushSub；被 notify.go Notify() 异步调用。
- **collect.go** → `ShareHandler.guard`（share.go）、`Fs.InitUpload/SaveChunk/Resolve/DriverFor`、`UploadHandler.runMerge` + `mergeSem`（upload.go:127）、`quotaExceeded`、`Notify`。
- **storage.go** → `fscore.WalkEntries/BuildAnalysis/UserDirOf`、秒传台账表 file_hash_copies/file_hashes。
- **tags.go / apps.go / wallpaper.go / speedtest.go** 相对独立：tags→model.FileTag/FileTagging/RecentOpen；apps→apps.Manifest/SystemApp；wallpaper→ssrf.go ssrfHTTP；speedtest 无内部依赖。

## 改动痕迹（代码注释自证，无 git 可比对）

- usershare.go：B13 协作硬锁三处（Upload/UploadInit/Delete）、配额"预检+条件提交+回滚"、Delete 版本清理与对称退款——近期加固批次。
- upload.go/usershare.go：strategy=skip|overwrite|rename WIP 已同时落地两处（任务所述同批，语义一致）。
- notify.go：通知裁剪从请求路径移出（每 20 条异步 + 每小时 sweep）——性能改造，注释自述"原先每条同步两次往返"。
- storage.go：gorm Scan().Error 判定修复（注释自述"开发中实际踩到"）。
- speedtest.go：rand.Read 并发 panic 修复（注释自述生产日志证据）。
- wallpaper.go：ssrfHTTP.Transport 复用（注释自述"消除 DNS rebinding 窗口"），但函数头注释未同步更新。
- admin.go：NotificationList 规避 JOIN 映射 bug、GroupSave 真实错误进日志、PolicyCreate 唯一冲突友好化——均有注释自述。

## 疑点列表（按重要度）

1. **usershare UploadInit 与 upload.go Init 行为不一致**：缺 `d.Capabilities().Upload`/`p.ReadOnly` 检查；B13 锁检查在 strategy 改名前/后位置不同（rename+原名被锁时两边判定相反）。建议对齐。
2. **ownerQuotaPrecheck 是第 4 份手抄配额判定式**（与 quotaExceeded/quotaWouldExceed/commitQuotaCore 同式但未复用共享函数）——判定目前一致，正是 fs.go:588 注释警告的"改一处漏一处"风险点。
3. **collect chunk 端点无 IP 限速**（init/complete 有）——匿名灌字节面。
4. **admin PolicyToggle 不校验 status 取值**；PolicyUpdate 的 query-status 冗余入口；PolicyDelete 不查 UserShare 引用。
5. **admin UserUpdate 可自我降权**（无自防护，对照 UserDelete 的禁删自己）。
6. **wallpaper.go 函数注释与实现矛盾**（默认 Dialer vs ssrfHTTP.Transport 复用）——以代码为准，注释需修。
7. **push loadOrCreateVapid 静默换钥覆盖**（校验失败即重生成并存，无日志、旧订阅失效无感知）。
8. **tags 同名判重的跨方言不确定性**（注释说忽略大小写，实际依赖 DB collation）；TagUpdate 无查重。
9. **usershare Users/Groups 用户枚举**、decorate N+1、List 的 rootPrefix 死代码。
10. **admin Dashboard"最近 7 天新增用户"注释无对应实现**（陈旧注释）。
11. **VAPID sub 硬编码 GitHub 仓库 URL**（与"不得推送 GitHub"政策的精神不一致，仅标识）。
12. **ResetAdminPassword/RenameAdminUsername 实际在 secrets.go**（任务描述说在 admin.go，已按代码纠正；两者均 TokenVer+1 注销会话，安全模型=self-hosted shell 信任假设，注释自洽）。
13. 镜像无 .git：WIP/未提交状态无法验证，仅能确认代码现状。
