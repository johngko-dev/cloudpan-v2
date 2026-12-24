# 17 杂项工具与横切 store 重读报告（fe-utils-misc）

日期：2026-12-14。依据：本地镜像 `C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r` 磁盘文件。镜像内无 `.git`，**无法核查 git 改动痕迹**，改动痕迹仅能从文件头注释中的波次标记（B9/B14/C2/C4）推断。

---

## 1. web/src/utils/crypto.ts（77 行）+ crypto.spec.ts（88 行）

### 职责
E2E 加密分享的核心加解密原语（纯客户端，crypto-js 实现）。

### 对外接口（导出）
- `genEncSalt(): string` — 16 字节随机盐 → base64（24 字符）。
- `encEncryptBytes(password, saltB64, data: Uint8Array): string` — 加密任意字节流，产物格式 `base64(iv) + ':' + base64(ct)`。
- `encDecryptBytes(cipherText, password, saltB64): Uint8Array` — 解密；无 `:` 分隔符抛 `Error('密文格式错误')`。
- `encDecryptText(...)` — UTF-8 文本解密（TextDecoder）。
- `encDecryptBlob(..., mime='application/octet-stream')` — 解密为 Blob（保留 MIME）。
- 内部：`deriveKey`（PBKDF2）、`wordsFromBytes`/`bytesFromWords`（Uint8Array ↔ WordArray，大端约定）。

### 关键参数（与红线核对）
- `ITERATIONS = 100000`（crypto.ts:8），PBKDF2-SHA256、`keySize: 8`（=256bit）、AES-256-CBC + PKCS7、随机 16B IV（crypto.ts:47-50）。
- **与 AGENTS.md 红线「PBKDF2 10 万轮 + AES-256-CBC，密钥不过服务端」一致**：密钥派生完全在浏览器，服务端只见密文与盐。
- 精确说明「密钥不过服务端」：创建分享时提取码明文会 POST 给服务端，但服务端只存 `hashPassword(in.Password)` 哈希用于访问校验（server/internal/handler/share.go:134-136），并强制校验盐为 16B base64（share.go:101-104）、加密分享强制 `allowEdit=false`（share.go:94-106）、与文件收集模式互斥（share.go:115-118）。服务端无任何解密路径。

### 依赖/被依赖
- 依赖：`crypto-js`（package.json `^4.2.0`，@types `^4.2.2`；镜像无 lockfile，精确锁定版本不可考）。
- 被依赖：`shell/SharePage.vue:154` 导入 `encDecryptText, encDecryptBlob`（消费端：`info.encrypted` 时用用户输入的提取码 pwd + `info.encSalt` 本地解密，fetchCipher(rel) 拉密文——SharePage.vue:393-509，细节归他人组）；`utils/shareEncrypt.ts` 导入 `genEncSalt, encEncryptBytes`。spec 自测。

### spec 覆盖
盐长度/唯一性、二进制往返（含 0x00/0xff）、密文格式与随机 IV、70KB 跨 WordArray 边界、错密码/错盐解不出原文、缺分隔符报错、UTF-8 中文 emoji 往返。覆盖良好。

### 异常点
1. **无认证加密**：AES-CBC 无 HMAC/GCM，密文可被篡改而不被发现（篡改→解密乱码或 PKCS7 错）。spec 也承认「拒绝或乱码」。属设计取舍，非 bug，但值得记录。
2. crypto-js 为同步实现：10 万轮 PBKDF2 在 SharePage 主线程解密时会阻塞 UI 数百 ms（无 worker 化）。
3. `encDecryptBytes` 不校验 IV 长度是否 16B；畸形 base64 靠 crypto-js 抛错。
4. crypto.ts:63 有一处 `as CryptoJS.lib.CipherParams` 局部窄化（注释已解释：运行时接受 `{ciphertext}` 简对象）——有注释，非隐藏 any。

---

## 2. web/src/utils/shareEncrypt.ts（89 行）

### 职责
加密分享的**属主侧流水线**（与 crypto.ts 分工：crypto.ts 是原语，本文件是编排+上传）。

### 对外接口
- `interface ShareEncryptProgress { done; total; name }`
- `interface EncSharePlan { policyId; path; isDir; password }`
- `createEncryptedShare(plan, extra{expireDays?, allowDownload?, previewEnabled?}, onProgress?): Promise<{token; id; salt; count}>`

### 关键逻辑与数据流
1. 校验提取码 ≥4 位（兼作解密密钥，:56-58）。
2. `genEncSalt()` → `POST /shares`（带 `encrypted:true, encSalt:salt`，服务端存分享记录）:59-69。
3. `collectFiles`：经 `/fs/list?policyId=&path=` 递归收集（登录态），上限 `MAX_FILES = 500`（:13）。
4. 逐文件**顺序**执行：`fetch('/api/fs/raw?...', {Authorization: Bearer})` 拉原文（原生 fetch 手动附 token，:78-80）→ `encEncryptBytes` 本地加密 → `POST /shares/:id/encrypt-file?path=<rel>&mtime=<ms>` 上传密文（timeout 30 分钟，:85）。服务端 `EncryptFile`（share.go:233-）校验路径在分享根内、上限 2GiB，只存密文。
5. 失败即抛出；分享记录保留（注释：可取消删除）。

### 依赖/被依赖
- 依赖：`api/http`（get/post/getToken）、`./crypto`。
- 被依赖：`apps/Explorer.vue:579`、`apps/Notepad.vue:99`（创建加密分享入口）。

### 异常点
1. **死代码**：`walk` 在 `out.length >= MAX_FILES` 时静默 return（:30,34），因此 `files.length` 恒 ≤500，:72 的 `if (files.length > MAX_FILES) throw` **永远不会触发**；且超限时是静默截断（只上传前 500 个文件）而非报错——与 :72 报错意图矛盾。
2. 先建分享记录再逐文件上传，中途失败会留下「空壳/半壳」加密分享（注释承认，依赖用户手动取消）。
3. 全量文件先读进内存再加密（单文件级，无流式）；大文件靠 30min 超时兜底。
4. `single file` 分享 `rel=''`、`mtime:0`（:26），服务端单文件恒存键 "file"（share.go:249 注释）。

---

## 3. web/src/utils/sha256.ts（162 行）

### 职责
秒传哈希：纯 JS SHA-256 实现，兜底非安全上下文（http://局域网IP 访问时 `crypto.subtle` 为 undefined，:1-4 注释）。

### 对外接口
- `sha256Hex(buf: ArrayBuffer): string` — 一次性同步哈希。
- `sha256(buf): Promise<string>` — 优先 `crypto.subtle.digest`，异常/不可用回退纯 JS（:60-68）。
- `EMPTY_SHA256` 常量（0 字节文件哈希，:71）。
- `class Sha256` — 增量 update/digest 两阶段流式哈希（:79-162），供 4MB 分片边读边喂，峰值内存 1 块。

### 与 workers/hash.worker.ts 的分工（worker 45 行，已读）
worker 负责**文件级流式**：0 字节→EMPTY_SHA256；≤16MB 整块读入，安全上下文走 subtle、否则 `sha256Hex`，buffer 以 transferable 零拷贝回传给上传分片循环复用（B14：哈希移出主线程防卡顿）；>16MB 按 4MB chunk 喂 `Sha256` 增量类。即：**worker 是消费者，sha256.ts 是算法库**。主线程侧 `stores/transfer.ts:3` 也直接导入 `sha256, Sha256, EMPTY_SHA256`（小文件/内联路径）。

### 异常点
1. `Sha256.digest()` 的 `bitLenLo = (this.totalLen << 3) >>> 0`（:114）：JS 位运算截断到 32 位，但 `bitLenHi = floor(totalLen / 0x20000000)`（:113）补高位，组合后对 <4GB 文件**正确**——易被误读为 bug，实际无碍。
2. 模块级共享 `const W = new Uint32Array(64)`（:77）被所有 Sha256 实例复用；processBlock 同步执行故安全，但不可重入/不可跨 await——当前用法（worker 内串行）成立。
3. `sha256Hex` 对 >2^32 字节 buffer 的长度编码理论上溢出，实际 ArrayBuffer 达不到，忽略。
4. 无单测文件（sha256 无 spec）；正确性依赖算法直译。

---

## 4. web/src/utils/clipboard.ts（25 行）

`copyText(text): Promise<boolean>`：安全上下文优先 `navigator.clipboard.writeText`，失败/非安全上下文（http://IP）回退隐藏 textarea + `execCommand('copy')`。被依赖：OfficePage.vue:86、useGlobalSearch.ts:13、Notepad.vue:98、Explorer.vue:580、ShareCenter.vue:97、SettingsApp.vue:536、SftpPanel.vue:5。
异常点：回退路径在 `await` 之后执行，可能已脱离用户点击手势（注释自己强调「要在点击手势内同步执行」，但 async 签名使然无法完全保证）——已知局限，代码注释坦承。`execCommand` 已废弃但各内核仍支持。

## 5. web/src/utils/drop.ts（118 行）

### 职责
拖拽文件收集（确认是拖拽上传的输入侧）。兼容三种浏览器行为：标准展开 / 未展开文件夹（webkitGetAsEntry 递归）/ items+files 混合内核（两来源合并去重，:1-7 注释）。

### 对外接口
- `interface DroppedFile { file: File; rel: string }`（rel=相对路径）
- `interface DropResult { files; emptyDirs: string[]; problems: string[] }`
- `collectDropFiles(dt: DataTransfer): Promise<DropResult>`

### 关键逻辑
entries API 可用→`walkDir` 递归（readEntries 循环读到空批，:34-37）；不可用→扁平 files。混合内核用 `rel+'\0'+size` 键去重（:99-115），并跳过已遍历目录的 0 字节占位项（:113）。空目录进 `emptyDirs`（调用方需显式建目录），读取错误进 `problems`（调用方提示，避免静默丢失）。
被依赖：`apps/Explorer.vue:578`、`apps/terminal/SftpPanel.vue:4`。
异常点：① 去重键 rel+size 可能误杀「同路径同名同大小的两个真实文件」（极端场景）。② 空子目录与其父目录可能同时进 emptyDirs（:64 与 :69 各推一次）——语义上或为有意（都确实为空），未注释说明。

## 6. web/src/utils/mobileBackup.ts（154 行）

### 职责与存储位置（回答特别要求 4）
B9 相册自动备份，纯前端本地游标增量：
- **备份什么**：相册目录内媒体文件（IMG: jpg/jpeg/png/webp/gif/heic/heif/bmp；VID: mp4/webm/mov/mkv/avi/m4v，:8-9），上传目的地 = 网盘 `/手机备份`（`BACKUP_DIR`，:13）。
- **存哪里**：IndexedDB `cp_backup`（version 1）两个 store：`cfg`（目录句柄 dirHandle）、`seen`（游标，keyPath 'k'，键 = `name|size|lastModified`，:94-96）。开关存用户设置 KV `mobile_backup`（settingsApi，跨设备偏好，:5 注释）。
- **与 Photos.vue 的关系**：**没有直接关系**——grep Photos.vue 无任何 backup 引用。备份 UI 在 `apps/SettingsApp.vue:745,807,818`（手动模式 `runBackup(policyId, add, files)`），自动循环在 `shell/usePwaShell.ts:4,48-56`（`startBackupLoop`，桌面激活期间每 10 分钟 + 进桌面 20s 后先扫一轮）。lead 假设的「配合 Photos.vue」不成立。

### 两种模式
- File System Access 可用（Chrome/Edge）：`pickBackupDir()` 选目录存句柄；`runBackup` 自动模式 `walkDir`（深度≤4、上限 3000 文件，:10-11）过滤未见文件。
- 不支持（Safari/Firefox）：手动选照片，游标同样跳过已备份。

### 关键细节/异常点
1. **先记游标再上传**（:140-142）：半途刷新不重复上传，但上传失败的文件会被永久跳过（注释承认「漏的上次靠下次重选手动补」）——有意取舍，风险记录在案。
2. `clearBackupDir` 用 `idbPut('cfg', null, 'dirHandle')` 存 null；`getBackupHandle` 以 `|| null` 归一。
3. `startBackupLoop` 的 20s `setTimeout` 初扫不受返回的 timer 清理控制（stop 后 20s 内仍可能触发一次，但 `shouldRun` 门控兜住）——轻微。
4. `pickBackupDir` 成功选目录即置开关 'on'，与首次实际扫描解耦。
5. 权限续用：`queryPermission`→`requestPermission`，拒绝则静默 return 0（:132-136）。

## 7. web/src/utils/lunar.ts（66 行）

农历/节气/法定节假日工具（lunar-typescript，6tail 算法）。
- 导出：`interface DayInfo`（y/m/d/weekday(0=周日)/lunarShort/ganzhi/label/labelKind/isWeekend）、`dayInfo(dt: Date): DayInfo`、`WEEKDAYS_CN`。
- 标签优先级：法定节假日（含调休 work/holiday）> 农历节日 fest > 节气 jieqi（:51-62）。
- 节假日表按年惰性加载 + Map 缓存，越界年份静默降级（:24-36）。
- **依赖版本**：package.json `lunar-typescript: ^1.8.6`；镜像无 pnpm-lock/package-lock，**锁定版本不可核实**（只能确认声明范围）。
- 被依赖：`themes/windows/WinDateBox.vue:26`、`widgets/CalendarCard.vue:31`、`widgets/ClockCard.vue:30`。
- 异常点：`holidayOf` 缓存无淘汰（年份数有限，可接受）；`getFestivals()` 取第一个（:57），一天多节日只显其一。

## 8. web/src/utils/pwa.ts（143 行）

### 职责
B9 PWA 前端件：SW 注册、Web Push 订阅、Share Target 收件箱排空。设计原则（:1-3 注释）：SW 只做「收」，「处理」都在登录态应用内（SW 无登录凭据）。

### 对外接口
- `swSupported()` — SW 可用 = serviceWorker 存在 **且**（安全上下文 或 hostname ∈ {127.0.0.1, localhost}）→ http://局域网IP 部署下 PWA 全不可用（与 sha256.ts 的非安全上下文问题同源）。
- `registerSW()` — 注册 `/sw.js` scope '/'（main.ts:35 调用）。
- `pushSupported()` / `enablePush(): Promise<string>` — 权限→`pushApi.vapid()` 取公钥→urlBase64ToKey→subscribe→`pushApi.subscribe` 上报；返回 UI 文案。
- `resubscribePush()` — 已授权时静默幂等补订阅（usePwaShell 桌面启动时调，服务端重启/换 VAPID 自愈）。
- `interface ShareEntry { at; files[{name,type,blob}]; text; url }`、`readShareQueue()`、`drainShareInbox(policyId, transferAdd, toast?): Promise<number>`。

### drainShareInbox 数据流（与 sw.js 对接）
读 IndexedDB `cp_share`/`queue`（keyPath 'at'，与 sw.js 同一库——**schema 在两处各写一遍**，漂移风险）→ 逐条：文件→`transferAdd(pid, '/来自分享', files)` 进上传队列；有 url→`clipApi.clip`（C4 服务端 readability 剪藏），失败退回 `fsApi.writeText` 存 `/来自分享/剪藏-<14位时间戳>.md`；纯文本→同名 md 落盘；每条成功后从 IDB 删除（崩溃重启幂等重放）；单项失败保留待下次。

### 异常点
1. IDB schema（cp_share/queue/keyPath at）在 pwa.ts:71-78 与 sw.js:8-18 重复定义，无共享常量。
2. `drainShareInbox` 逐条串行，文件多时耗时；无并发。
3. `enablePush` 中 `Notification.permission === 'denied'` 早退文案正确；但 subscribe 失败无 catch 包裹的分级处理（抛给调用方）。

## 9. web/src/stores/notify.ts（129 行）

### 职责
站内通知：30s 轮询未读数 + SSE 实时推送 + 打开面板拉列表（上限 50 条）。

### 状态/接口
state：list/unread/open/loading/timer/es/streamDown/sseFails/sseTimer；getter `hasUnread`；actions：`poll`（未读专用计数接口，避免列表 50 上限算小角标，:47 注释）、`openPanel`/`close`/`refresh`（list(50)+unread 并发）、`markRead`（已读项重复点击不重复减，:55）、`markAll`、`clear`（软清除：数据保留库中，本地清空，:65）、`startPolling`/`stopPolling`、`startStream`/`openStream`/`stopStream`。

### 门控落实（回答特别要求 2）——**已落实，三层**
1. **轮询+SSE**：`startPolling` 内 `if (!appstate.isAvailable('notify')) return`（notify.ts:78），且 appstate 未加载时挂模块级 `permWatcher`（watch [loaded, allowed]）等权限决断后才 start（:83-85）——注释明确「权限未决时不能按默认允许开流」。
2. **铃铛显示**：三个主题的铃铛/通知入口均 `v-if="notifyAvail"`，notifyAvail = `appstate.isAvailable('notify')`（WinTaskBar.vue:62,147；DeepinDock.vue:35,101；MacMenuBar.vue:20,93）。
3. **调用侧**：startPolling/stopPolling 由主题任务栏 onMounted/onUnmounted 调（WinTaskBar.vue:209,217 等）。

### SSE 细节
`/api/notify/stream?t=<JWT>`（EventSource 不能自定义头，token 走 ?t= 符合前端约定）；`onopen`→refresh；`notify` 事件→refresh；onerror→自行关闭+指数退避 1s→60s（SSE_BASE_DELAY/SSE_MAX_DELAY），连续 `SSE_GIVE_UP=8` 次放弃重连，`streamDown=true` 暴露给面板提示「改为定时刷新」，轮询兜底；重连前检查 `this.timer` 仍存在（登出即停，:118）。

### 异常点
1. **注释与代码轻微矛盾**：:77 注释称「权限变更时 watcher 会重新评估」，但 watcher 回调只在 `loaded` 翻转时调 `start()`；运行中 `allowed` 变 false 时 `start()` 因 `this.timer` 已存在而早退——**权限被中途收回后轮询/SSE 不会停**，直到 stopPolling（登出/卸载主题）。403 会持续产生。属实际缺口（低频场景），建议记录。
2. `permWatcher` 模块级单例，stopPolling 释放（:91）——多主题实例交替挂载时依赖该释放逻辑，正确但微妙。
3. `markRead` 先调 API 后改本地，API 失败会抛给调用方（无 catch）——调用方需自行处理。

## 10. web/src/stores/dialog.ts（61 行）

### 职责
系统内对话框（替代原生 prompt/alert/confirm——原生弹窗被内嵌浏览器/自动化拦截，:16 注释）+ Toast。

### 接口
- `useUiDialog`（store id 'uiDialog'）：`confirm(title, message?, opts{danger?,okText?}): Promise<boolean>`、`prompt(title, defaultValue?, okText?): Promise<string|null>`、`alert(title, message?): Promise<void>`、`ok()`/`cancel()`（由 DialogHost.vue:28 渲染并回调）。
- `useToast`（store id 'toast'）：`show(text, kind='info')`（3200ms 自动移除）、`error`/`success`。

### 「刻意的 any」
`resolver: (v: any) => void`（dialog.ts:13）——注释明确：confirm/prompt/alert 的 resolve 签名各异（boolean/string|null/void），参数逆变，写 unknown 放不进去，**唯一一处刻意保留的 any**。核实：属实，注释与代码一致，非隐藏坏味道。

### 异常点
1. `alert` 类型 `Promise<void>` 但 `ok()` 实际 resolve `true`（:38）——类型撒谎但无害（void 消费者忽略返回值）。
2. **resolver 泄漏**：`d` 未关闭时再调 confirm/prompt/alert 会直接覆盖 `this.d`，旧 Promise 永不 resolve（调用方 await 永挂）。当前 UI 单对话框模型下未触发，属潜在缺口。
3. `prompt` 空输入 resolve `''`（非 null），调用方需区分「取消(null)」与「空串」。
4. Toast id = `Date.now()+Math.random()`（数值），仅本地唯一性足够。

## 11. web/src/stores/boot.ts —— 跳过

按任务指示：boot.ts 归 fe-core 组，本报告不读不评，仅注明。消费方（grep 所见）：main.ts:6、App.vue:10、ShellHost.vue:20（`ensureBootData`/`isBootDataReady`）。

## 12. web/src/assets/wallpapers.ts（45 行）与 themes/*/wallpapers.ts 的关系

- **assets/wallpapers.ts（全局/兜底清单）**：`WallpaperDef{key,name}`；`WALLPAPERS` 6 项纯 CSS 渐变（win12/bloom/aurora/midnight/sunset/mint，无版权风险）；`wallpaperClass(key)`：空→'wp-win12'，`ext:` 前缀→'wp-ext'，否则 'wp-'+key；`wallpaperProxyUrl(u)`：http(s) 外链走同源代理 `/api/fs/wallpaper?p=<b64url(url)>&t=<token>`（CSP img-src 仅 self/data/blob，代理端 SSRF 段检查+20MB 上限，server/internal/handler/wallpaper.go——:27-31 注释）；未登录 401→回落渐变底图。同源相对路径（/vendor/…）直连不代理；`applyWallpaperEffect(key)` 设 `--wp-ext-url` CSS 变量（session.ts:4 登录/切换时调）。
- **themes/{windows,macos,deepin}/wallpapers.ts（各主题扩展清单）**：各自导出 `WALLPAPERS`（类型来自 themes/types，非 assets 的 WallpaperDef——**两个近似重复的接口定义**）。windows 10 项 = 4 张照片（ph-alpine/mist/valley/coast）+ 6 渐变；macos 9 项 = 4 照片（ph-yosemite/field/forest/starry）+ 5 渐变（sonoma…bigsur）；deepin 9 项 = 4 照片（ph-lake/sea/peak/wave）+ 5 DDE 渐变。照片类名 `.wp-ph-*` 定义于 assets/base.css:480-493，指向 `/wallpapers/<theme>/*.jpg`（Unsplash 免费授权，public/wallpapers 12 张共 5.9MB）。
- 关系总结：assets 版是**全局默认清单+外链代理逻辑**；themes 版是**主题内选择器清单**（照片+主题渐变），照片文件的 CSS 映射统一在 base.css。消费方：WallpaperCenter.vue:84、SettingsApp.vue:531、StandaloneApp.vue:73、session.ts:4 及三套主题登录/注册/锁屏/桌面/启动器组件（grep 16 处）。
- 异常点：`WallpaperDef` 在 assets/wallpapers.ts 与 themes/types 重复定义（字段相同）；`wallpaperProxyUrl` 直接读 `sessionStorage.cp_token`（与 http.ts 的 token 存储耦合，硬编码键名）。

## 13. web/public/sw.js（82 行，与 fe-core 报告行数一致）

### 缓存策略
**明确不做预缓存**（:5 注释：应用 chunk 带 hash 由 HTTP 缓存管理，SW 预缓存会造成更新后旧壳长期驻留）。fetch 拦截器只处理一种请求：`POST /share-target`（:23-28），其余全部透传。install→skipWaiting，activate→clients.claim（:20-21）。

### Share Target 处理（handleShare，:30-53）
formData 解析失败→303 重定向 `/#/desktop?share=bad`；提取 text/url 字段 + 遍历所有 File 值（name 缺省 'shared'）；全空→`?share=bad`；否则写 IndexedDB `cp_share`/`queue`（keyPath 'at'，**add()**）→303 重定向 `/#/desktop?share=<at>`。应用启动后由 usePwaShell.pwaDesktopStart→drainShareInbox 排空。

### Web Push（:55-79）
`push` 事件：JSON 载荷（服务端 VAPID 加密推送）解析失败退空对象；`showNotification(title||'CloudPan 通知', {body, tag||'cloudpan', icon/badge: '/icons/pwa/icon-192.png', data:{notify:true}})`。`notificationclick`：close 通知→matchAll 找窗口客户端，聚焦第一个并 `postMessage({type:'cp-notify-open'})`（usePwaShell.ts:31-36 监听→打开站内通知面板）；无窗口则 `openWindow('/#/desktop')`。
:81-82 注释：订阅轮换不在 SW 内 DELETE（无凭据），应用端 PUT 覆盖同端点，服务端对 410 自动清理。

### 异常点
1. **注释引用不存在的符号**：:3 说「由 useShareInbox 排入上传队列」，全仓 grep 无 `useShareInbox`——实际消费方是 `usePwaShell.ts` 的 `drainShareInbox`。注释过时。
2. `tx.objectStore(STORE).add(entry)`（:47）keyPath 'at'=Date.now()：同一毫秒两次分享会 ConstraintError（reject 后 redirect 不执行→POST 挂起）。极低概率。
3. manifest 的 share_target params 声明了 `title` 字段，但 sw.js 只取 text/url/files——**title 被丢弃**（未存入 entry）。
4. DB schema 与 pwa.ts 重复定义（见 §8）。

## 14. web/public/manifest.json（60 行）——仅补 sw.js 相关

- `share_target`：action `/share-target`，POST，multipart/form-data；params：title/text/url + **两个同名 files 参数**（:37-51）：① image/*（jpg/jpeg/png/webp/gif/heic/heif/bmp）+ video/*（mp4/webm/mov/mkv/avi）② text/plain（txt/md/csv/log）。
- `shortcuts`：仅 1 项「上传文件」→ `/#/desktop?app=explorer`。
- 其余：start_url `/#/desktop`、scope '/'、standalone、icons 192/512/maskable-512（/icons/pwa/）。
- 与 sw.js 的不一致：title 未消费（见 §13.3）；video accept 缺 `.m4v`，而 mobileBackup 的 VID 含 m4v——分享入口与备份入口的媒体清单轻微不一致。

## 15. web/public/ 顶层结构与体积

| 目录/文件 | 文件数 | 体积 | 说明 |
|---|---|---|---|
| manifest.json / sw.js | 2 | 1.3KB/3.1KB | PWA 件 |
| vendor/ | 4125 | 105.6MB | 子目录 drawio、mindmap、pdfjs、tesseract |
| webapps/ | 901 | 100.9MB | 内置应用静态件：ace、cad（含 libredwg wasm+字体库）、eml_viewer、epub、picasa、svg_editor、tui_image、_bridge/cloudpan.js |
| fonts/ | 61 | 30.5MB | |
| excalidraw-assets/ | 234 | 12.5MB | |
| wallpapers/ | 12 | 5.9MB | deepin/macos/win12 三组照片（Unsplash） |
| icons/ | 91 | 3.4MB | pwa/（icon-180/192/512、maskable-512）+ win12/ |

合计约 **259MB / 5400+ 文件**。全部经 Vite build 从 public/ 拷入 `server/internal/web/dist/`（已验证 dist 下存在 sw.js、wallpapers 等），由 `server/internal/web/web.go:13` 的 `//go:embed all:dist` 嵌入单二进制——即**整个 public 树都是 go:embed 静态资源**。

---

## 16. 组内调用关系汇总

- **crypto.ts** ← shareEncrypt.ts（属主加密）、SharePage.vue（访客解密）。
- **shareEncrypt.ts** ← Explorer.vue、Notepad.vue。
- **sha256.ts** ← workers/hash.worker.ts（文件流式哈希）、stores/transfer.ts（上传泵）。
- **clipboard.ts** ← 7 处（OfficePage/useGlobalSearch/Notepad/Explorer/ShareCenter/SettingsApp/SftpPanel）。
- **drop.ts** ← Explorer.vue、SftpPanel.vue（拖拽上传入口）。
- **mobileBackup.ts** ← SettingsApp.vue（手动）、usePwaShell.ts（自动循环）；**与 Photos.vue 无关**。
- **lunar.ts** ← WinDateBox/CalendarCard/ClockCard。
- **pwa.ts** ← main.ts（registerSW）、SettingsApp.vue（enablePush）、usePwaShell.ts（drainShareInbox/resubscribePush）；sw.js 与其共享 cp_share IDB。
- **notify.ts** ← WinTaskBar/DeepinDock/MacMenuBar（start/stopPolling + 铃铛）、CommandPalette.vue:36、usePwaShell.ts（cp-notify-open→openPanel）；依赖 appstate.isAvailable 门控。
- **dialog.ts**（useUiDialog/useToast）← 全仓最广泛：约 30 个组件（Explorer/SettingsApp/各主题/各应用）+ api/http.ts（401 提示）+ DialogHost.vue（渲染）。
- **assets/wallpapers.ts** ← session.ts、WallpaperCenter、SettingsApp、StandaloneApp、三套主题组件；themes/*/wallpapers.ts ← 各主题设置/选择器。

## 17. 疑点列表（按严重度）

1. **notify.ts 权限中途收回不停轮询**（§9.1）：watcher 只在 loaded 翻转时生效，运行中 allowed→false 不生效，与注释矛盾，会持续 403。
2. **shareEncrypt.ts MAX_FILES 死代码 + 静默截断**（§2.1）：>500 报错分支永不可达；实际行为是静默只传前 500 个。
3. **dialog.ts resolver 泄漏**（§10.2）：对话框被覆盖时旧 Promise 永挂。
4. **sw.js 注释引用不存在的 useShareInbox**（§13.1）；manifest title 字段被 sw.js 丢弃（§13.3）。
5. **cp_share IDB schema 双处定义**（pwa.ts/sw.js）漂移风险（§8.1）。
6. **E2E 无认证加密（CBC 无 MAC）**（§1.1）+ PBKDF2 主线程阻塞——设计取舍，记录。
7. mobileBackup「先记游标再上传」失败即永久跳过（§6.1，注释已承认）。
8. manifest video accept 缺 m4v 与 mobileBackup VID 不一致（§14）。
9. 两处 WallpaperDef 接口重复定义；wallpaperProxyUrl 硬编码 sessionStorage 'cp_token' 键名（§12）。
10. 无法核实项：lunar-typescript/crypto-js 精确锁定版本（镜像无 lockfile）；git 改动痕迹（镜像无 .git）。