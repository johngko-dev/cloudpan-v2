# 08 · server/internal/driver 重读报告（2026-12-14）

> 依据：本地镜像磁盘文件逐行阅读；行数以磁盘为准。交叉引用了 fscore/path.go、fscore/registry.go、fscore/service.go、handler/upload.go、handler/dlink.go、handler/office.go、middleware/security.go、main.go、model/model.go。
> 所有结论均以代码为准，不以 AGENTS.md/注释为准。

## 一、文件清单与职责

| 文件 | 行数（磁盘实测） | 职责 |
|---|---|---|
| `server/internal/driver/common.go` | 123 | 包级共享工具：JSON 请求器 `jreq`、取值助手 `jstr/jnum/jarr/jmap`、`truncate`、**`persistPolicyOpt`（token 轮换落库）** |
| `server/internal/driver/pan123.go` | 456 | 123 云盘开放平台驱动（clientID/clientSecret 直取 token，无 refresh_token） |
| `server/internal/driver/aliyun.go` | 402 | 阿里云盘开放平台驱动（OAuth refresh_token 轮换）+ `AliyunAuthURL`/`AliyunExchangeCode` |
| `server/internal/driver/baidu.go` | 369 | 百度网盘 REST 2.0 驱动（access+refresh token，默认只读）+ `BaiduAuthURL`/`BaiduExchangeCode` |
| `server/internal/driver/tianyi.go` | 56 | 天翼云盘**占位驱动**（Cookie 挂载校验，12 个方法全部返回 notReady） |

## 二、common.go（123 行）

- **职责**：driver 包共享基础设施。
- **对外接口**（均为包内私有，非导出）：
  - `client = &http.Client{Timeout: 60s}`（包级共享，jreq 用）
  - `jreq(method, url string, headers map[string]string, body interface{}) (map[string]interface{}, error)`：JSON 请求；HTTP≥400 → `fmt.Errorf("HTTP %d: %s", …, truncate(body,200))`；JSON 解析失败 → "响应解析失败: …"。**错误串不含 URL**（对 baidu token 不入日志至关重要，已核实）。
  - `jstr/jnum/jarr/jmap`：类型安全取值，缺省返回 ""/0/nil。
  - `truncate(s string, n int) string`：按**字节**截断（可能切断 UTF-8 多字节字符，仅用于错误消息，无害但欠讲究）。
  - `persistPolicyOpt(policyID uint, key, val string)`（common.go:108-123）：读 Policy → `Opts()` → 改单 key → `UpdateColumn("options", …)`。**注释明确说明动机：驱动实例 10 分钟缓存销毁后轮换出的新 refresh_token 会丢失**。
- **异常点**：
  1. **`persistPolicyOpt` 所有错误被静默吞掉**：`policyID==0 || val==""` 直接 return（common.go:109）；`DB.First` 失败 return（:113-115）；`UpdateColumn` 错误 `_ =` 丢弃（:122）。无任何日志。落库失败时调用方（aliyun/baidu 的 token()）完全无感——内存里是新 token、库里是旧 token，缓存过期重建后拿旧 refresh_token 调用 → 授权永久失效，正是 AGENTS.md 警告的事故形态。
  2. `jreq` 中 `json.Marshal` 错误被忽略（`buf, _ :=`，common.go:24）——body 序列化失败会发出空 body 请求。
  3. `persistPolicyOpt` 读-改-写非原子：两个并发 token() 同时刷新会互相覆盖 options（与后文"无并发锁"叠加）。

## 三、Driver 接口契约（fscore/path.go:28-41）

12 个方法：`List / Stat / Mkdir / Rename / Move / Copy / Delete / Open / CreateFile / DirectURL / Quota / Capabilities`。`DirectURL` 约定"不支持返回 \"\""。`Cap{DirectDownload, Upload, StructureList}`。

注册（main.go:39-42）：四家均以 `func(p *model.Policy, _ *model.User)` 注册——**云盘驱动工厂一律忽略 user 参数**。
缓存（fscore/registry.go:45-68,81-86）：`DriverFor` 按 `driverCacheKey` 缓存实例；本地策略 key=`u<uid>:<pid>`（按用户隔离），**云盘策略 key=`p<pid>`（跨用户共享同一实例）**，TTL 云盘 10 分钟 / 本地 1 小时。

### 凭据存放与"按用户隔离"的真实语义
- 凭据全部存 **`model.Policy.Options`**（model.go:112，text 列，`json:"-"` 不出 API）：
  - pan123：`client_id`、`client_secret`（access_token 仅内存，可随时用 secret 重取，无需落库）
  - aliyun：`client_id`、`client_secret`、`refresh_token`（access_token 仅内存；轮换出的新 refresh_token 经 persistPolicyOpt 落库）
  - baidu：`client_id`、`client_secret`、`access_token`、`refresh_token`（轮换后两者都落库）
  - tianyi：`cookie`
- **隔离粒度是"策略"而非"用户"**：同一云盘策略被多个用户挂载时共享同一份凭据与同一驱动实例（含同一 idCache、同一 token）。只有 local 策略按用户隔离（`UserDirOf`）。这是 registry.go 的明示设计（注释"云盘策略共享缓存"），不是 bug，但意味着云盘凭据无法按用户拆分。
- 初始 OAuth 换码由 handler 完成并直接 `UpdateColumn("options", …)`（office.go:1003-1006 Callback、:1067-1069 Exchange），随后 `Fs.Invalidate(p.ID)` 使缓存驱动重建——与 driver 包内 persistPolicyOpt 是两条独立落库路径。

## 四、pan123.go（456 行）

- **类型**：`Pan123{ClientID, ClientSecret, accessToken, tokenExpire, idCache map[string]float64, idMu sync.Mutex, http *http.Client(120s)}`。
- **导出**：`NewPan123(p *model.Policy) (fscore.Driver, error)`（要求 client_id/client_secret 非空）。
- **实现的 Driver 方法**：12 个全部实现，**无 not-supported**（上传、直链、目录树均支持）。`Capabilities() = {DirectDownload:true, Upload:true, StructureList:true}`。
- **认证**：`token()`（:46-67）POST `/api/v1/access_token` 用 clientID/clientSecret 直取，**无 refresh_token、无轮换**——AGENTS.md"轮换必须落库"对本 driver 不适用（token 可由 secret 无限重取）。过期缓冲 exp-60s，`exp<300 → 300` 下限。
- **关键逻辑**：
  - `resolveID(vp)`（:91-148）：逐级列目录解析 fileID，`lastFileId` 游标分页（limit=100）。
  - `List`（:155-200）：分页列目录，`len(list)<100 || lastFileId<=0` 终止；顺手 `setCache(path.Join(dir,name), fileId)`（**正确的缓存键**）。
  - `CreateFile`（:353-410）：整文件 `io.ReadAll` 进内存 → MD5 作 etag → v2 预上传 `upload/file/request` → `data.reuse==true` 即**秒传返回** → 否则 PUT 第一片到 `uploadUrl` → `upload/file/complete`。
  - `Open` = `DirectURL` + `downloadToTemp`（:429-456，中转下载缓存到系统临时目录）。
- **异常点 / 疑点**：
  1. **【证实旧记录(a)：resolveID 缓存污染】** `curPathOf(fullPath, name)`（:150-153）是**空壳函数，直接返回 fullPath（父目录路径），忽略 name**。resolveID 列子项时 `d.setCache(curPathOf(curPath, name), fid)`（:131）把**每个子项都缓存到父目录的键下**，相互覆盖、最后一条胜出。后果：键 `/x` 最终存的是"/x 的最后一个子项 id"而非目录 /x 的 id；下一次 `resolveID("/x/y")` 在 :107 `cachedID("/x")` 命中**被污染的 id**（某个随机子项，通常是文件），对其列子目录 → 空 → 误报"123云盘路径不存在: /x"，或更糟：命中同名的另一目录 id 而操作错对象。与 List 写入的正确键（:190）互相矛盾——**同一缓存被两种语义写入**。这是确凿 bug。
  2. **【证实旧记录(b)：大文件上传静默截断】** `CreateFile` 中 `slice = data[:sliceSize]`（:394-396）：文件大于服务端 `sliceSize` 时**只上传第一片**，没有分片循环；随后 complete 却提交**全文件的 MD5 etag 与预上传声明的全 size**（:370-373, :404-407）。从客户端视角：>sliceSize 的文件内容被静默截断（是否被 123 服务端 complete 校验拒绝取决于对方，本代码无任何检查/报错）。另有：PUT 上传响应**不查 StatusCode**（:398-402 直接 Close）→ 上传失败也静默走 complete；`strings.NewReader(string(slice))`（:397）双重内存拷贝。
  3. 死代码/占位痕迹：`preID := jstr(dm, "parts"); _ = preID`（:385-386）——类型上 jstr 对数组返回 ""，明显是未写完的占位。
  4. `Mkdir` 缓存 `jnum(jmap(m,"data"), "fileID")`（:247）用大写 `fileID`，而解析列表用 `fileId`（:129）——123 API 字段大小写不一致，若实际返回 `fileId` 则缓存写入 0（污染缓存的又一来源）。
  5. `downloadToTemp` 缓存键 = `sha256(虚拟路径)[:16]`，**不含策略/账号/文件版本**：① 同路径文件在云端被改后仍命中旧缓存（`.part` 文件只要 Size>0 就直接复用，:434-436）；② **pan123 与 aliyun 共用此函数**，两个不同云盘策略下同一虚拟路径（如 `/a.bin`）会命中同一临时文件 → **跨账号内容串包**；③ 并发 Open 同路径无锁，`os.Create` 竞写同一文件；④ 缓存文件永不清理（磁盘泄漏）。
  6. `DirectURL` 在 `DownloadUrl` 缺失时返回 `("", nil)`（:350 jstr 缺省），调用方拿到空 URL 无错误——违反接口"不支持返回 \"\""之外的错误约定（静默空值）。
  7. resolveID 分页循环内每次都调 `d.headers()`（:114）→ 每页重取 token（有内存缓存时无害，纯浪费）。

## 五、aliyun.go（402 行）

- **类型**：`Aliyun{PolicyID, ClientID, ClientSecret, RefreshToken, AccessToken, DriveID, tokenExpire, idCache map[string]string, idMu, http(120s)}`。
- **导出**：`NewAliyun(p)`（要求 refresh_token 非空）；包级 `AliyunAuthURL(clientID, redirectURI, state string) string`（:52）；`AliyunExchangeCode(clientID, clientSecret, code, redirectURI) (refresh, access string, err error)`（:65）。被 handler/office.go:896/907/984/1047 消费（扫码回调 + oob 粘贴两条绑定路径）。
- **Driver 方法**：12 个全部实现，无 not-supported。`Capabilities() = {true,true,true}`。
- **认证/刷新**：`token()`（:78-108）POST `/oauth/access_token` grant_type=refresh_token；**refresh_token 每次刷新轮换、旧值作废**（:95-96 注释明示）→ 新值 `persistPolicyOpt(d.PolicyID, "refresh_token", rt)`（:97）**已落实 AGENTS.md 要求**（但落库错误被 common.go 静默吞掉，见二.1）。过期缓冲 exp-120s；`exp<300 → 7200`（与 pan123 的 300 下限不一致，魔法数字）。
- **关键逻辑**：
  - `driveID()`（:119-135）：首次调 getDriveInfo 取 default_drive_id 缓存。
  - `resolveID`（:150-182）：递归解析父目录 + `openFile/list`（limit=200）找子项；**缓存键 `path.Join(parent, name)` 正确**（与 pan123 不同）。
  - `List`（:189-226）：marker/next_marker 分页，limit=100。
  - `CreateFile`（:348-390）：整文件 ReadAll → SHA-256 `content_hash`（proof_version v1）→ `openFile/create`；`rapid_upload==true` 即**秒传返回**（:367-369，兼容字符串/布尔两种 JSON 形态）；否则按 `part_info_list` 循环 PUT 各片 → `openFile/complete`。
- **异常点 / 疑点**：
  1. **【证实旧记录(c)：分片循环每片重传整个文件】** :373-384：`for i, it := range parts { chunk := data; …; http.NewRequest("PUT", url, bytes.NewReader(chunk)) }`——`chunk := data` 是**整个文件**，每个分片 URL 都 PUT 全量数据，没有按 part 切片。单分片（<5GB 简单模式）时碰巧正确；一旦 `part_info_list` 返回多片（大文件），N 片 = N 倍全量流量且每片内容错误 → 文件必坏。`chunk := data` 与 `_ = i`（:383）是未写完的残留。注释声称"单分片简单模式，≤5GB"但**代码无任何大小校验**，`io.ReadAll` 无上限（5GB 文件 = 5GB 内存）。
  2. **【证实旧记录(d)之一：token 刷新无并发锁】** `token()` 对 `d.AccessToken/d.RefreshToken/d.tokenExpire` 的读写**无任何互斥**（idMu 只保护 idCache）。驱动实例按策略跨请求共享（registry.go），并发请求同时触发刷新时：两个协程用同一旧 refresh_token 请求 → 阿里侧轮换作废旧值 → 一方失败或**后完成者把较旧的轮换结果 persistPolicyOpt 覆盖库里较新的**（叠加 common.go 读改写非原子）→ 最坏情况授权永久失效需重新扫码。
  3. `driveID()` 第一次尝试 `jstr(jmap(m, "default_drive_id"), "")`（:127）是**死代码**：default_drive_id 是字符串字段，jmap 对其返回 nil → 恒为空；真正生效的是 :129 的 `jstr(m, …)` 兜底。功能不受影响，但是修改痕迹/冗余。
  4. 上传 PUT 响应同样**不查 StatusCode**（:378-382）。
  5. `Open` 复用 pan123 的 `downloadToTemp` → 继承其跨策略缓存串包/陈旧缓存/无锁竞写问题（见四.5）。
  6. `Mkdir` 用 `check_name_mode:"refuse"`，Move/Copy 用 auto_rename——语义不一致但可能是有意为之。

## 六、baidu.go（369 行）

- **类型**：`Baidu{PolicyID, ClientID, ClientSecret, RefreshToken, AccessToken, tokenExpire, idCache map[string]string, idMu, http(120s), readOnly bool}`；`readOnly = o["allow_upload"] != "true"`（:46，**默认只读**）。
- **导出**：`NewBaidu(p)`（access_token 或 refresh_token 至少一个）；`BaiduAuthURL(clientID, redirectURI, state)`（:51）；`BaiduExchangeCode(...) (access, refresh, err)`（:64）。被 office.go:898/909/991/1054 消费。
- **Driver 方法**：12 个全部实现，但：
  - **`CreateFile` 无条件返回错误**"百度网盘上传接口需应用白名单，暂不支持上传"（:308-310）——**即使 readOnly==false 也拒绝**。
  - `Mkdir/Rename/Move/Copy/Delete` 在 readOnly 时返回"只读模式"错误。
  - **矛盾点**：`Capabilities().Upload = !d.readOnly`（:325）——当 allow_upload=true 时对外宣称支持上传，实际 CreateFile 必失败。**能力声明与实现矛盾**。
- **认证/刷新**：`token()`（:79-107）：GET `oauth/2.0/token?grant_type=refresh_token&client_id=…&client_secret=…&refresh_token=…`；轮换出的新 refresh_token 与 access_token **都 persistPolicyOpt 落库**（:93-97）——**已落实 AGENTS.md**。无并发锁（旧记录(d)成立，同 aliyun 分析）。`exp<300 → 7200` 魔法数字同 aliyun。
  - 细节：初始 access_token（options 里的，30 天有效）载入时 `tokenExpire` 为零值 → 首次使用**必然**触发一次刷新，即使 token 仍有效（小浪费；百度 refresh 会再轮换，无功能危害）。
- **关键逻辑**：
  - `List`（:109-144）：`file?method=list&limit=1000`，**无分页**——超过 1000 项的目录被静默截断（疑点）。
  - `DirectURL`（:264-284）：`multimedia?method=filemetas&dlink=1` 取 dlink，**拼接 `&access_token=` + t 返回**（:283）。
  - `Open`（:286-306）：GET dlink（UA=`pan.baidu.com;netdisk`）→ **整文件读进内存** `byteReader`（:336-369，支持 Seek）——与 pan123/aliyun 的临时文件中转不同，大文件吃内存。
- **异常点 / 疑点**：
  1. **【问题4 核实：access_token 走 URL query，且确实不在脱敏清单内，但服务端日志实际不含它】** 所有百度 API 调用（List:118、Mkdir:182、Rename:198、Move:216、Copy:233、Delete:248、DirectURL:274/283、Quota:317、token 刷新:86、换码:68）都把 `access_token=` 放 URL query（百度 REST 2.0 的官方约定，无法避免）。核实脱敏链路：
     - `AccessLogger` 清单 = `{"t","token","st","pt"}`（main.go:122），`redactQueryValues`（security.go:180-196）按**精确键名**匹配 → **`access_token` 不匹配 `token`，不会被该清单打码**。
     - 但 AccessLogger 只格式化**入站**请求的 `param.Path`；driver 的百度 URL 是**出站**请求，根本不经过 AccessLogger；`jreq` 的错误消息只含状态码与响应体前 200 字节、**不含 URL**（common.go:48）——已逐点核实，**当前代码下百度 access_token 不会进入服务端访问日志**。
     - 真实暴露面：① `dlink+"&access_token="+t` 经 dlink.go:130-134 **302 到用户浏览器**（Location 头带 token，浏览器 devtools/历史/中间代理可见）；② 若未来任何代码把出站 URL 写日志或把 access_token 作为入站 query 参数，现有清单不会兜底（`token` 规则匹配不到 `access_token`）。
  2. **【错误映射缺陷：errno 从不检查】** 百度 REST API 惯用 **HTTP 200 + `{"errno":N}`** 表达业务错误；`jreq` 只拦 HTTP≥400 与 JSON 解析失败，baidu.go 全部方法**没有任何 errno 检查**，`wrapBaiduErr`（:328-333）只是加前缀。后果：目录不存在（errno 2/31066）、限流、权限错误等都被当成"成功但空结果"——如对不存在目录 List 会静默返回空列表而非报错。这是四家中最弱的错误映射。
  3. **死状态**：`idCache` 只被 `setCache`（:146-150，List 时写入）与 `invalidate`（:254-262）触碰，**没有任何读取方**（百度按路径直查 API，无 resolveID）——纯 write-only 死代码。
  4. `Rename` 中 `newPath := …; _ = newPath`（:192, :201）死变量。
  5. `DirectURL` 假定 dlink 已含 `?`（直接拼 `&access_token=`，:283）——若 dlink 无 query 会产出非法 URL（百度 dlink 惯例含 query，风险低）。
  6. List 无分页（见上）；`server_mtime`×1000 转毫秒（:139）正确。

## 七、tianyi.go（56 行）——确认为占位/未完整实现

- 结构体仅 `idMu sync.Mutex; http *http.Client; Cookie string`。
- `NewTianyi`（:23-29）只校验 `options.cookie` 非空；`http` 超时写成字面量 `120000000000`（纳秒 = 120s，等价但可读性差，魔法数字）。
- **12 个 Driver 方法全部返回 `notReady()` 错误**（"接口联调中，当前仅支持挂载校验"，:31-45）；`Capabilities()` 返回全 false 的 `Cap{}`。
- 所谓"挂载校验"仅指构造时 cookie 非空检查；`List` 等一律失败。
- 死代码痕迹：`invalidate`（:47）不属于 Driver 接口、无人调用；文件尾 `var (_ = os.Stat; _ = path.Join; _ = strings.TrimSpace; _ = http.MethodGet; _ = model.Policy{}; _ = fscore.Cap{})`（:49-56）**纯粹为让未使用 import 通过编译**的占位块——典型的"预留骨架"改动痕迹。
- **结论：tianyi 是未实现的实验性占位驱动，除 Cookie 存在性检查外无任何实际功能；无任何网络调用。**

## 八、四 driver 对照表

| 维度 | pan123 | aliyun | baidu | tianyi |
|---|---|---|---|---|
| 认证方式 | clientID+clientSecret 直取 token（无 OAuth） | OAuth2：client_id/secret + refresh_token | OAuth2：access_token + refresh_token | 手工粘贴网页 Cookie |
| token 刷新 | 过期用 secret 重取，**无轮换**（落库要求不适用） | refresh_token 轮换，**persistPolicyOpt 已落实**（aliyun.go:97） | 轮换 access+refresh，**persistPolicyOpt 已落实**（baidu.go:95,97） | 无（cookie 过期人工更新） |
| 刷新落库错误处理 | N/A | 静默吞掉（common.go） | 静默吞掉（common.go） | N/A |
| 刷新并发锁 | **无** | **无** | **无** | 无 token |
| 分片上传 | v2 预上传接口支持分片，但代码**只传第 1 片**（>sliceSize 截断） | part_info_list 循环，但**每片重传全文件**（多片必坏） | 不支持（CreateFile 恒报错） | 不支持 |
| 秒传对接 | 内容 MD5 作 etag，预上传响应 `reuse==true` 即秒传（pan123.go:381） | 内容 SHA-256 `content_hash`+proof_version v1，`rapid_upload==true` 即秒传（aliyun.go:367） | 无上传故无秒传 | 无 |
| fscore 本地秒传台账 | 不参与：`PhysicalOf` 对云盘报错"仅本地存储支持秒传"（upload.go:34-37）；分块上传 complete 亦被 `LocalRoot` 门禁拒绝（upload.go:455-458）——**台账只服务本地盘**，云盘秒传全靠厂商侧 | 同左 | 同左 | 同左 |
| 限速 | 无客户端限速 | 无 | 无 | 无（dlink.go:151 的 wrapDlink 20MB/s 仅限本地流式出口，云盘 302 直连不受限） |
| 错误映射 | jreq HTTP≥400 + mkdir/upload 查 `code!=0`；其余接口不查 code | jreq HTTP≥400（开放平台错误带状态码，够用） | **errno 从不检查**，200+errno 业务错误被当成功（最弱） | 统一 notReady |
| 下载模式 | DirectURL + downloadToTemp 临时文件中转 | 同 pan123（共用函数，缓存键冲突风险） | dlink 302 直连或全量读内存 byteReader | 不支持 |
| 写权限门禁 | 无 | 无 | readOnly 默认只读（allow_upload≠true） | 全禁 |

## 九、旧记录复核结论

| 旧记录 | 结论 | 证据 |
|---|---|---|
| (a) pan123 resolveID 缓存污染 | **证实** | `curPathOf` 空壳返回父路径（pan123.go:150-153），:131 把子项 id 写到父键下，后续 cachedID 命中污染值 |
| (b) pan123 大文件上传静默截断 | **证实** | :394-396 只取 `data[:sliceSize]`，无分片循环，complete 仍报全量 size/MD5；PUT 响应不查状态码 |
| (c) aliyun 分片循环每片重传整个文件 | **证实** | :373-384 `chunk := data` 全量 PUT 到每个 part URL，无切片 |
| (d) 三家 token 刷新无并发锁 | **证实** | pan123.go:46-67、aliyun.go:78-108、baidu.go:79-107 的 token() 均无互斥；驱动实例跨请求共享（registry.go:66），idMu 只锁 idCache 不锁 token 字段 |

## 十、改动痕迹汇总

1. pan123.go `curPathOf` 空壳（:150-153）+ `preID … _ = preID` 占位（:385-386）——上传/缓存重构未完成的残留。
2. aliyun.go `chunk := data` + `_ = i`（:376,383）、`driveID` 双重取法（:127 死 + :129 活）——分片逻辑未写完、driveID 取法修过一半。
3. baidu.go `_ = newPath`（:201）、write-only idCache——从"路径缓存"方案退化为纯路径 API 后的残留。
4. tianyi.go 尾部 import 占位 var 块（:49-56）、`invalidate` 死方法——骨架预留。
5. common.go `persistPolicyOpt` 注释与 registry.go:64 的"10 分钟缓存"互相印证，说明落库函数是后加的补丁（对应 AGENTS.md 安全红线的事故驱动）。

## 十一、疑点清单（按严重度）

1. **[高] persistPolicyOpt 静默失败**：轮换 token 落库失败无任何告警，重启/缓存重建后授权可能永久失效（common.go:108-123）。建议至少 log。
2. **[高] baidu errno 不检查**：业务错误被当成功空结果（baidu.go 全文 + common.go jreq），错误映射与另两家不一致。
3. **[高] pan123 CreateFile 截断 + aliyun CreateFile 全量重传**：两家云盘的大文件上传路径实际不可用/必坏（pan123.go:394、aliyun.go:373-384）。当前生产若有人用云盘上传大文件，值得核查是否真的成功过。
4. **[高] downloadToTemp 缓存键不含策略/账号**：pan123 与 aliyun 跨策略同路径串内容（pan123.go:430-436）；且缓存永不失效、永不清理、并发竞写。
5. **[中] token() 无并发锁**（三家）：并发刷新竞态 + persistPolicyOpt 读改写非原子，最坏授权失效。
6. **[中] baidu Capabilities.Upload 与 CreateFile 恒失败矛盾**（baidu.go:325 vs :308）。
7. **[中] baidu List 无分页**：>1000 项目录静默截断（baidu.go:118）。
8. **[中] pan123 Mkdir 缓存字段 `fileID` vs 列表 `fileId` 大小写不一致**（pan123.go:247 vs :129），可能持续写入 0 污染缓存。
9. **[低] baidu 初始 access_token 首次必刷新**（tokenExpire 零值，baidu.go:80）；DirectURL 拼 `&access_token=` 假定 dlink 含 query（:283）。
10. **[低] aliyun "≤5GB" 仅注释无校验**，io.ReadAll 无上限（aliyun.go:347-353）；pan123 同样全量 ReadAll（:364）。
11. **[低] exp 兜底魔法数字不一致**：pan123 `exp<300→300`（-60s 缓冲），aliyun/baidu `exp<300→7200`（-120s 缓冲）。
12. **[低] truncate 按字节切断 UTF-8**（common.go:99-104，仅影响错误消息）。

## 十二、专项问答（按任务要求）

- **Q1 接口覆盖**：四家都实现全部 12 个 Driver 方法。pan123/aliyun 无 not-supported；baidu 的 CreateFile 恒 not-supported（报错文案），写操作受 readOnly 门禁；tianyi 12 个方法全部 not-supported（notReady）。凭据存 `policies.options` JSON 列（`json:"-"` 不出 API）；**按策略隔离而非按用户**——云盘策略跨用户共享凭据与驱动实例（main.go:39-42 忽略 user；registry.go:81-86 key=`p<pid>`）。
- **Q2 token 轮换落库**：aliyun ✓（aliyun.go:97，仅轮换出的新 refresh_token）；baidu ✓（baidu.go:95 refresh + :97 access）；pan123 不适用（无 refresh_token，secret 可无限重取，代码中确无 persistPolicyOpt 调用——已 grep 全包核实仅 aliyun/baidu 调用）；tianyi 不适用（Cookie 无轮换）。**persistPolicyOpt 的错误全部被静默吞掉**（First 失败 return、UpdateColumn `_ =`），无日志。
- **Q3 旧记录复核**：(a)(b)(c)(d) 全部证实，证据见第九节。
- **Q4 baidu token 走 query / 脱敏**：是，全部走 URL query；`access_token` 不在 `t/token/st/pt` 精确匹配清单内；但 AccessLogger 只记录入站请求路径、jreq 错误不含 URL，故**当前服务端日志不会含百度 token**。暴露面在 302 Location（dlink.go:132）把带 token 的 dlink 交给浏览器，以及未来代码若记录出站 URL 会漏。
- **Q5 秒传对接**：fscore 的 SHA-256 台账（file_hashes/file_hash_copies）**只服务本地盘**——云盘策略在 instantUpload 被 `PhysicalOf` 拒绝（"仅本地存储支持秒传"，upload.go:34-37）、分块 complete 被 `LocalRoot` 拒绝（upload.go:455-458）。云盘秒传是**厂商侧**语义：pan123 用 MD5 etag + `reuse` 标志（pan123.go:368-383）；aliyun 用 SHA-256 content_hash + `rapid_upload`（aliyun.go:357-369）；baidu 无上传故无秒传；tianyi 无。AGENTS.md 所谓"百度语义"指台账的副本计数设计（service.go:150-156 注释），与 baidu driver 本身无关。
- **Q6 tianyi**：确认占位。56 行，仅 cookie 存在性校验，12 方法全 notReady，Capabilities 全 false，无网络调用，尾部 import 占位块是骨架痕迹。
