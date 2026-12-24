# 07 · handler 组：Office 预览 / 文档转换 / 媒体处理 / 系统监控 / 自更新

重读日期：2026-12-14。依据：本地镜像磁盘文件（唯一依据）。行数以 `read` 工具实际输出为准（与任务书约数有出入的已标注）。

## 文件清单（实际行数）

| 文件 | 任务书约数 | 实际行数 |
|---|---|---|
| server/internal/handler/office.go | ~994 | **1097** |
| server/internal/handler/office_ds.go | ~205 | **230** |
| server/internal/handler/pdf.go | ~259 | **275** |
| server/internal/handler/transcode.go | ~236 | **269** |
| server/internal/handler/exif.go | ~291 | **318** |
| server/internal/handler/preview.go | ~182 | **208** |
| server/internal/handler/readability.go | ~224 | **249** |
| server/internal/handler/readability_test.go | ~16 | **18** |
| server/internal/handler/ocr.go | ~61 | **69** |
| server/internal/handler/contentsearch.go | ~236 | **265** |
| server/internal/handler/system.go | ~189 | **218** |
| server/internal/handler/dlink.go | ~136 | **153** |
| server/internal/handler/filelock.go | ~129 | **159** |
| server/internal/handler/clip.go | ~164 | **182** |
| server/internal/handler/update.go | ~487 | **536** |

---

## 1. office.go（1097 行）—— ONLYOFFICE Document Server 集成 + 云盘 OAuth

**职责**：ONLYOFFICE DS 编辑器配置签发、DS 拉文件/保存回调、实时协作 presence 注册表；同文件还内含 `CloudAuth`（阿里云/百度网盘扫码绑定 OAuth）。

**结构**：
- `OfficeHandler{Site *SiteHandler; Secret []byte; LoadShare func(...)}`（office.go:34-41）。`Secret` 用于分享提取码 stoken 校验；`LoadShare` 由 router 注入 `UserShareHandler.loadShareByID`（router.go:237）。
- `officeTarget`（office.go:47-59）：DS 专用短期签名 token 载荷，kind=local/shared/pub 三态；`Edit bool` 区分 view/edit 签发——view token 回调保存一律拒绝（防只读身份伪造回调覆盖他人文件）。
- token 格式：`b64url(JSON).hex(HMAC-SHA256(JSON))`，密钥 `Site.Cfg.Secret`，24h 过期（`signFileToken` office.go:157-163 / `verifyToken` :165-190）。注释明确说明弃用旧版 `|` 分隔是因为路径含分隔符歧义（:156）——**dlink.go 仍用旧格式，见该节**。

**路由（router.go）**：
- 登录态：`GET /api/office/config`（Config）、`GET /api/office/status`（Status）、`POST /api/office/status-batch`（StatusBatch），均挂 `AppGate("office")`（router.go:203-207）。
- 匿名分享：`GET /api/s/:token/office`（ConfigShare）、`GET /api/s/:token/office/status`（StatusShare），双 AppGate("share"+"office") + 独立 IP 限流 30/min 突发 10（router.go:50-61）。
- DS 服务端调用（无登录态，token 自授权）：`GET /api/office/file`（File）、`POST /api/office/callback`（Callback），挂 AppGate("office")（router.go:283-284）。

**handler 签名**：
```go
func (h *OfficeHandler) Health(c *gin.Context)        // :334 管理员探测 DS /healthcheck（?url= 任意地址）
func (h *OfficeHandler) Config(c *gin.Context)        // :363 本地盘/共享盘编辑器配置签发
func (h *OfficeHandler) ConfigShare(c *gin.Context)   // :453 公开分享编辑器配置（匿名）
func (h *OfficeHandler) Status(c *gin.Context)        // :521 协作状态+心跳（登录态）
func (h *OfficeHandler) StatusShare(c *gin.Context)   // :606 协作状态+心跳（匿名）
func (h *OfficeHandler) StatusBatch(c *gin.Context)   // :663 批量只读查询（≤200 项）
func (h *OfficeHandler) File(c *gin.Context)          // :727 DS 拉取文件（ServeContent，不预设 Content-Type）
func (h *OfficeHandler) Callback(c *gin.Context)      // :780 DS 保存回调（status 2/6 落盘）
// CloudAuth（同文件）:
func (h *CloudAuth) AuthURL(c *gin.Context)           // :882 aliyun/baidu 扫码或 code 粘贴回退
func (h *CloudAuth) Callback(c *gin.Context)          // :962 OAuth 回调（公开路由，渲染结果页）
func (h *CloudAuth) Exchange(c *gin.Context)          // :1029 授权码手动换 token（oob）
func (h *CloudAuth) Status(c *gin.Context)            // :1075 授权连通性探测（Quota）
```

**关键逻辑与数据流**：
1. **docKey 规范化**（:87-93）：`docKeyFor(policyID, vp, modTime)` = `base64url(sha256("pid|path|mtime"))[:20]`。同一文件无论属主打开/共享盘打开/公开链接打开都得到同一 docKey，DS 原生合并为协作会话。
2. **presence 注册表**（:73-153）：内存 `editSessions map[docKey]map[sessID]entry`，TTL 90s（=3×20s 心跳，`editSessionTTL` :85）。前端 20s 心跳调 Status 注册，列表页用 StatusBatch 只读查询（不登记查看者）。重启即清空，纯提示性。
3. **Config 权限收敛**（:384-422）：共享视图可写性只看 `sh.Perm=="rw"`（admin 也不能借 ro 共享写别人盘）；本地盘只读用户组/只读策略强制 view。
4. **publicBaseOf**（:315-329）：DS 回拉地址优先级 `CP_PUBLIC_URL（PublicURLOverridden 才认）> 站点设置 public_url > 请求 Host 推导`；注释强调 Cfg.PublicURL 默认 localhost 占位不可作回退。
5. **Callback 保存链**（:780-871）：验 token → view token 直接回 `error:0` 不落盘 → status 2/6 且有 URL 时按 kind 解析（resolveShared/resolvePub/local）→ `saveCallbackBody`：cbURL 必须 http/https 且 host ∈ `dsHosts()`（所有已配置 DS，SSRF 白名单，:833-849）→ 拉取上限 2GiB → 覆盖前 `fscore.SaveVersion` 归档旧版本 → `CreateFile` 覆盖 → 写 AuditLog（username="onlyoffice"）。
6. **CloudAuth**：state = 同款 HMAC 签名 JSON（30min 过期，:929-958），防伪造/跨策略注入/重放；回调成功后 `UpdateColumn("options")` + `Fs.Invalidate(policyID)` + AuditLog；结果页用 `strings.NewReplacer` 占位符替换（:1013-1015，注释说明避开 fmt 的 % 语义与模板 CSS 冲突）。

**异常点**：
- **Callback 全静默成功**（:780-828）：无论解析失败、拉取失败、写盘失败，一律返回 `{"error":0}`；`saveCallbackBody` 内所有错误分支直接 `return` 且**不打任何日志**。DS 端会认为保存成功，用户侧编辑成果可能悄悄丢失且无从排查。注释只解释了 view token 拒绝的语义，未解释错误吞噬。
- `StatusShare` 匿名 sess 缺省 `"anon"`（:607-610）：多个未带 sess 参数的匿名访客共用一条 presence/锁记录。
- `Health` 的 `?url=` 可探测任意地址（仅管理员路由），SSRF 面由 AppGate 管理员门控兜底。
- office.go 实际 1097 行，任务书写 ~994（差异 103 行，可能文档过时）。
- `CloudAuth.Exchange` 对 aliyun/baidu 硬编码 redirect `"oob"`（:1047/:1054），与 AuthURL 的 mode=code 分支一致，非 bug 但依赖厂商 oob 语义。

## 2. office_ds.go（230 行）—— 多 Document Server 健康检查与故障切换

**职责**：多 DS 配置（站点设置 `onlyoffice_dses` JSON 数组，优先于单 DS 设置 `onlyoffice_url`/`onlyoffice_jwt` 回退）、60s 后台健康探测、按优先级选活跃 DS、CSP/SSRF 白名单数据源、管理端列表/保存接口。

**结构**：
- `OfficeDS{Name, URL, JWT, Priority}`（:32-37，priority 越小越优先，稳定排序）。
- 全局 `dsHealth{Healthy map[string]bool; LatencyMs map[string]int; LastCheck int64}`，键 `keyOf(d)=Name+"|"+URL`（:101）。
- `dsList()`（:55-82）：解析 onlyoffice_dses，URL 去尾斜杠、空名自动 `DS-N`；JSON 解析失败/空数组回退单 DS 设置。
- `activeDS()`（:85-99）：取第一个健康的；全不健康回退 `list[0]`（尽力而为，编辑器侧显示连接错误）。
- `StartDSHealthChecker()`（:153-166）：**main.go:97 启动时调用一次**。goroutine 内先立即 tick 一次，然后 `for range time.Tick(60*time.Second)` 周期探测所有 DS 的 `/healthcheck`（8s 超时，`probeDS` :135-150），结果 `dsMark`。
- `dsOrigins()`（:112-120）供 CSP 放行；`dsHosts()`（:123-132）供 office.go `saveCallbackBody` SSRF 放行（故障切换后保存可能来自另一台 DS）。

**路由**：`GET /api/admin/office-dses`（DSEndpoint :169）、`POST /api/admin/office-dses`（DSSave :199）、`POST /api/admin/office-test`（office.go Health）。DSSave 校验 http/https + 非空 URL，落库 `SiteSetting`，AuditLog，保存后立即全量探测一次。

**异常点**：
- **`dsMark(url, key, healthy, ms)` 第一个参数 `url` 从未使用**（:46-52）——死参数；调用方却认真传了 `d.URL`。
- `probeDS` 读了 4KB body 后 `_ = body` 丢弃（:144-148）——无用的读取（健康状态不检查响应内容，只要 200 即健康）。
- **DSEndpoint 响应内嵌完整 `OfficeDS` 结构，含 `JWT` 字段**（:182-195）——DS 的 JWT 签名密钥明文返回给管理台前端。虽是管理员接口，但密钥出现在浏览器/代理日志链路中，属于可收敛的暴露面。
- `time.Tick` 永不释放（进程生命周期可接受）；健康检查无论 office 应用是否启用都每 60s 跑（未配置 dsList 时空转，无害）。

## 3. pdf.go（275 行）—— PDF 工具箱（pdfcpu 纯 Go）

**职责**：页数信息 / 合并 / 按页拆分，走 pdfcpu（纯 Go，无外部进程），文件搬运经 fscore Driver 抽象（云盘也支持）。

**路由**：`GET /api/fs/pdf/info`（PdfInfo，只读无 AppGate）、`POST /api/fs/pdf/merge`、`POST /api/fs/pdf/split`（后两者挂 `AppGate("pdf_toolbox")`，router.go:150-153）。

**签名**：`func (h *SiteHandler) PdfInfo/PdfMerge/PdfSplit(c *gin.Context)`。

**关键逻辑**：
- 上限常量（:24-28）：单文件 ≤200MB（`pdfMaxFileBytes`）、合并 ≤30 份、拆分产物 ≤300 份、span 1~50。
- `checkPdfEntry`（:37-49）：扩展名 .pdf + 大小 1B~200MB。
- PdfMerge（:99-182）：≥2 份，输出落**首个文件目录**，默认名 `<首文件名>-合并.pdf`；`os.CreateTemp` 中转 → `api.MergeRaw` → Seek(0) → `d.CreateFile` → `touchPolicyUsage` + AuditLog。
- PdfSplit（:185-275）：`api.Split` 到临时目录 → 建 `<stem>-拆分/` 子目录（撞名 -1/-2）→ 逐个 CreateFile。
- `uniqueNameIn`（:52-67）：撞名追加 -1..-999。

**异常点**：
- PdfMerge 同时打开至多 30 个 ReadSeeker（每个最大 200MB）交给 pdfcpu——文件头注释声称"大小/数量上限防超大 PDF 撑爆内存与临时盘"，但实际内存/临时盘占用取决于 pdfcpu 内部 spool 策略，30×200MB 理论上限 6GB，防护主要靠数量×单文件上限而非流式处理。
- PdfMerge:123 `if c, ok := r.(io.Closer); ok` —— **内层变量 `c` 遮蔽了 gin.Context `c`**（defer 闭包内），当前无害但属明显坏味道。
- `uniqueNameIn` 调用约定不一致：PdfSplit 传无扩展 stem + ext=""（:247），PdfMerge 传**已含 ".pdf" 的 base** + ext=".pdf"（:159），撞名时产出 `name.pdf-1.pdf` 这种双扩展名。仅命名瑕疵。
- `uniqueNameIn` 999 次撞名后返回 base（覆盖已有文件），概率极低但语义是静默覆盖。

## 4. transcode.go（269 行）—— 按需视频转码（ffmpeg 外部命令）

**职责**：非项目常驻转码——默认视频 HTTP Range 原盘直出；本模块为浏览器不支持的编码（HEVC/监控录像）提供按需 ffmpeg 转码流。站点开关 `video_transcode`：off（默认）/auto（硬件优先实测）/sw（强制软编），**每请求实时读取站点设置，改完即生效**。

**路由**：`GET /api/fs/transcode`（Transcode，登录态 ?t= token）、`GET /api/admin/transcode/probe`（AdminTranscodeProbe，强制重探测）。

**关键逻辑**：
- 候选硬件编码器（:41-59）：`h264_qsv`、`h264_nvenc`、`h264_vaapi`（**硬编码 `/dev/dri/renderD128`**，探测前 `os.Stat` 该节点，不存在则跳过）；`libx264` 软编兜底恒参与。
- `probeTranscode(force)`（:85-129）：`ffmpeg -version` + 每个候选用 0.3s testsrc 实编测试；结果缓存 10min（`transcodeProbeTTL`）；双检锁。
- 并发闸：`transcodeSlots = make(chan struct{}, 2)`（:77），满则 429；超时 4h（`transcodeTimeout`）。
- Transcode 流（:150-254）：仅本地盘（driver 须实现 `Physical(vp)` 接口断言，:183-189）；`ffmpeg -i src <enc> -c:a aac -b:a 128k -movflags frag_keyframe+empty_moov+default_base_moof -f mp4 pipe:1` 分片 MP4 流式输出（边下边播/可拖动）；客户端断开（Request.Context 取消）即杀进程；硬编启动失败自动回退软编重试一次。

**异常点**：
- `runStream` 返回值语义混淆（:225-236）：客户端断开与 ffmpeg 失败都归约为 `wrote > 0`。若硬编 0 字节即失败**且客户端恰好断开**，会误判为"硬编失败"触发软编重试，对已死连接白跑一遍 ffmpeg（有 2 并发闸兜底，影响有限）。
- `cmd.Stderr = nil`（:210）——ffmpeg 错误全部不可见，排障只能靠猜（注释自知）。
- 单次 20s 探测上下文（:98）被 `-version` + 软编 + 3 个硬编测试**共享**：慢机上后面的测试可能被 ctx 超时截断，误判为不可用。
- `/dev/dri/renderD128` 硬编码不可配置（部分机器是 renderD129 等）。
- `exec.CommandContext` + defer Kill + Wait 处理正确；`-nostdin` 防 ffmpeg 吞 stdin。

## 5. exif.go（318 行）—— 照片时间流（纯手工 EXIF 解析）

**职责**：C3 照片时间流——提取拍摄时间（DateTimeOriginal，回退 DateTime/DateTimeDigitized），缓存进 `file_exifs` 表（user+policy+path 键，size/mtime 变化才重读），`GET /api/fs/photo-times` 一次返回目录内全部照片拍摄时间。**无第三方依赖**，手写 JPEG APP1 / PNG eXIf / WEBP EXIF chunk / 裸 TIFF 解析。

**路由**：`GET /api/fs/photo-times`（PhotoTimes，router.go:103，无 AppGate）。签名 `func (h *SiteHandler) PhotoTimes(c *gin.Context)`。

**关键逻辑**：
- 遍历上限（:24-30）：照片 ≤5000（`exifWalkMax`）、深度 ≤10、每层目录 ≤2000（`exifDirWalkMax`）、只读文件头 128KB（`exifReadLimit`，EXIF 段都在前部）。
- 缓存命中条件：`r.Size == e.Size && r.ModTime == e.ModTime`（:65）；miss 的解析后 `OnConflict DoUpdates` 批量 upsert（500/批，:86-89）。
- `extractExifTime`（:146-160）按魔数分派：JPEG(FFD8)/PNG/PNG? RIFF+WEBP（indexOf "EXIF" chunk）/TIFF(II|MM)。
- `exifFromTIFF`（:229-299）：IFD0 → ExifIFD 指针 0x8769 → tag 0x9003(DateTimeOriginal)/0x9004(DateTimeDigitized)，回退 IFD0 0x0132(DateTime)；`asciiValue` 处理 ≤4 字节内联与偏移两种存储。

**异常点**：
- `exifDirWalkMax=2000` 实际是**每层**目录计数（`dirs` 在 walkPhotos 每层重新计数，:112-121），不是全局上限——命名/注释（"目录遍历上限"）与语义有偏差，超深目录树实际可遍历目录数 = 2000×层数（受 exifWalkMax 5000 总量约束，影响有限）。
- WEBP 分支 `indexOf(b, "EXIF")`（:153）在前 128KB 全量扫描，图像二进制数据中偶然出现 "EXIF" 字节串会误当 chunk 头解析（解析失败仅返回空串，无崩溃风险）。
- `policyIDOf`（:95-101）忽略 `ShouldBindQuery` 错误；policyId 缺失时以 0 落缓存键（resolve 已校验 policyId，实际难触发）。
- JPEG 段遍历从偏移 2 逐字节找 0xFF（:179-183），若 APP1 前有异常填充会退化，但标准 JPEG APP1 紧随 SOI，可接受。

## 6. preview.go（208 行）—— 媒体预览边车（浏览器生成、零服务端 ffmpeg）

**职责**：B7 媒体预览边车。上传完成后**浏览器端**对视频逐时刻 seek+canvas 拼 sprite 大图、对音频 decodeAudioData 算波形峰值，POST 回服务端存边车文件：video → `pv-<key>.png` + `pv-<key>.json`；audio → `pv-<key>.json`。服务端零 ffmpeg 依赖（与 transcode.go 的按需转码是两条独立路线）。缓存键 `sha1("pv|kind|uid|vp|size|mtime")`——文件改写后键变化自然失效，随 ThumbDir 的 pruneThumbs 淘汰。读取走 `/fs/raw?pv=json|png`（fs.go:1432-1434 调用 `servePV`）。

**路由**：`POST /api/fs/preview`（PreviewUpload，挂 `AppGate("preview")`，router.go:118）。签名 `func (h *SiteHandler) PreviewUpload(c *gin.Context)`；`func (h *SiteHandler) servePV(c *gin.Context, x ctx3, d fscore.Driver, vp string, want string)`（:177，内部函数）。

**关键逻辑**：
- 校验链（:88-174）：requireWritable → resolveWritableByID → 文件必须已存在（先上传本体再回填）→ meta JSON `pvMeta.validate()`（video：帧 ≤1000、cols ≤50、单元格 ≤320px、时长 ≤24h；audio：峰值 ≤4000 且 ∈[0,1]、时长 ≤24h）→ sprite 必须 ≤8MB 且 PNG 魔数（0x89 'P' 'N' 'G'）→ **meta 重新 json.Marshal 落盘**（字段白名单，杜绝边车成为任意文件写入口）→ 失败路径均回删已写 png。
- 键含 uid：客户端无法伪造指向他人路径的边车。
- servePV：json 先查 audio 再查 video；png 只查 video；`Cache-Control: public, max-age=86400`（键含 size/mtime 可安全长缓存）。

**异常点**：
- `pruneThumbs(h.Fs.ThumbDir, 5000)`（:172）**每次上传边车都全目录扫描淘汰**——ThumbDir 大时每次上传都有目录遍历开销（与缩略图同款机制，属继承的设计）。
- 只有"新上传"（浏览器端上传）文件有边车；WebDAV/旧文件没有，播放器降级——文件头注释已明示，非缺陷。
- `pvSpriteCell=320` 校验的是元数据声明的 W/H，**不校验 PNG 实际像素尺寸**——恶意客户端可上传声明 320×320 实为 8MB 大图（已有 8MB 上限兜底）。

## 7. readability.go（249 行）+ readability_test.go（18 行）—— 网页正文抽取

**职责**：C4 网页剪藏的正文抽取，自研简化版（非 arc90 readability 移植）：删样板节点 → 块级容器打分（文本密度×(1−链接密度)+段落/逗号加权）→ 取最高分子树 → 按段落收集、丢弃高链接密度残留块。只服务剪藏场景；失败由调用方（clip.go）退回快照/原始文本。

**对外接口**：无路由，纯库函数 `func extractReadable(raw []byte) readableDoc`（:29）。依赖 `golang.org/x/net/html`。被 clip.go:95 调用。

**关键逻辑**：
- `dropAtoms`（:23-27）：script/style/noscript/nav/footer/header/aside/form/iframe/svg/button/template/link/meta/audio/video 连子树删除（先收集再删，:54-70）。
- `scoreBest`（:96-124）：候选 div/article/section/main/pre/table/blockquote/td，文本 >100 才计分；`score = text/1024*0.9 + paras*0.5 + commas*0.05`，再乘 `(1−linkDensity)`。
- `collectBlocks`（:164-183）：收集 p/li/pre/blockquote/h1-h4/tr/dd/dt；块内链接密度 >0.6 丢弃——**但 `|| fullTextLen(n) > 200` 使长块豁免**（:172），注释未提该豁免。
- 正文截断 `text[:contentMaxTextBytes]`（:47-49，256KB）——**按字节截断，可能切碎 UTF-8 多字节字符**（对比 contentsearch.go:185-188 有专门的 rune 边界回退修复，此处没有）。
- 标题：h1 优先、`<title>` 回退，`clipRunes` 截 120 rune。
- 测试（readability_test.go）：`TestExtractReadableFixture` 完全由环境变量 `FIXTURES` 驱动——**无 fixture 时循环体不执行、测试平凡通过，且无任何断言**（只 t.Logf）。等于没有回归保护。

**异常点**：字节截断切碎 rune（上述）；注释与代码的 200 字豁免不一致；scoreBest 对每个候选节点重算 fullTextLen（O(候选×子树)），大 DOM 下偏慢但可接受；测试无断言。

## 8. ocr.go（69 行）—— 图片 OCR 结果入库（识别在浏览器）

**职责**：C2 图片 OCR 入库。**服务端不跑 OCR、不引入外部依赖**——识别由浏览器 tesseract.js wasm 完成（web/src/utils/ocrQueue.ts），本文件只接收结果写入 B1 全文索引表 `file_texts`（复用 FileText 模型：图片路径 + OCR 文本）。

**路由**：`POST /api/fs/ocr`（SaveOcr，挂 `AppGate("ocr")`，router.go:120）。签名 `func (h *SiteHandler) SaveOcr(c *gin.Context)`，body `{policyId, path, text}`。

**关键逻辑**：文本 trim 后空则跳过；>200KB（`ocrTextMaxBytes`）按 rune 边界截断（:38-44，`utf8.RuneStart` 回退，正确）；resolveWritableByID 校验可写；`d.Stat(in.Path)` 只验存在（图片天然通过）；按 (user, policy, path) upsert。

**异常点**：
- **不校验目标文件是否为图片**——任何可写路径都可注入任意"OCR 文本"进全文索引（如给 .txt 伪造搜索命中）。影响限于自己盘（搜索按 user_id 隔离），属自我污染向量，注释也承认"图片天然通过"是复用 FileText 的副作用。
- 与 contentsearch.go 的增量索引共存：B1 只扫文本扩展名，不会覆盖/删除 OCR 行（注释 :5-6 说明），两写入方共享 upsert 模式。

## 9. contentsearch.go（265 行）—— B1 内容全文检索（懒索引 + LIKE）

**实现方式**：**不是 SQLite FTS，也没有 OCR 服务端参与**——`file_texts` 表 + SQL `LIKE %kw%` 匹配。懒索引模型：无常驻索引进程，查询时把本地盘上未索引/已变更的文本小文件读入库（每请求限量），再库内 LIKE 出命中并附 ±80 rune 上下文摘要。**云盘策略不参与**（只扫 `type="local"` 且非 disabled，:119）。删除/移动的旧索引行在命中验证（Stat）时顺手清掉，无删除钩子。

**路由**：`GET /api/fs/global-search?q=…&kind=content` → `SiteHandler.GlobalSearch`（fs.go:1260-1264）分派到 `ContentSearch`（:110），挂 `AppGate("global_search")`（router.go:100）。

**关键逻辑与限额**：
- `textIndexExts`（:23-29）：txt/md/csv/json/log/xml/html/yaml/代码扩展名/字幕(srt,vtt,ass,lrc)/nfo 等。
- 限额常量（:31-38）：单文件 ≤512KB、入库正文 ≤256KB、遍历深度 ≤6、每盘候选 ≤300、**每请求索引预算 200（失效，见下）**、结果 ≤40。
- 索引（:163-208）：size+mtime 未变跳过；读取 LimitReader(256KB+1)；截断后做 rune 边界回退修复（:185-188）；含 NUL 或非 UTF-8（如 GBK）不索引并删旧行。
- 匹配（:215-220）：`text LIKE '%'+escapeLike(kw)+'%'`，`Order("id DESC").Limit(80)`；**注释明确不写 ESCAPE '\'**——MySQL 字符串字面量反斜杠转义收尾引号会导致语法错误被 Find 吞掉（"永远搜不到"），MySQL LIKE 默认转义符即反斜杠。这是一处踩坑记录。
- 结果验证（:227-249）：策略不在可见列表→删行；Stat 失败（已删/改名）→删行；命中附 snippet。
- `snippet`（:46-69）：围绕第一个匹配截 ±80 rune，`runesBefore/runesAfter/decodeLastRune` 处理多字节边界。
- 关键字至少 2 字符（rune 计）。

**异常点**：
- **确认 bug：`budget` 从未递减**。`budget := contentIndexBudget`（:122）后只有 `if budget <= 0` 检查（:165），grep 全文件无任何 `budget--`/`budget -=` 赋值——**每请求 200 文件索引预算是死代码，`partial=true` 永不由此触发**。实际每次搜索可对每个可见本地盘最多打开/读取 300 个文件（contentPerPolicyCap），与文件头"每请求限量，防止大目录把请求拖死"的设计意图直接矛盾。多盘用户搜索延迟可被放大。
- **LIKE 转义只在 MySQL 下正确**：`escapeLike` 生成 `\%` `\_`，MySQL 默认转义符生效；但本项目默认回落 SQLite（modernc），**SQLite LIKE 无默认转义符**——SQLite 部署下含 `%`/`_` 的关键字会按字面反斜杠匹配而搜不到。生产用 mysql（env.local CP_DB=mysql）掩盖了该问题。
- `snippet` 潜在越界 panic：在 `lt := strings.ToLower(text)` 上定位后直接用同一字节偏移切 `text`。个别 Unicode（如 U+0130 "İ" 小写化后字节数变多）会使 `len(lt) > len(text)`，`endByte` 可能超过 `len(text)` 导致切片越界（gin.Recovery 兜住但 500）。概率极低，未验证可复现，列为疑点。
- `partial` 语义因 budget bug 而失真（永远 false，除索引异常外）。

## 10. system.go（218 行）—— 系统监控采样器（gopsutil v3）

**采样内容**：`StartSystemMonitor()`（main.go:96 调用）→ `startSystemSampler`（sync.Once 预热 CPU 计数器 300ms）→ 后台 goroutine **每 2s** 采样一次（`systemSamplerLoop` :85-103）：
- **CPU**：每核百分比 `cpu.Percent(0,true)` + 平均 `CPUPct`、型号 `cpu.Info()[0].ModelName`、逻辑核数；
- **内存/Swap**：`mem.VirtualMemory`（Total/Used/Pct）、`mem.SwapMemory`；
- **磁盘**：`disk.Partitions(true)` 全挂载点（按 Mountpoint 去重，注释提到 Windows `\\.\C:` 与 `C:` 双条目问题）、Total/Used/Free/Pct，按挂载点排序；
- **网络**：`gnet.IOCounters(true)` 与上次快照差分算 rx/tx 速率（B/s），跳过 lo/Loopback，只保留有过流量的接口；
- **主机**：hostname/OS/platform/kernel/uptime/Go 版本。

**数据流**：快照存全局 `sysLatest`（RWMutex 保护）；`GET /api/admin/system`（`AdminHandler.SystemInfo`，router.go:304，挂 `AppGate("system_monitor")`）**直接返回最近快照**（非阻塞，仪表盘 3s 轮询）；未就绪 503。SystemInfo 内也懒启动采样器（双保险）。

**异常点**：
- **确认 bug：网络收发字段整体互换**。:180 `n := sysNet{... RxTotal: c.BytesSent, TxTotal: c.BytesRecv}`——RxTotal 装的是发送字节；:192 `netSample{rx: c.BytesSent, tx: c.BytesRecv}` 同样；:185-188 `RxRate = ΔBytesSent/d`、`TxRate = ΔBytesRecv/d`。内部自洽（速率计算与存储一致），但**JSON 输出的 rx*/tx* 全部反向：仪表盘把上行显示为下行、下行显示为上行**。
- `round1`（:216-218）`int(f*10+0.5)` 对负值会向零取整偏差（本场景无负值，无害）。
- 采样循环无退出机制、无错误日志（gopsutil 各项错误静默跳过，快照字段留零值——前端无法区分"0"与"采集失败"）。
- 磁盘采样每 2s 全量 `disk.Partitions(true)`+Usage，网络挂载点多时有 IO 开销（未实测，提示）。

## 11. dlink.go（153 行）—— 签名直链（免登录下载）

**职责**：`DLHandler`（:24）签发/兑现免登录下载直链。本地策略服务端流式直出；云盘策略 302 跳转官方签名直链（`d.DirectURL`）。

**路由**：`GET /api/fs/dlink`（Create，登录态 ug2 组，router.go:294）、`GET /api/dl`（Serve，免登录公开，router.go:295）。

**签名机制**（回答任务书"t 参数？"——**不是 t 参数，是 `token` 查询参数**）：
- `sign`（:26-32）：载荷 `dlink|<policyID>|<uid>|<path>|<exp>`，`b64url(载荷) + "." + hex(HMAC-SHA256(载荷, Site.Cfg.Secret))`。
- `verify`（:34-61）：验签 → SplitN(payload,"|",5) → 解析 pid/uid/exp（`fmt.Sscanf`，错误忽略）→ `exp > 0 && now > exp` 才判过期。
- **无状态 HMAC，服务端无法吊销**（:94 注释自认）。

**Create 逻辑**（:64-110）：登录 + `Fs.Resolve` 可见性校验；builtin 策略（T: 内置资源库）仅 admin 可签发；目录拒绝；`expireHours` 默认 24，**≤0 强制回 24、>720 截断 720**（禁永久直链）。响应含 url/expireAt/permanent:false/name/size。

**Serve 逻辑**（:113-153）：验 token → 按属主 uid 取隔离目录 driver → 云盘支持 DirectURL 则 302 → 否则 `wrapDlink`（throttle.go:72-73，全局 20MB/s 限速桶）+ `dispositionOf`（fs.go:1397，html/svg 等可执行类型强制 attachment 防 XSS）+ `?att=1` 强制 attachment + `http.ServeContent`（支持 Range）。

**异常点**：
- **沿用 office.go 已淘汰的 `|` 分隔旧格式**（office.go:156 注释明言旧版 `|` 分隔"在路径含分隔符时歧义"而改 JSON，dlink 未跟进）。若路径含 `|`：SplitN 后 parts[3] 被截断、parts[4] 变成 "剩余路径|exp"，`Sscanf` 解析 exp 失败得 0 → **`exp > 0` 不成立 → 直链永不过期**。是否可触发取决于 `fscore.Clean` 是否放行 `|`（Windows 名净化可能拦截；未在本组文件内验证，列为疑点）。
- **注释与代码矛盾**：:63 文档注释写 "expireHours: 1/24/168/720，**0 = 永久**"，:94-97 代码却把 ≤0 强制为 24 且注释说"禁止签发永久直链"。文档注释描述的是已废止的旧行为。
- Serve 不复查策略状态/属主禁用：签发后用户被禁用或策略被停用，直链在到期前（最长 720h）仍可用。
- `fmt.Sscanf` 错误全部忽略（:54-56）；verify 中 parts[3]（路径）未做 Clean/越界复查——依赖签发时的 Clean，token 不可伪造故风险有限，但属信任前移。

## 12. filelock.go（159 行）—— B13 协作硬锁（检出即锁）

**用途**（回答任务书"文件锁用途"）：**不是** OS 文件锁，是应用层"编辑检出锁"（Nextcloud files_lock / Seafile 语义）。ONLYOFFICE 编辑器心跳（office.go Status/StatusShare，mode=edit）顺带登记编辑锁；**所有非编辑器写路径写前查锁：被他人持有且未超时 → HTTP 423**。锁键 = `属主策略ID|属主视图路径`（同一文件经自己盘/共享盘/分享链接打开归一到同一把锁，与 docKey 规范化同源）。

**设计**（:15-25 注释）：内存注册表而非 DB 字段——锁生命周期与"浏览器里开着的编辑器"同生共死：20s 心跳续期、90s（`editLockTTL = editSessionTTL`）无心跳自动过期（编辑器崩溃/断电自然解锁）；服务重启后前端 ≤20s 心跳重建，无 DB 脏锁。

**接口**：`touchEditLock`/`releaseEditLock`（office.go 心跳调用）、`editLockHeldByOther`、`rejectIfEditLocked(c, policyID, vp) bool`（写端点统一拦截，true=已写 423 必须 return）、`cleanLockPath`（锁键路径清洗，失败视为不拦截）。

**接入点**（grep 确认）：fs.go:435/483/999/1072/1213/2200（重命名/移动/删除/记事本保存/版本还原等）、upload.go:182/451（上传覆盖/分片完成）、usershare.go:475/586/675（共享盘写）、webdav.go:67-127（**WebDAV 走自己的 `davRejectIfEditLocked` 直接调 `editLockHeldByOther`**，返回 "423 locked:" 错误）。

**异常点**：
- **死代码 ×2**：`rejectIfEditLockedUID`（:121，注释说给 WebDAV 用——实际 WebDAV 没用，自己实现了 davRejectIfEditLocked）与 `editLockHolders`（:146，注释"lockInfoForBatch 给前端徽章输出持锁人"——**lockInfoForBatch 函数根本不存在**，editLockHolders 全仓无调用方）。grep 全仓确认无引用。
- 匿名分享锁以 uid=0 登记（office.go:654）；`rejectIfEditLocked` 对未登录上下文（u==nil）也取 uid=0（:113-116）→ 未登录写路径不会被访客锁拦截（`e.UserID != uid` 为 false）。当前未登录写路径是否经过此函数未逐一核对，列为疑点。
- office.go 的 Callback 保存路径不查锁直接覆盖——保存者是持锁编辑器本人，语义可接受；但若锁已过期（>90s 无心跳）而 DS 仍回调保存，覆盖不受阻（设计如此，注明）。
- 多实例部署下内存锁不共享（项目为单二进制单实例，前提成立）。

## 13. clip.go（182 行）—— 网页剪藏（不是系统剪贴板）

**职责**（回答任务书"剪贴板功能？"——**不是剪贴板，是网页剪藏 save-to-pan**）：C4 网页剪藏——服务端代抓 URL → readability 抽正文存 Markdown；可选附带原始 HTML 快照。SSRF 三层防线复用离线下载体系（`validateFetchURL` + `ssrfCheckRedirect` + `ssrfHTTP` 拨号层，:70）。

**路由**：`POST /api/clip`（Clip，挂 `AppGate("clip")`，router.go:122）。签名 `func (h *SiteHandler) Clip(c *gin.Context)`，body `{url, policyId, dir, snapshot}`。

**关键逻辑**：
- 抓取：20s 超时（`clipTimeout`）、6MB 上限（`clipMaxBody`，超限 413）、仅 text/html|text/plain（否则 422）、UA "CloudPanClip/1.0"。
- 落盘三分支：正文 ≥200 rune（`clipTextMinRunes`）→ 写 `# 标题\n\n> 剪藏自 <url> · 时间\n\n正文` 的 .md；纯文本页 → 原样 .txt；否则 422（提示可勾快照）。
- `clipBaseName`（:165-180）：标题清洗（正则剔 `\\/:*?"<>|` 与控制字符）+ 去尾点（Windows）+ 截 60 rune + 时间戳后缀防重名；无标题退域名。
- 快照：`snapshot=true` 时原始 HTML 另存 .html（失败不影响主结果，:132-139）。
- **"剪完即搜"**：.md 落盘后主动 upsert 一条 `model.FileText`（:143-158），不等懒索引。

**异常点**：
- :121 `fp, _ := fscore.Join(vd, base+".txt")` **忽略错误**——Join 失败时 fp 为空串，CreateFile("") 报 500"写入失败"，错误信息误导。
- 快照 .html 原样存储未消毒——后续经 /fs/raw 打开时的 XSS 防护依赖 raw 出口的 dispositionOf 强制 attachment（未在 dlink 之外的 raw 出口逐一验证，列为疑点）。
- `runeLen` 定义在本文件（:182），被 readability.go 与测试引用——公共小函数放 clip.go 属偶然归位。

## 14. update.go（536 行）—— 自更新机制

**版本注入**：`var Version = "dev"`（:26-28），构建时 `go build -ldflags "-X cloudpan/internal/handler.Version=<git short sha>"` 注入（与 AGENTS.md 构建命令一致）；未注入为 dev。

**更新源**（两种，站点设置驱动，:30-38 注释）：
1. **GitHub 仓库模式（默认）**：`update_repo=owner/repo`（缺省硬编码 `johngko/cloudpan`，:144）→ `api.github.com/repos/<repo>/releases/latest` → 资产挑选 linux+amd64/x86_64 > linux > 第一个（:178-194）；`update_proxy` 可选下载前缀（ghproxy/自建镜像，直接字符串拼接 `prefix + "/" + 原始URL`，:196-199）。
2. **直链模式**：`update_url` 直指二进制/压缩包，`update_version` 填版本号（缺省 "custom"），HEAD 探测大小（`httpHeadSize`）。

**路由**（router.go:329-332，管理员门）：`GET /api/admin/update/check`（Check）、`POST /api/admin/update/start`（Start）、`GET /api/admin/update/status`（Status，前端 2s 轮询）、`GET /api/admin/update/history`（History，`model.UpdateLog` 表倒序 50 条）。

**更新流程**（Start :235-277 → downloadAndReplace :281-390 → selfExec :508-516）：
1. 忙检查（downloading/replacing 中 → 409）。
2. goroutine：下载到 `<DataDir>/update/<name>.tmp`（30min 超时客户端、256KB 缓冲、每 300ms 上报进度/速度到全局 `upState`）。
3. `extractBinary`（:394-427）：ELF 魔数（0x7f 'E' 'L' 'F'）→ 裸二进制直用；.tar.gz/.tgz/.zip → 解包找 `cloudpan`/`cloudpan-*`/`cloudpan_*` 且**名字不含 "."** 的文件（extractTarGz :429 / extractZip :466）；**其他一律当裸二进制**（:418-421 default 分支）。
4. 替换：`os.Executable()` **必须在改名前取得**（:280-286 注释：改名后 /proc/self/exe 指向已删除 inode）→ `cur → cur.bak` 备份 → `bin → cur` → chmod 0755 → 删 bak。任一步失败回滚（rename 回去）。
5. 写 UpdateLog（success/failed）→ `time.Sleep(500)`（魔数，等日志落盘）→ `selfExec(binPath)`。
6. **selfExec**（:508-516）：先 `updateListener.Close()` 释放端口（否则 exec 继承 FD 表，新进程 net.Listen 同端口 EADDRINUSE——:496-498 注释），再 `syscall.Exec(path, os.Args, os.Environ())` 原地替换进程（继承工作目录/环境变量/nohup 日志）。
7. **与 main.go 配对**（已验证）：main.go:134 显式 `net.Listen("tcp", ":"+cfg.Port)`（注释：而非 r.Run，为自更新准备），main.go:138 `handler.SetUpdateListener(ln)`（:500-503 注入）；main.go:143-154 Serve 返回 `net.ErrClosed` 时识别为"更新自重启中"，睡 10s 给 exec 留接管时间后退出。配对完整。
- `compareVersion`（:82-96）：semverRe `^v?(\d+)\.(\d+)(?:\.(\d+))?` 三段数值比较，非语义化退字符串比较；`atoiDef` 手工解析数字。

**异常点**：
- **无校验和/签名验证**：下载产物不做任何哈希/签名核验，信任完全落在 TLS + GitHub（或管理员填的任意直链/代理前缀）上。管理员接口，但代理前缀模式下 `update_proxy` 可指任意主机——供应链信任面值得记录。
- **`.bak` 在 selfExec 成功之前就删除**（:388 在 downloadAndReplace 内删除，selfExec 在 Start 的后续步骤）：若新二进制是垃圾（见下条），exec 失败后磁盘上是坏二进制、旧二进制已无备份——**下次重启即死，且无法自动回滚**。
- **extractBinary default 分支盲信**（:418-421）：非 ELF 魔数且后缀不是 tar.gz/tgz/zip 的产物"当作裸二进制尝试"直接安装——.tar.xz/.deb/损坏文件都会被替换为可执行文件。与上一条叠加构成真实的更新砖化路径。
- `http.NewRequest` 错误被忽略（:147/:298/:519 `req, _ :=`）：update_url 配置含非法字符时 req 为 nil，`client.Do(nil)` panic——Start 的 goroutine 无 recover，**进程崩溃**（管理员配置触发）。
- `Version="dev"` 时 `compareVersion(ver, "dev")` 走字符串比较（"1.2.3" < "dev"）→ **dev 构建永远显示无更新**。
- `httpHeadSize` 返回 `resp.ContentLength` 可能为 -1（无长度响应），releaseInfo.Size 带负值。
- `syscall.Exec` 为 Unix 系 API，文件无 GOOS build tag——Windows 平台编译此包会失败（生产 Linux 不受影响；本地 Windows 镜像仅阅读）。
- `upState.Status` 成功重启后不复位 idle（exec 成功则进程已不在；exec 失败留 error 态，Start 忙检查只挡 downloading/replacing，可再次发起——合理）。

---

## 组内调用关系

```
main.go ── StartSystemMonitor() ──> system.go 采样循环 ──> sysLatest ──> AdminHandler.SystemInfo（/api/admin/system）
main.go ── StartDSHealthChecker() ─> office_ds.go 60s 探测 ─> dsHealth ─> activeDS()/dsHosts()/dsOrigins()
main.go ── net.Listen + SetUpdateListener(ln) ─> update.go selfExec 前关端口

router.go Setup:
  OfficeHandler.Config/ConfigShare ─> activeDS()（office_ds）+ signFileToken（HMAC）
                                  └─> docKeyFor ─> editSessions（presence）+ touchEditLock/releaseEditLock（filelock.go）
  DS 服务端: File/Callback ─> verifyToken ─> resolveShared/resolvePub ─> saveCallbackBody ─> dsHosts()（office_ds SSRF 白名单）
  OfficeHandler.Health（admin office-test）── 独立探测
  DLHandler.Create/Serve ─> 复用 officeTarget 类型作载体（sign/verify 独立实现，"|"-格式）
  SiteHandler.Clip ─> extractReadable（readability.go）─> contentMaxTextBytes（contentsearch.go）
              └─> model.FileText upsert ─┐
  SiteHandler.SaveOcr ─> model.FileText ─┼─> ContentSearch（LIKE 查询，fs.go GlobalSearch kind=content 分派）
  SiteHandler.ContentSearch ─> file_texts 懒索引（local 策略）
  SiteHandler.PhotoTimes ─> file_exifs 缓存
  SiteHandler.Transcode ─> ffmpeg 外部进程 + probeTranscode 缓存
  SiteHandler.PdfInfo/Merge/Split ─> pdfcpu
  SiteHandler.PreviewUpload / servePV（fs.go Raw ?pv=）─> ThumbDir 边车 + pruneThumbs
  filelock.rejectIfEditLocked <── fs.go / upload.go / usershare.go 写路径；webdav.go 用 davRejectIfEditLocked→editLockHeldByOther
  update.go ─> UpdateLog 表；Version 变量被 Check/Status 引用
```

## 改动痕迹（代码内证）

- office.go:156 注释"JSON 载荷避免旧版 `|` 分隔歧义"——token 格式曾演进；**dlink.go 停留在旧格式**（未同步演进）。
- office.go:567/649 "B13 协作硬锁"注释 + filelock.go 整文件带 B13 标记——协作锁是后期叠加进 Status/StatusShare 的。
- contentsearch.go:212-214 长注释记录 MySQL ESCAPE 踩坑（"错误被 Find 吞掉后表现为永远搜不到"）——修复痕迹。
- update.go:280/506 两处注释强调 /proc/self/exe 陈旧 inode 问题——事故后补的防御性注释。
- system.go:149 Windows 盘符去重注释——跨平台调试痕迹。
- readability_test.go 的 FIXTURES 环境变量模式——一次性调试测试遗留，非正式测试。
- clip.go:5 引用 `docs/improvement-research-2026-10.md C4`、exif.go C3、preview.go B7、ocr.go C2、contentsearch.go B1、filelock.go B13——编号体系与 docs 改进计划对应。

## 疑点列表（按严重度排序）

1. **contentsearch.go `budget` 从不递减**（:122/:165，grep 确认无赋值）——每请求索引预算 200 失效，单次搜索最多可读 300 文件×全部可见本地盘；"partial/note" 提示机制形同虚设。
2. **system.go 网络 Rx/Tx 字段互换**（:180/:185-192）——仪表盘上下行速率与总量显示反向。
3. **update.go 更新砖化路径**：extractBinary default 分支盲信非 ELF/非压缩包产物 + `.bak` 在 exec 成功前删除 + 无校验和——坏更新后旧二进制无备份。
4. **dlink.go `|` 分隔载荷**：路径含 `|` 时 exp 解析失败 → 直链永不过期（是否可达取决于 fscore.Clean 对 `|` 的处理，待验证）；且 :63 注释"0 = 永久"与代码矛盾。
5. **office.go Callback/saveCallbackBody 全静默**：保存失败不返回错误给 DS、不写日志——用户编辑成果可能无声丢失。
6. **contentsearch.go LIKE 转义仅 MySQL 正确**：SQLite 回落部署下 `%`/`_` 关键字搜索失效。
7. **filelock.go 死代码**：`rejectIfEditLockedUID`、`editLockHolders` 无调用方；注释引用不存在的 `lockInfoForBatch`。
8. **office_ds.go DSEndpoint 泄漏 JWT 密钥**到管理台前端响应；`dsMark` 的 url 参数未使用。
9. **update.go `req, _ :=` 忽略 NewRequest 错误**：非法 update_url 配置 → nil req → goroutine panic → 进程崩溃（管理员可触发）。
10. **readability.go 按字节截断正文**可能切碎 UTF-8（contentsearch.go 有修复、此处没有）；collectBlocks 注释漏掉 >200 字豁免；测试无断言。
11. **snippet() 潜在切片越界 panic**（ToLower 改变字节长度的 Unicode，如 U+0130）——概率极低，未复现。
12. **transcode.go runStream 把客户端断开与 ffmpeg 失败混为 `wrote>0`**——0 字节断开时误触发软编重试；探测 ctx 20s 被全部测试共享。
13. **ocr.go 不校验目标是否图片**——任意可写文件可注入伪造全文索引文本（自我污染，限本人可见范围）。
14. **dlink.go Serve 不复查策略状态/属主禁用**——签发后禁用用户最长 720h 内直链仍有效。
15. **匿名 office 状态共用 "anon" 会话**（office.go:525-527/:608-610）；未登录写路径 uid=0 与访客锁 uid=0 相同，可能互不拦截（filelock.go:113-116 + office.go:654）。