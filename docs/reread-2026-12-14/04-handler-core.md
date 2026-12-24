# 04-handler-core 重读报告：router.go / fs.go / upload.go / tasks.go / share.go

- 重读日期：2026-12-14；依据：本地磁盘镜像 `C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r`（生产服务器本地镜像，未访问网络/远程）。
- 方式：5 个文件全部用 read 工具完整分段读完（无跳读），另交叉核对 `.zcode/plans/plan-sess_7a0bb79b-*.md`、`dlink.go`、`usershare.go` 相关段落、`main.go` 装配点、`model.go` 字段默认值。
- 注意：任务书标注的行数是约数且已过期，磁盘实际行数均更多（见各节①）。

---

## 1. server/internal/handler/router.go

**① 路径与行数**：`server/internal/handler/router.go`，实际 **350 行**（任务书约 280）。

**② 职责**：全项目唯一路由装配入口。`Setup(r *gin.Engine, cfg *config.Config, site *SiteHandler)` 在一个函数内构建全部路由分组、实例化各 Handler、挂限流与功能门控中间件。是 API 全貌的唯一权威来源。

**③ 对外接口（完整路由表）**——按分组列出，格式：方法+路径 → handler（中间件）：

### 1.1 公开（无鉴权）
| 路由 | Handler | 中间件 |
|---|---|---|
| GET /api/site/public | site.PublicInfo | — |
| POST /api/auth/login | auth.Login | RateLimit(loginLimiter 10/min 突发5) |
| POST /api/auth/register | auth.Register | RateLimit(regLimiter 5/h 突发2) |
| POST /api/auth/guest | auth.GuestLogin | RateLimit(guestLimiter 30/min 突发10) |
| POST /api/auth/refresh | auth.Refresh | RateLimit(refreshLimiter 30/min 突发10) |
| GET /api/cloud/callback | cloud.AuthCallback | —（OAuth 回调） |

限流器全部是 `middleware.NewIPRateLimiter(rate, burst)`，按来源 IP。

### 1.2 公开分享组 `sg = /api/s/:token`（整组挂 AppGate("share")）
| 路由 | Handler | 中间件 |
|---|---|---|
| GET /api/s/:token/info | sh.Info | — |
| POST /api/s/:token/verify | sh.Verify | RateLimit(verifyLimiter 20/min 突发8，防暴力试提取码) |
| GET /api/s/:token/list | sh.List | — |
| GET /api/s/:token/download | sh.Download | — |
| GET /api/s/:token/raw | sh.Raw | — |
| POST /api/s/:token/upload/init | sh.CollectInit | RateLimit(collectLimiter 30/min 突发10) |
| PUT /api/s/:token/upload/chunk/:sid/:idx | sh.CollectChunk | **不限流**（注释：内容校验在 init 已定死大小，按会话归属+st 校验） |
| POST /api/s/:token/upload/complete | sh.CollectComplete | RateLimit(collectLimiter) |

收集三件套的 handler 方法虽挂在 ShareHandler 上，实现分散在 `collect.go`。

### 1.3 Office 公开回调（无 JWT，挂 officePubLimiter 30/min 突发10）
| 路由 | Handler | 中间件 |
|---|---|---|
| GET/POST /api/s/:token/office、/office/status | officePub.ConfigShare / officePub.StatusShare | AppGate("share")+AppGate("office") |
| GET /api/office/file | office.File | AppGate("office")（OnlyOffice 编辑器取文件，JWT 由 office handler 自行验） |
| POST /api/office/callback | office.Callback | AppGate("office")（保存回调） |

### 1.4 登录组 `ug = api.Group("")`：全局中间件 `middleware.Auth(cfg.Secret)` + `middleware.GuestReadOnly()` + `ug.Use(enforceTotpWrite)`（TOTP 开启者未验证返回 428；注释明确「写操作」语义，`enforceTotpWrite` 实现在 totp.go:245）
- 账号/安全：GET /auth/me、/audit/mine；PUT /users/me、/users/me/password、/users/me/avatar；POST /users/me/password/change、/users/me/totp/enable、/users/me/totp/verify、/users/me/totp/disable（后三者另挂 AppGate("totp")）；GET /users/me/totp/recovery-codes（2fa_recovery）、POST /users/me/totp/recovery（2fa_recovery）、DELETE /users/me/tokens/:id（AppGate("tokens")）；GET /users/me/tokens、/api/tokens。
- S3：GET/PUT/POST/DELETE /s3/* 全部挂 **AppGate("s3")**（S3FS 挂载、分片上传、ListParts/Complete/Abort、对象与桶管理）。
- 存储策略：GET /policies；GET/POST/PUT/DELETE /admin/policies/*（admin 管理面，见 1.7）。
- 文件操作（fs 组，均无单独 AppGate，靠 GuestReadOnly+handler 内 requireWritable 挡游客写）：
  - GET /fs/list → h.List；GET /fs/search → h.Search；GET /fs/global-search → h.GlobalSearch；GET /fs/properties → h.Properties
  - POST /fs/mkdir → h.Mkdir；POST /fs/rename → h.Rename；POST /fs/move → h.Move；POST /fs/copy → h.Copy；POST /fs/delete → h.Delete
  - POST /fs/cross-copy → h.CrossCopy；POST /fs/cross-move → h.CrossMove
  - GET /fs/text → h.ReadText；POST /fs/text → h.WriteText（**注释标明需 AppGate("text_edit")，路由上并未挂**，靠 handler 内检查——见疑点）
  - POST /fs/dup-purge → h.DupPurge（AppGate("dup_purge")）
  - 回收站：GET /fs/recycle → RecycleList；POST /fs/recycle/restore → RecycleRestore；POST /fs/recycle/purge → RecyclePurge
  - 收藏：GET /fs/stars → StarList；POST /fs/stars → StarAdd；DELETE /fs/stars → StarRemove
  - 版本：GET /fs/versions → FileVersions；POST /fs/versions/restore → FileVersionRestore；GET /fs/versions/download → FileVersionDownload
  - 设置 KV：GET /settings → UserSettingsGet；PUT /settings → UserSettingsSet
- 上传（ug 组，无 AppGate；游客被 GuestReadOnly 挡）：POST /upload/init → h.UploadInit；GET /upload/chunk/:sid/:idx → h.UploadChunk；POST /upload/complete/:sid → h.CompleteUpload；POST /upload/abort/:sid → h.AbortUpload；GET /upload/status/:sid → h.UploadStatus
- 推送：GET /push/status、/push/public-key、POST /push/subscribe、POST /push/test（AppGate("push")）、DELETE /push/subscription
- 存储分析：GET /storage/analysis（AppGateAny("storage_analysis")）、GET /storage/usage、GET /storage/tree、GET /storage/suggestions（AppGateAny("storage_analysis","tags")）
- PDF：POST /pdf/merge、/pdf/split（AppGate("pdf_toolbox")）；GET /pdf/info；POST /pdf/watermark（AppGateAny("pdf_toolbox","watermark")）
- 标签：GET/POST /fs/tags、/fs/tags/mass、PUT /fs/tags/:id、DELETE /fs/tags/:id、POST /fs/tags/:id/entries、DELETE /fs/tags/:id/entries、GET /fs/tags/content-search（AppGate("content_search")）
- 最近文件：GET /fs/recent
- 测速：POST /speedtest（AppGate("speedtest")）
- 外链分享管理：GET /shares、POST /shares（AppGate("share")）；GET /shares/mine；DELETE /shares/:id、POST /shares/:id/encrypt-file、PUT /shares/:id（均 AppGate("share")）
- **POST /s/:token/save → sh.SaveToDrive（登录组内，未挂 AppGate("share")——见疑点 1）**
- Webhook：GET/POST /webhooks、PUT/DELETE /webhooks/:id（AppGate("webhook")）；POST /webhooks/:id/test（AppGateAny("webhook","automation")）
- 终端（全组 AppGate("terminal")）：POST /terminal、GET /terminal/sessions、PUT /terminal/sessions/:id、DELETE /terminal/sessions/:id、POST /terminal/sftp、PUT /terminal/sftp/:id、DELETE /terminal/sftp/:id
- 文件锁（B13，组内注释「写接口由 enforceFileLock 兜底」）：GET /filelock/check、GET /filelock/list、PUT /filelock/lock、DELETE /filelock/lock/:id、PUT /filelock/release、PUT /filelock/takeover
- 站内用户共享（usershare 组）：写接口挂 AppGate("usershare")——GET /usershare/check、GET /usershare/entry、POST /usershare/mine、POST /usershare、POST /usershare/upload/init（usershare.UploadInit）、POST /usershare/upload/complete/:sid、POST /usershare/upload/abort/:sid、GET /usershare/upload/status/:sid、DELETE /usershare/:id；消费端（只读语义）不挂门控——GET /usershare/list、/usershare/resolve、/usershare/download、/usershare/raw、/usershare/preview、/usershare/thumb、/usershare/cover、/usershare/video-meta、/usershare/search、POST /usershare/save-to-drive、/usershare/copy、GET /usershare/folders
- 离线下载（offline 组，AppGateAny("offline_http","bt")）：POST /offline → oh.Create；GET /offline → oh.List；GET /tasks → oh.TaskList；POST /offline/:id/cancel → oh.Cancel
- 通知（notify 组，AppGate("notify")）：GET /notifications/unread-count、/notifications、/notifications/stream（SSE）、DELETE /notifications/read-all、/notifications/:id、PUT /notifications/:id/read、POST /notifications/:id/read、DELETE /notifications
- 应用清单：GET /apps
- 直链签发：ug2 组（Auth+GuestReadOnly）GET /fs/dlink → dlh.Create（dl.go/dlink.go）

### 1.5 公开直链出口
GET /api/dl → dlh.Serve（**无鉴权**，靠 HMAC token；dlink.go）

### 1.6 浏览器代理组（bh.auth + AppGate("browser") + RateLimit 300/min 突发100）
GET /browser/session → bh.Session；GET /browser/p/:b64 → bh.Proxy

### 1.7 管理组 `ag = /api/admin`：Auth(cfg.Secret) + AdminOnly
GET /admin/dashboard → ad.Dashboard；GET /admin/system → ad.SystemInfo（AppGate("system_monitor")）；用户 CRUD（GET/POST /admin/users、PUT/DELETE /admin/users/:id、PUT /admin/users/:id/password）；组 CRUD（/admin/groups，GET/POST/PUT/DELETE）；策略 CRUD+状态（/admin/policies、/admin/policies/:id、/admin/policies/:id/status）；GET/PUT /admin/settings；GET /admin/transcode/probe；自更新（GET /admin/update/check、POST /admin/update/start、GET /admin/update/status、/admin/update/history）；GET /admin/office-test、GET/POST /admin/office-dses；GET /admin/logs、/admin/logs/export；GET /admin/notifications；GET /admin/tasks；分享审计 GET /admin/shares、DELETE /admin/shares/:id；站内共享审计 GET /admin/usershares、DELETE /admin/usershares/:id；POST /admin/apps/:key/toggle。

**④ 依赖与被依赖**：依赖 gin、config、middleware（Auth/GuestReadOnly/AppGate/AppGateAny/RateLimit/SecurityHeaders/AccessLogger 等）、handler 包内全部 Handler 类型、totp.go 的 enforceTotpWrite、secrets.go 的 migrateSiteSecrets。被 main.go 调用（`handler.Setup(...)`）。是 handler 包的「汇编语言」，不含业务逻辑。

**⑤ 关键逻辑**：Setup 内还有一处一次性副作用——`migrateSiteSecrets()`（router.go:261，secrets.go:46 实现，把明文站点设置加密落盘）在路由装配时执行，注释说明依赖 server key、须在 listener 前完成。限流器参数全部硬编码在路由表里（注释即文档）。

**⑥ 异常点**：
- router.go:200 `POST /s/:token/save`（SaveToDrive）未挂 AppGate("share")，而同文件其他分享管理接口（shares/mine、DELETE /shares/:id、PUT /shares/:id）都挂了——分享功能被禁用时该接口仍可用（持有效 token 即可转存）。门控不一致。
- router.go:177 `POST /fs/text` 注释写「需 AppGate("text_edit")」，但路由上没有挂该门控（对照 dup-purge 是挂了的）——注释与代码矛盾，或门控在 handler 内部（需查 WriteText 实现；本报告读到的 WriteText 内未见 AppGate 调用）。
- migrateSiteSecrets 放在路由装配函数内属副作用错位（可运行但隐蔽）。
- 无 TODO/FIXME；限流数字均为显式硬编码（有注释解释，可接受）。

---

## 2. server/internal/handler/fs.go

**① 路径与行数**：`server/internal/handler/fs.go`，实际 **2403 行**（任务书约 2184；行数已增长，说明 WIP 期间此文件也被改过——见「改动痕迹」）。

**② 职责**：文件业务主处理器 `SiteHandler{Cfg *config.Config; Fs *fscore.Service; ZipTmp string}`——目录列表/搜索/属性、增删改（mkdir/rename/move/copy/delete/跨盘 cross-copy/cross-move）、文本读写、回收站、收藏、版本、缩略图/封面、下载与打包、归档（压缩/解压任务投递）、站点设置 TTL 缓存、配额记账核心、用户设置 KV。是 handler 包最大、被依赖最多的文件。

**③ 对外接口**（handler 函数签名均为 `func (h *SiteHandler) Xxx(c *gin.Context)`，路由映射见 router.go 1.4 节）：List、Search、GlobalSearch、Properties、Mkdir、Rename、Move、Copy、Delete、CrossCopy、CrossMove、ReadText、WriteText、DupPurge、RecycleList、RecycleRestore、RecyclePurge、StarList、StarAdd、StarRemove、FileVersions、FileVersionRestore、FileVersionDownload、Raw（?thumb=1/?cover=1/?pv= 三态）、Download、Archive、ArchiveList、ArchiveRaw、PublicInfo、Policies、UserSettingsGet、UserSettingsSet。包级导出：`GetSiteSettings()`、`InvalidateSiteSettings()`、`commitQuotaCore/commitQuotaUpload`、`quotaExceeded`、`entryBytes`、`existingSize`、`uniqueName`、`dispositionOf`、`quotaExpr`、`addQuota`、`quotaAccountOwner`、`touchPolicyUsage`、`recycleOwnerID/recycleRefundID`、`genID16`（util.go）等被 upload.go/tasks.go/share.go/office.go 广泛复用。

**④ 依赖与被依赖**：依赖 config、dto、fscore（Service/Driver/Clean/Join/Sanitize*/PhysicalOf/LookupHash/InstantPut/HashPath*/BuildZip/Extract*/SaveVersion/MigrateVersions/UserDirOf 等）、middleware（Audit/CurrentUser/AppGate）、model（User/UserGroup/Policy/Share/Task/RecycleItem/UserStar/Tag/FileVersion/UserSetting/UploadSession 等）、golang.org/x/image/draw（缩略图缩放）、gorm（clause/Expr）。被 router.go 装配；被 upload.go（配额/锁/路径）、tasks.go（配额/回收/归档）、share.go（配额/路径/处置）依赖。

**⑤ 关键逻辑与数据流**：
- **站点设置缓存**：`GetSiteSettings()` 30s TTL RWMutex 缓存（siteSettingsTTL=30s）；`internalSiteSettingKeys`（visitor_group_synced、default_policies_seeded）不下发前端——注释记录了一个实测缺陷：内部键发给前端后整包回传会被写白名单拒绝，堵死设置保存与 ONLYOFFICE 测试。
- **Policies**：10 分钟用量缓存（policyUsageCache）；管理员看全量（TotalBytes=物理总量、UsageBytes=全驱动用量），普通用户/游客只下发可用策略，UsageBytes 覆写为本人 used_bytes，并抹掉 RootPath/StatusMsg。
- **权限链**：`ctxOf`→ctx3{user,group}；`requireWritable`（游客只读 403）；`requirePolicyWritable`（内置资源库只读，**管理员不豁免**）；`policyUsable`（admin 绕过组限制；游客仅 local 策略）；`resolve/resolveWritableByID`（Resolve→policyUsable→可选可写）。
- **配额体系（核心）**：
  - `effectiveQuotaBytes(u, group)`：个人 QuotaMB>0 覆盖组配额；都 0 = 不限。
  - `quotaExceeded(u, group, add)`：唯一判定式（注释：与 commitQuotaCore 同款），add≤0 恒过。
  - `checkQuota`（同步预检，超限 NotifyQuotaExceeded+403）。
  - `commitQuotaCore(x, owner, delta)`（**原子提交**）：正增量走条件 UPDATE `WHERE id=? AND used_bytes+delta<=limit`（仿 Cloudreve），RowsAffected=0 即超限返回 false 让调用方回滚落盘；非正增量直接 addQuota 扣减。属主≠操作者时按**属主所在组**判定（属主无组则 group=nil，不以操作者组顶替）。
  - `quotaExpr(delta)`：`CASE WHEN used_bytes+delta<0 THEN 0 ELSE used_bytes+delta END`——注释解释为何不用 GREATEST/LEAST（MySQL 8 无此函数、SQLite 有但方言不同，用 CASE WHEN 两边通吃）。
  - `recycleOwnerID/recycleRefundID`：退款对象=文件属主（共享盘上传算创建者；管理员代删他户文件退属主）。
- **Delete→回收站**：`trashMoveToRecycle`：文件直接 rename 进 `RecycleDir/<uid>/<path>`；目录先递归 `entryBytes` 算总大小（目录项 Size=递归总大小，退款要用）再整体搬；搬后 `HashPathRenamed` 更新秒传台账路径；**删文件时清版本记录**（FileVersion 按 OrigPath+Name 删除，注释：保留会让用户从版本历史"复活"刚删的文件）；写 RecycleItem（UserID=操作者，Size，TrashPath）。
- **Move/Rename**：都先查 B13 协作锁（rejectIfEditLocked）；Move 同根重命名走 `Fs.Rename`+`MigrateVersions`（版本随迁）；覆盖语义 = SaveVersion 归档旧版再 Delete；跨盘 Move 拒绝（走 CrossMove）。
- **CrossCopy/CrossMove**：唯一名 `uniqueName`（`名 (n).ext`，9999 上限后加时间戳）；源清理走回收站（recycleOwnerID 定退款人）；CrossMove 配额：先按新增量预检，落盘后 addQuota(+size)，云盘源再退 -size（本地源进回收站仍占额，语义一致）。
- **Copy**：先汇总 entryBytes 预检配额→逐个 d.Copy→addQuota→审计+file.copy 事件。
- **文本**：ReadText 上限 2MB（`maxReadText=2<<20`）；WriteText 覆盖前 SaveVersion、增量配额、B13 锁、审计+file.edit 事件。
- **搜索**：Search 带 tags（上限 5000 条防炸）、keyword 可空（空=列目录）、limit 200；GlobalSearch 无 keyword=浏览模式（每策略限 1 条、目录深度受限），有 keyword=逐策略搜索（每策略 30 条），kind=content 转 ContentSearch。
- **Properties**：文件附 SHA-256——优先秒传账本 `HashOfPhys`（免重读），未命中且 ≤4GB（maxHashSize=4<<30）才流式计算，更大文件只回 sha256Note。
- **Raw 三态**：?thumb=1 → serveThumb（门控 AppEnabled("thumbnail")，480px JPEG q82，磁盘缓存键=sha1(user|policy|path|size|mtime)，>20MB/解码失败回退原流，缩略图全局缓存上限 5000 个 LRU 式清理，并发解码闸 thumbDecodeSlots=2，缩略图像素上限 60M）；?cover=1 → serveCover（ID3v2 APIC / FLAC PICTURE / OGG METADATA_BLOCK_PICTURE，只读文件头 4MB，缓存同 thumb）；?pv= → servePV（媒体预览边车，实现在 preview.go）。其余走 dispositionOf+wrapThrottle（组限速）+ServeContent。
- **下载/打包**：单文件直接流式；多文件/目录 BuildZip 到 ZipTmp（`首字母_时间戳.zip`）后 ServeContent；`forceAttachmentExts`（html/htm/xhtml/svg）强制 attachment 防存储型 XSS。
- **归档**：Archive 仅组 AllowArchive；compress/decompress 投递 `pool.submit(&model.Task{...})` 异步执行（tasks.go runCompress/runDecompress）；ArchiveList/ArchiveRaw 服务压缩包内浏览。
- **回收站**：Restore 按用户+策略恢复（目标目录逐级重建、重名加 `(恢复_HHMMSS)`、HashPathRenamed、touchPolicyUsage）；Purge 物理删+HashPathGone+按属主退款。
- **版本**：FileVersions 列 .versions；FileVersionRestore 用 `SaveVersion` 先存当前再 os.Link 硬链接（失败退 copyFile）+HashPathCopied；FileVersionDownload 直接流式。
- **UserSettings KV**：key≤64、value≤1MB；存在性检查必须带 user_id（注释：否则第二用户写同 key 命中他人行走 UPDATE 0 行静默丢弃——历史缺陷修复）。

**⑥ 异常点/疑点**：
1. **ReadText 单次 Read 可能短读**（fs.go:1181-1182）：`n, _ := rc.Read(buf)` 只调一次 Read，未用 io.ReadFull/循环——对网络或不规则 reader 可能拿到不足 2MB 的半截内容却当完整文件返回。本地 os.File 通常读满，属潜在截断 bug。
2. **entryBytes 出错静默返回部分和**（fs.go:546-571）：`d.List` 出错时 `return total, nil`——递归统计失败被吞，配额预检/回收站大小会**少算**。
3. fs.go:946、1045 两处 `middleware.Audit` 行多一层缩进（tab 异常）——手工编辑痕迹，无功能影响。
4. fs.go:1841 `_ = size`：Download 里 size 变量未用（打包分支不需要）；zip 临时名 `首字母_时间戳.zip` 可预测且放共享 ZipTmp，多实例并发同秒打包同名会互踩（低概率）。
5. GlobalSearch 浏览模式注释说「深度≤3」，但 walk 从 depth=0 起、`depth>3` 才返回，实际允许 4 层（0..3）。注释与代码差一层。
6. Policies 对非管理员抹掉 RootPath/StatusMsg，但 model.Policy 其余字段（如 QuotaBytes 等）是否仍序列化下发未在本文件确认——需对照 model 定义（疑点，非确证 bug）。
7. 无 TODO/FIXME 字样；魔法数字均有注释（2MB/20GB/4GB/480px/q82/5000/60M/2/10min/30s），质量较高。

---

## 3. server/internal/handler/upload.go

**① 路径与行数**：`server/internal/handler/upload.go`，实际 **591 行**（任务书约 519）。**含未提交 WIP**（百度式上传策略+合并失败修复，见 §7 对照表）。

**② 职责**：分块上传全链路——init（含秒传/断点复用/同名策略）、chunk 落盘、complete（异步合并+配额原子提交+失败回滚）、abort、status 轮询；以及上传任务行（type=upload 的 Task 记录）的登记/推进/终结，供任务中心展示。

**③ 对外接口**（路由映射见 router.go 1.4）：
- `Init(c *gin.Context)` POST /upload/init —— 入参 uploadInitIn{parentPath, name, size, chunkSize, hash, **strategy**}
- `Chunk(c *gin.Context)` PUT /upload/chunk/:sid/:idx
- `Complete(c *gin.Context)` POST /upload/complete/:sid
- `Abort(c *gin.Context)` POST /upload/abort/:sid
- `Status(c *gin.Context)` GET /upload/status/:sid
- 包内复用：`instantUpload(...)`（usershare.go:615 共享盘秒传直接调用）、`mergeUser`、`uploadQuotaOwner`、`quotaWouldExceed`、`recordInstantTask/touchUploadTask/finishUploadTask/failUploadTask/cancelUploadTask`、`findUploadTask/validSID`。

**④ 依赖与被依赖**：依赖 fscore（Service.InitUpload/SaveChunk/CompleteUpload/AbortUpload/LookupHash/InstantPut/PhysicalOf/HashPathGone/uniqueName/Sanitize*）、middleware（Audit/CurrentUser/AppEnabled）、model（UploadSession/Task/User/Policy）、dto。被 router.go 装配；被 usershare.go 依赖（instantUpload）；依赖 fs.go 的配额/锁/路径工具。

**⑤ 关键逻辑与数据流**：
- **Init**：requireWritable→Clean(parent)≠"/"→Join+SanitizeNewPath/SanitizeName→size≤20GB（0 合法）→chunkSize 收敛 [1KB,64MB] 否则默认 8MB→B13 锁检查→Fs.Resolve→ReadOnly 策略 403→Capabilities().Upload 门控→**同名策略块（WIP 新增）**：strategy=skip 且同名同大小→`{instant:false, skipped:true, path}` 直接返回（不查配额、不建会话）；strategy=rename 且同名存在→uniqueName 换新名继续；空/overwrite=现状覆盖→配额预检 quotaExceeded（超限 Notify+403）→活跃会话上限 10（429）→`Fs.InitUpload(x.user.ID, 0, policyID, parent, name, size, chunkSize, hash)`（按 用户+策略+目录+名+大小+哈希 复用活跃会话返回 received[] 断点；hash 命中台账即 instant）→instant 走 `instantUpload`，否则 touchUploadTask(chunk, progress) 返回会话信息。
- **instantUpload**（秒传落盘）：LookupHash→仅本地盘（PhysicalOf）→existingSize 扣旧文件（避免配额虚增）→InstantPut→**游客文件 Chtimes 重置为现在**（硬链接继承源 mtime 会被 24h TTL 秒清——注释记录的历史坑）→commitQuotaUpload(size-oldSize)，失败回滚（HashPathGone+os.Remove）→touchPolicyUsage→审计（upload-instant / shared-upload-instant 按 owner 区分）→recordInstantTask（直接写 finished 的 Task 行）→响应 `{instant:true, path}`。
- **Chunk**：会话归属校验（UserID≠操作者且 OwnerID==0 → 403）；OwnerID≠0（共享盘会话）跳过 requireWritable（init 时已验共享 rw）；SaveChunk 落盘；每 5 片 touchUploadTask 一次进度（节流防任务行刷爆）。
- **Complete**：归属校验→本人会话 requireWritable→幂等（merging/completed 直接回 OK；uploading 继续走）→received≠TotalChunks 400→Resolve→ReadOnly→DriverFor(mergeUser)→B13 锁复检→**必须本地盘**（分片上传只支持 local）→oldSize 统计→**配额 fail-fast（WIP 新增）**：`quotaWouldExceed(uploadQuotaOwner(x,&sess), size-oldSize)` 超限即 403「超出配额：已用 XMB / 上限 YMB（分片已保留，清理空间后重试可续传）」，**不改会话状态**（留在 uploading 可续传）→条件 UPDATE `uploading→merging`（RowsAffected=0 说明并发已改，回 OK 幂等）→**mergeSem 抢占（容量 4，WIP 由 2 改）**：满则回滚 uploading 并 503「服务端合并繁忙，请稍后重试」（前端自动重试）→Task 行 phase=merge progress=100→**go runMerge 异步合并**→立即回 `{status:"merging"}`。
- **runMerge（goroutine，无请求上下文）**：DriverFor(mergeUser)→CompleteUpload（落盘+台账）→commitQuotaCore(uploadQuotaOwner, size-oldSize)，失败 `mergeQuotaFail`：日志+删落盘文件+HashPathGone+mergeFailed→mergeFailed：条件 UPDATE `merging→uploading`+error 字段（客户端可重发 complete 重试合并；会话若已被 abort 则不动）+failUploadTask（Task 行 error+通知）→成功：审计 upload（或 shared-upload，owner≠操作者时）+touchPolicyUsage+finishUploadTask+`emitFileEvent(file.create)`（B16 自动化事件，注释：合并落盘才算文件创建）。
- **Status**：进度=received/totalChunks*100；`uploaded=int64(len(received))*sess.ChunkSize`；error 字段透出异步合并失败原因。
- **Abort**：Fs.AbortUpload+cancelUploadTask。

**⑥ 异常点**：
1. **陈旧注释（WIP 残留）**：upload.go:485 仍写「已有 **2** 个合并进行中则回滚状态」，而 mergeSem 容量已是 **4**（:127，注释正确）。注释与代码矛盾，是本次 WIP 编辑未扫干净的痕迹。
2. Status 的 uploaded 估算：末片通常不足 ChunkSize，`len(received)*ChunkSize` 会**高估**实际字节数（纯展示字段，前端一般用 received/total 算进度，影响小）。
3. mergeSem 满时先回滚状态再 503——与并发 complete 的条件 UPDATE 形成双重保险，逻辑自洽；但 503 依赖前端自动重试（计划 1.3 已确认前端会重试）。
4. 会话归属：`sess.UserID != x.user.ID` 且 OwnerID==0 → 403「会话不存在」；OwnerID≠0 的共享会话任何持有 sid 的登录用户都能 Chunk/Status？**否**——Complete/Chunk 里 OwnerID≠0 只跳过 requireWritable，归属校验仍是 `sess.UserID != x.user.ID → 403`（:322-324、:391-393），而共享会话 UserID=共享上传者本人，所以其他共享成员拿 sid 也进不来。sid 为 32 位随机 hex，实际不可枚举。安全上可接受。
5. 无 TODO/FIXME；魔法数字（20GB、10 会话、5 片节流、4 信号量、64MB/1KB 分片夹取）均有注释。

---

## 4. server/internal/handler/tasks.go

**① 路径与行数**：`server/internal/handler/tasks.go`，实际 **932 行**（任务书约 859）。**含未提交 WIP**（sweepUploads 宽限窗+启动 merging 回滚+配额对账+任务行 7 天清理）。

**② 职责**：两块——(a) `TaskPool`：DB 状态机 + 信号量 worker 的简易异步任务队列，执行 offline（HTTP 下载）/bt（磁力）/compress（压缩）/decompress（解压）四类任务，重启恢复；(b) `sweepLoop` 清扫定时器：游客 24h 工作区、假死上传会话、孤儿分片目录、回收站超期、通知、配额对账。上传/合并本身**不经任务池执行**（upload.go 自己的 goroutine+DB 行），任务池只管离线/归档与清扫。

**③ 对外接口**：
- `InitTaskPool(svc *fscore.Service, btDir string)`（main.go:126 调用）——建池（meds 并发 3）、**merging→uploading 启动回滚**、resume、go sweepLoop。
- `OfflineHandler`：Create（POST /offline）、List（GET /offline）、TaskList（GET /tasks）、Cancel（POST /offline/:id/cancel）。
- 内部：TaskPool.submit/resume/run/cancelled/cancel/setProgress、sweepLoop、reconcileQuotas、sweepUploads、sweepRecycle、sweepGuestWorkspace、sweepGuestDir、walkUsageBytes、runOffline/runCompress/runDecompress、archiveFormatOf/archiveSuffixOf/uniqueArchiveName、validateMagnetTrackers、sniffOfflineKind、accountQuota。

**④ 依赖与被依赖**：依赖 fscore（Service、archive 工具、PruneAll、HashPathGone）、model（Task/UploadSession/GuestSession/RecycleItem/User/UserGroup/Policy/Notification）、middleware（Audit）、net/http+ssrf（runOffline 用 ssrfHTTP client）、bt 协议实现（runBT，未在本文件细读，bt.go）。被 router.go 装配（OfflineHandler）；被 upload.go 依赖（failUploadTask/cancelUploadTask/touchUploadTask 等任务行函数）；被 main.go 依赖（InitTaskPool）。

**⑤ 关键逻辑**：
- **sweepUploads（WIP 核心改动，tasks.go:298-329）**：清扫条件改为三段——`status IN ('completed','aborted')`（终态立即）**或** `status='uploading' AND updated_at < now-24h`（假死宽限）**或** `status='merging' AND updated_at < now-2h`（合并宽限，防合并 goroutine 崩溃后永久泄漏）。注释明确记录旧条件 `status != 'uploading'` 把活跃 merging 当垃圾、每小时误删分片导致「part: no such file」的线上事故。随后：删 TmpDir/<sid> 分片目录+DB 行；**孤儿目录段**（TmpDir 下无 DB 行的目录先查再删，不动）；**WIP 追加**：upload 任务历史行（finished/error/canceled）保留 7 天后清理（防会话行清了任务行堆积）。
- **sweepLoop 节奏**：启动即全套（webhook worker→reconcileQuotas→sweepUploads→PruneAll→sweepRecycle→sweepGuestWorkspace→sweepNotifications）；此后每小时 tick：sweepUploads+sweepGuestWorkspace+sweepNotifications；每 6 小时（hours%6==0）：PruneAll+sweepRecycle。
- **reconcileQuotas（启动对账，WIP 期新增）**：遍历每个有本地活跃策略的用户，walkUsageBytes 实测 UserDirOf 占用（排除 .versions、.assembling），加回收站条目大小，与 used_bytes 比对校正；**任一本地盘启用云策略时整体跳过**（云文件不占本地配额）；顺带删悬空 RecycleItem（条目在目录已丢）。
- **sweepGuestWorkspace**：游客 24h TTL——按 mtime 递归清 .versions+工作区目录（sweepGuestDir，空目录自底向上删，`_ = isRoot` 为无操作占位）；游客回收站全清；FileVersion 关联行删除；>24h 的 offline/bt 任务行删除；退款按 RecycleItem.Size 记到属主。
- **run（worker 主体）**：meds 信号量（并发 3）限流；状态 queued→processing；分派 runOffline/runBT/runCompress/runDecompress；每步检查 cancel 标记；error→Notify，finished→Notify。
- **runOffline**：ssrfHTTP client（防 SSRF）；UA 伪装；**20GB 硬顶**（offlineHardCap=20<<30）；配额预检→流式 256KB 写临时文件→CreateFile 落盘→按实写字节 addQuota。
- **runCompress**：archiveFormatOf 解析格式；tar.bz2 明确不支持（注释：打包缺实现）；uniqueArchiveName 防重名；同父目录才用原名；BuildZip/BuildTar 到 `p.Zips/mk_<id>`（**见疑点：Zips 从未初始化**）；配额预检+addQuota。
- **runDecompress**：**重启恢复后重验 Dst/Mask**（注释：防伪造/越权路径在恢复后复活）；zip 先读中央目录预检解压后体积；ExtractZip/ExtractTar/Extract7zOrRar；addQuota 实写。
- **OfflineHandler.Create**：组 AllowOffline 门控；Clean dest≠"/"；policyUsable；sniffOfflineKind（magnet:→bt）；非磁力 validateFetchURL；bt 另查 AppAllowed("bt")+validateMagnetTrackers（注释：防借磁力走 P2P 通道绕过直链限速）；pool.submit；审计。
- **启动 merging 回滚**（tasks.go:41-43）：重启会中断进行中的合并——把 merging 会话统一回滚 uploading（分片仍在，客户端重发 complete 续合并），否则永远卡死。与 upload.go 的 mergeFailed 互补。

**⑥ 异常点/疑点**：
1. **`TaskPool.Zips` 从未被初始化（确证 bug）**：`InitTaskPool(site.Fs, cfg.Sub("bt_tmp"))`（main.go:126）只传 svc 与 btDir；结构体字段 Zips 无任何赋值点（grep 全仓确认）。runCompress 用 `filepath.Join(p.Zips, "mk_"+genID16())` → p.Zips="" → 临时 zip 落在**进程 CWD**（`mk_xxx`），而非配置的 ziptmp 目录。功能不致崩（文件仍创建、用后删除），但位置错误：CWD 只读/无权限时压缩任务全挂；且污染运行目录。应改用 `p.Svc.ZipTmp`。
2. **离线/归档任务的配额预检可被绕过**：runOffline/runCompress/runDecompress 的预检包在 `if model.DB.First(&g, u.GroupID).Error == nil` 内——**用户无组（或组查询失败）时预检整体跳过**，个人 QuotaMB 覆盖也不查；且提交是无条件 `addQuota`（非 commitQuotaCore 原子式），并发下可超配额。上传链路有原子提交兜底，离线/归档没有。
3. pool.opts（取消标记 map）只增不减——cancel 后条目永留，长跑进程缓慢泄漏（量小）。
4. sweepGuestDir 的 `_ = isRoot` 死参数（无操作占位，注释自认）。
5. sweepUploads 的 24h/2h 宽限依赖「每收一片更新 updated_at」的约定（注释如此说）——实际更新点在 fscore.SaveChunk（本任务范围外，未核对；若 SaveChunk 不刷新 updated_at，活跃大文件上传会被 24h 误杀——**建议后续核对 fscore/service.go**）。
6. resume 里 `t := tasks[i]` 拷贝后 `go p.run(&t)`——循环变量拷贝正确，无 Go 老式闭包陷阱。
7. 无 TODO/FIXME。

---

## 5. server/internal/handler/share.go

**① 路径与行数**：`server/internal/handler/share.go`，实际 **894 行**（任务书约 811）。

**② 职责**：外链分享全生命周期——创建（含提取码、有效期、下载数、下载/预览/编辑开关、E2E 加密、收集模式）、我的分享、撤销、加密文件上传（E2E 密文落盘）、匿名访问（info/verify/list/download/raw）、转存到我的网盘（SaveToDrive）、分享者限速、路径锚定防穿越。

**③ 分享链接类型（回答任务书问题）**：本文件实现的是**外链分享**（model.Share），按形态分四种正交属性而非四类实体：
- **文件分享**（IsDir=false）与**文件夹分享**（IsDir=true，下载时 BuildZip 打包）；
- **收集分享**（CollectOnly=true，须为目录：匿名只能上传 init/chunk/complete，不能查看/下载——实现分散在 collect.go，路由挂在本组）；
- **E2E 加密分享**（Encrypted=true，服务端只存/只发密文，见⑤）；
- 开关组合：提取码（Password）、有效期（ExpireDays，0=永久）、限次（RemainDownloads，-1=不限）、AllowDownload/PreviewEnabled/AllowEdit。
**用户分享（站内共享）不在本文件**——是独立系统 `UserShareHandler`（usershare.go，model.UserShare，路由 /api/usershare/*，router.go 1.4），与外链分享并列、管理端也分两套审计（/admin/shares 与 /admin/usershares）。

**④ 对外接口**：
- 管理：`Create`（POST /shares）、`Mine`（GET /shares/mine）、`Cancel`（DELETE /shares/:id）、`EncryptFile`（POST /shares/:id/encrypt-file?path=&mtime=）
- 匿名：`Info`（GET /api/s/:token/info）、`Verify`（POST /api/s/:token/verify）、`List`（GET .../list）、`Download`（GET .../download）、`Raw`（GET .../raw）
- 转存：`SaveToDrive`（POST /api/s/:token/save，登录组）
- 包内导出：`loadShare`、`makeStoken/checkStoken/checkShareStoken`（office.go 复用）、`shareDataDir/loadManifest/saveManifest/shareDataMeta`（collect.go 复用）、`serveShareFile`、`shareOwnerSpeed`、`shareAnchor/fsClean/shareTarget`、`saveShareCopy`。
- 入参结构 `shareCreateIn{PolicyID, Path, Password, ExpireDays, RemainDownloads, AllowDownload*, PreviewEnabled*, AllowEdit*, Encrypted*, EncSalt, CollectOnly*}`。

**⑤ 关键逻辑与数据流**：
- **Create**：管理员豁免组 AllowShare；Resolve；内置库（T:）非管理员禁share；Clean(path)≠"/"；Stat 确认存在；allowDl=用户请求 ∧ 组 ShareAllowDownload；**encrypted → 必须有提取码**（注释：客户端用提取码派生解密密钥，提取码兼任解密凭证）且 EncSalt 必须能 base64 解码且串长 24（=16 字节）；allowEdit 缺省 true；**collect → 必须目录、不得加密、强制 allowDl/preview/allowEdit=false**；Token=genID16()×2（32 hex）；PasswordHash=bcrypt；**GORM 零值坑修复**：`default:true` 字段传 false 会被 GORM 跳过，故创建后显式 UpdateColumn 补写 allow_edit/allow_download/preview_enabled（:141-151，注释记录）；审计+share.create 事件。
- **E2E 加密分享的服务端角色（确证只见密文）**：shareDataDir=`Cfg.Sub("sharedata")/<Base(token)>`；EncryptFile（仅 owner）把客户端上传的**密文流**（LimitReader 2GiB+1 防超大，写 .uploading 临时再 rename，0 字节拒绝）存到该目录，旁挂 `.manifest.json`{size,mtime,name}（**明文元数据只有大小/时间/名**）；List 对加密分享改为列 sharedata 目录+manifest（跳过 . 开头文件）；serveEncryptedFile 从 sharedata 发密文（目录分享对根请求 400「加密目录分享不支持整包下载」）；Download/Raw 对加密分享同样只发密文。服务端**无任何解密路径**，密钥（PBKDF2 派生）只在客户端——与 AGENTS.md 红线一致。EncSalt 下发给客户端（Info 返回），本身非秘密。
- **/s/:token 访问流程**：前端打开 /s/:token → GET info（views+1；加密单文件大小取 manifest 密文 size；普通取 Stat）→ 有提取码则 POST verify{password}（bcrypt 比对，失败响应体 code=**4007**，限流 20/min）→ 成功签发 stoken → 后续 list/download/raw 带 ?st= → `guard`：loadShare（token 有效性/下载次数/过期/属主未禁用）+有密码必须 checkStoken（401「请先输入提取码」）。stoken=HMAC-SHA256(secret,"share|token|exp") 的 `exp.sig` 格式，TTL 2h，无状态。
- **路径锚定（防穿越，:851-894）**：?path= 是相对分享根的路径，`shareAnchor` 用 fscore.Clean+逐段 Join 锚定到分享根（直接 Clean(q) 会让 ?path=/任意 逃出分享范围）；List 用 fsClean（非法回退根，列根无泄密）；Download/Raw 用 shareTarget（单文件恒为 sh.Path；目录分享非法路径 404 而非静默打包整分享）。List 还有 RelTo 边界复查。
- **Download**：guard→CollectOnly 403→AllowDownload 403→shareTarget→Stat/entryBytes 确认存在后**才扣次数**（remain_downloads-1，仅 >0 时）→serveShareFile(attachment=true)。
- **serveShareFile**：加密→serveEncryptedFile；目录→BuildZip 临时打包；单文件→dispositionOf（html/svg 强制 attachment）+**分享者所在组的下载限速**（shareOwnerSpeed→wrapThrottle）+no-store+ServeContent。
- **SaveToDrive（转存）**：guard→加密分享 403（服务端无密钥，无法转存明文）→只读组 403→仅目录分享（SrcPath Clean+前缀校验防越界）→目标策略 Resolve（走用户自己的策略权限）→dstDir 必须已存在（拒绝）→源策略非 disabled→DriverForShare(owner)→entryBytes 总量→checkQuota→saveShareCopy 递归复制（uniqueName 不覆盖、CreateFile 落台账）→addQuota→审计 share-save。
- **Cancel**：删分享行+删 sharedata/<token> 目录+事件。

**⑥ 异常点/疑点**：
1. Verify 失败返回业务码 **4007**（非标准 REST 码，前端约定专用码区分「提取码错误」）——不是 bug 但属魔法数字，依赖前端契约。
2. Download 扣次数是读-改-写非原子（`UpdateColumn(remain, sh.RemainDownloads-1)`）：并发下载可少扣/超发（limit 语义弱化为近似）。低危。
3. SaveToDrive 的 checkQuota 预检与 addQuota 提交非原子（TOCTOU），并发转存可小幅超配额；且与上传链路的 commitQuotaCore 原子式不一致。
4. serveShareFile 尾部 `_ = fi`（share.go:835）死赋值。
5. EncryptFile 的 EncSalt 校验在 Create 处只查「base64 可解且串长 24」，未校验解码后恰 16 字节（24 字符 base64 带 padding 解码即 16 字节，实际等价；但 `len([]byte(in.EncSalt)) != 24` 这种「数 base64 串长度」的写法脆弱——若前端改无 padding 编码会误拒）。
6. dlink（直链签名）不在 share.go，在 **dlink.go**（153 行）：Create（登录+policyId+path，仅文件、内置库仅管理员、expireHours 默认 24 夹取 [1,720]、**禁止永久**——无状态 HMAC 无法吊销）；token=base64url(payload)+". "+hex(HMAC-SHA256(secret, "dlink|pid|uid|path|exp"))；Serve（**免登录**，verify→DriverFor(文件属主 UID)→云盘 302 官方直链/本地流式+wrapDlink 全局 20MB/s 限速桶+att=1 强制 attachment）。**注释矛盾**：dlink.go:63 注释「expireHours: 0 = 永久」，但 :94-97 代码把 ≤0 强制回 24h 且注释明说禁永久——注释与代码矛盾（代码是对的，注释是旧的）。
7. share.go 无 TODO/FIXME；魔法数字（2GiB、2h TTL、720h、5000 tags 上限在 fs.go）多有注释。

---

## 6. 组内调用关系

```
main.go ──► handler.Setup (router.go)
              │ 装配全部 Handler；ug.Use(enforceTotpWrite)（totp.go）；migrateSiteSecrets()（secrets.go）
              ▼
router.go ──► SiteHandler(fs.go) ──► fscore.Service（Resolve/Driver/Clean/Join/配额/台账/归档）
   │            │        ▲
   │            │        │ instantUpload / mergeUser / quotaWouldExceed / failUploadTask / cancelUploadTask / touchUploadTask
   │            │        │
   │            ├── upload.go（Init/Chunk/Complete/Abort/Status）──► fscore.InitUpload/SaveChunk/CompleteUpload
   │            │        └─ runMerge(goroutine)：commitQuotaCore(fs.go) + mergeFailed + emitFileEvent(B16)
   │            ├── tasks.go：InitTaskPool(main.go) / TaskPool.run(offline/bt/compress/decompress) / sweepLoop
   │            │        └─ sweepUploads 清 upload.go 的会话目录；reconcileQuotas 校正 fs.go 记账
   │            ├── share.go（Create/Info/Verify/List/Download/Raw/SaveToDrive/EncryptFile）
   │            │        ├─ collect.go（CollectInit/Chunk/Complete，路由挂 share 组）
   │            │        ├─ office.go（ConfigShare/StatusShare/File/Callback 复用 makeStoken/checkStoken、loadShare）
   │            │        └─ dlink.go（DLHandler.Create/Serve，复用 dispositionOf/wrapDlink/userOfID）
   │            ├── usershare.go（UserShareHandler：UploadInit 复用 instantUpload；用户分享独立体系）
   │            └─ admin.go（审计面：/admin/shares、/admin/usershares、/admin/tasks 读 model 表）
   └─ 横切：middleware（Auth/GuestReadOnly/AppGate/RateLimit/Audit/CurrentUser）、dto（OK/Fail）、model（GORM 表）
```
- fs.go 是包内「工具+业务」双料中心：配额（commitQuotaCore/quotaExceeded/quotaExpr/addQuota）、路径（Clean/Join/Sanitize 封装）、处置（dispositionOf）、回收（recycle*）、版本（SaveVersion 调用）被其余四文件高频复用。
- upload.go ↔ tasks.go 通过 UploadSession 表与 Task 行（type=upload）解耦：upload 自己管会话生命周期，tasks 只管清扫与任务中心展示；failUploadTask/cancelUploadTask 是 upload→tasks 的反向调用。
- share.go ↔ office.go/collect.go/dlink.go 通过 stoken 工具与 manifest 工具互相咬合（包级函数共享，无循环依赖问题——同包）。

## 7. WIP 状态与计划核对（plan-sess_7a0bb79b）

计划要点逐项核对（以磁盘代码为准）：

| 计划项 | 磁盘状态 | 位置 | 备注 |
|---|---|---|---|
| 1.1 sweepUploads 宽限窗（completed/aborted 立即；uploading 24h；merging 2h；孤儿目录段不动） | ✅ 已落实 | tasks.go:298-329 | 三段条件与计划完全一致；孤儿目录段保留；**额外追加**了计划未提的「upload 任务历史行保留 7 天清理」（:326-328），属正向增补 |
| 1.1 附带：重启 merging 回滚 | ✅ | tasks.go:41-43 | InitTaskPool 里 merging→uploading，防重启后永久卡死（计划未明说，代码已做） |
| 1.2 Complete 配额 fail-fast（分片校验后、mergeSem 前；403「超出配额…」；会话留 uploading 可续传） | ✅ 已落实 | upload.go:464-470 | 判定式 quotaWouldExceed（:95-121）与 commitQuotaCore 同款；文案略不同（追加「（分片已保留，清理空间后重试可续传）」）；**属主解析用 uploadQuotaOwner（OwnerID→quotaAccountOwner）而非计划写的裸 mergeUser**——更精确（覆盖 admin 代传场景），属合理偏离 |
| 1.3 mergeSem 2→4 | ✅ | upload.go:127 | 容量 4，注释说明前端并发 8、503 自动重试；**但 :485 旧注释仍写「已有 2 个合并进行中」未同步**（WIP 残留） |
| 2.1 init 入参 strategy=skip\|overwrite\|rename（skip 同名同大小→skipped:true 不建会话不查配额；rename→uniqueName 续走；空=overwrite 向后兼容） | ✅ 已落实 | upload.go:136,198-222 | 位置在 Resolve/ReadOnly/Upload 能力检查之后、配额预检与活跃会话检查之前——与计划「Resolve 后、活跃会话检查前」一致；skip 在配额检查前返回 ✅ |
| 2.1 共享盘 init（usershare.UploadInit）同步加 strategy | ✅ 已落实 | usershare.go:531,561-584 | 同一套 skip/rename 语义，响应带 name |
| 1.4 前端 waitMerge 修复 | ⛔ 不在本任务范围 | web/src/stores/transfer.ts | 未核对 |
| 计划排除项（init 配额预留 TOCTOU 彻底解决等） | 确认未做 | — | 与计划「不做的事」一致 |

**结论：后端侧计划项（1.1/1.2/1.3/2.1）均已在磁盘落实，无遗漏；不一致处仅两点——upload.go:485 陈旧注释（"2 个合并"应为 4），以及 fail-fast 属主解析比计划更精细（uploadQuotaOwner 替代 mergeUser，正向偏离）。**

## 8. 改动痕迹（WIP 证据）

- upload.go：strategy 字段与策略块、quotaWouldExceed、mergeSem=4（含新注释）、Complete 内 fail-fast 段、`（分片已保留…）` 新文案——均为计划新增；:485 旧注释未清理是「编辑中」的直接证据。
- tasks.go：sweepUploads 三段宽限条件+大段事故注释、启动 merging 回滚、reconcileQuotas（整函数为对账新增，注释含「历史记账泄漏自愈」）、任务行 7 天清理——均为近期改动。
- fs.go：2403 行 > 任务书 2184 行，且含 quotaAccountOwner/commitQuotaCore「仿 Cloudreve 条件 UPDATE」等与上传配额修复同源的注释体系——fs.go 大概率也在同轮 WIP 中被改过（配额原子化），虽任务书只点名 upload/tasks。
- usershare.go：UploadInit 的 strategy 块（:561-584）与注释「与普通上传 init 一致」——同轮改动。
- 文件系统无 git 可执行（pwsh 报 git 不存在），无法用 git status/diff 佐证；以上均由代码内容与计划文件对照推定。
- 手工痕迹：fs.go:946、1045 异常缩进（见 fs.go ⑥.3）。

## 9. 疑点列表（按严重度排序）

1. **[bug·中] tasks.go `TaskPool.Zips` 从未初始化**：runCompress 的临时 zip 落在进程 CWD（`mk_<id>`）而非配置目录；CWD 不可写时压缩任务全灭。修法：InitTaskPool 赋值或改用 `p.Svc.ZipTmp`。（tasks.go:603、main.go:126）
2. **[bug·低中] fs.go ReadText 单次 Read 无循环**：可能短读截断 2MB 内文本。（fs.go:1181）
3. **[bug·低] fs.go entryBytes 列目录出错静默返回部分和**：回收站大小/复制配额预检少算。（fs.go:546-571）
4. **[安全·低] router.go:200 SaveToDrive 未挂 AppGate("share")**：分享功能禁用时仍可转存（持有效 token）；与同文件其他分享接口门控不一致。
5. **[一致性·低] 离线/归档任务配额预检在用户无组时整体跳过，且提交为非原子 addQuota**：可超配额（上传链路已有原子提交，这两条链路没有）。（tasks.go runOffline/runCompress/runDecompress）
6. **[文档矛盾·低] dlink.go:63「0 = 永久」注释 vs :94-97 禁永久代码**（代码正确，注释过期）。
7. **[文档矛盾·低] upload.go:485「已有 2 个合并」注释 vs mergeSem=4**。
8. **[文档矛盾·极低] fs.go GlobalSearch「深度≤3」注释 vs 实际 4 层**；router.go:177 /fs/text 注释称需 AppGate("text_edit") 但路由未挂（需确认 WriteText 内部是否自查——本报告所读片段未见）。
9. **[竞态·极低] 分享下载扣次、SaveToDrive 配额均为读-改-写非原子**：并发下近似语义，低危。
10. **[待核] sweepUploads 24h 宽限依赖 SaveChunk 刷新 updated_at**：实现在 fscore（本任务范围外），若该约定不成立，活跃大文件上传会被误杀——建议下一轮核对 fscore/service.go。
11. **[泄漏·极低] tasks.go pool.opts 取消标记只增不减**。
12. **[契约] share.go Verify 失败码 4007** 为前端专用魔法码，改动需同步前端。