# 14 · 前端重读报告：终端应用 + v9os webapp 桥 + workers

> 重读日期 2026-12-14 · 子代理 fe-terminal-webapp · 依据 = 本地镜像磁盘文件（未访问网络/远程；git 不在 PATH，无法查提交历史，改动痕迹仅取自文件内注释批次标记）
> 覆盖：Terminal.vue、terminal/{ConnDialog,TermPanel,SftpPanel}.vue、WebAppHost.vue、webapp/{bridge.ts,FilePickerHost.vue}、workers/{hash,sprite}.worker.ts、web/public/webapps/ 盘点

---

## 1. web/src/apps/Terminal.vue（403 行，含样式）

**职责**：「终端」应用容器——本地真实 shell（PTY/ConPTY，仅管理员）与远程 SSH 终端 + SFTP 文件面板的编排层。

**对外接口**：
- props：`{ winId: number; props: any }`（窗口系统契约）；实际消费的 props 只有 `props.mode`（'ssh' 时直接进 SSH）与 `props.connId`。
- 关闭：`window.dispatchEvent(new CustomEvent('cp-close-window', { detail: props.winId }))`（L36-38）。
- 入口登记：`stores/apps.ts:28` `{ id:'terminal', feature:'terminal', desktop:true, pinned:true }`（无 `multi` = 单实例）；`themes/registry.ts:68` `terminal: () => import('../apps/Terminal.vue')`，且在 `PRELOAD_SKIP`（L123，不预热）。
- 调用方：`Explorer.vue:2603/2702` `store.open('terminal', { policyId, path })`；`themes/windows/WinWidgets.vue:98` `open('terminal', { mode:'ssh', connId })`。

**依赖**：`stores/session`（isAdmin）、`api/modules` 的 `termApi`（platform/conns）、子组件 TermPanel/SftpPanel/ConnDialog。

**关键逻辑与数据流**：
- `isAdmin = session.user?.role === 'admin'`（L18）；mode 初值（L19）：`props.props?.mode==='ssh' || !isAdmin ? 'ssh' : 'local'`——非管理员即使被授予终端功能也强制 SSH。L16-17 注释明确安全边界：本地终端 = 项目服务器自身 shell，后端 WS 对非 admin 的 local 模式直接 403。
- `onMounted`（L51-64）：`termApi.platform()` → os/shells/shell=defaultShell；失败回退 `shells=['bash'], shell='/bin/bash'`。`loadConns(props.props?.connId)` 失败容忍（无连接也可本地模式）。
- `loadConns(select?)`（L45-49）：刷新 conns；有 select 用之，否则当前 connId 不在列表则取 `conns[0]`。
- `watch(mode)`（L67-69）：切到 SSH 且无 connId → 自动打开 ConnDialog。
- `termReady`（L75）：local 需 `!!shell`、ssh 需 `!!connId` 才挂 TermPanel。L72-74 注释：本地模式必须等 platform 给出 defaultShell 再挂面板，否则 TermPanel 会以空 shell 先发一条 WS（服务端起一次完整会话）白白占用一个终端并发槽位，且旧连接异步 onclose 可能覆盖新会话状态。
- `SftpPanel` 仅 `mode==='ssh' && connId && panelVisible` 时挂载，`:key="sftpKey"`（=connId）强制换连接时重挂。
- 状态机：connecting/ready/closed/error；ready+local 显示「本地 · <shell basename>」，ready+ssh 显示 `user@host`；closed/error 显示重连遮罩。toast 2600ms 自动消失。
- ConnDialog `@saved` → `loadConns(sel)`（新/改连接后自动选中并连接）。

**异常点**：
- ⚠ Explorer 传的 `{policyId, path}` props 被本组件完全忽略（死参数）——终端打开后不会定位到该目录（本地终端本就不需要，但参数传递有误导性）。
- `os` ref 初值 'linux' 且仅在 platform 成功后赋值；Windows 服务器上 platform 失败时 shells 回退 'bash' 与后端白名单（cmd/powershell）不符——仅回退路径的理论瑕疵。

---

## 2. web/src/apps/terminal/TermPanel.vue（192 行）

**职责**：xterm.js 真实终端面板；WebSocket 到后端 `/api/terminal/ws`，二进制帧 = PTY 原始字节双向透传。

**对外接口**：
- props：`{ mode:'local'|'ssh'; shell?: string; connId?: number|null }`。
- emits：`status('connecting'|'ready'|'closed'|'error', msg?)`、`hello({mode, os?, shell?, host?, user?})`。
- `defineExpose({ clear, focus, reconnect })`——reconnect 先置 `manualClose=true` 再关旧 ws、`term.clear()`、重连（防止旧 ws 的异步 onclose 把新会话状态覆盖成断开）。

**依赖**：`@xterm/xterm` Terminal、`@xterm/addon-fit`、`@xterm/addon-web-links`、xterm.css、`api/modules.termWsUrl`。被 Terminal.vue 依赖。

**关键逻辑与数据流**：
- `termWsUrl(mode, params)`（modules.ts:595-600）：`ws(s)://host/api/terminal/ws?mode=<local|ssh>&t=<token>[&shell=|&connId=]`——浏览器 WS 无法自定义头，令牌走 `?t=` 查询参数（项目统一约定）。
- `connect()`（L48-83）：local 且 shell 存在→带 `shell` 参数；ssh 且有 connId→带 `connId`。`binaryType='arraybuffer'`。
  - 文本帧 = JSON 控制消息：`hello` → emit status ready + hello + `fit()`；`error` → status error(msg)；`exit`/`closed` → status closed（exit 文案「进程已退出（code N）」）。
  - 二进制帧 → `term.write(new Uint8Array(data))`。
  - `onclose`：非 manualClose → status closed('连接已断开')；`onerror`：readyState>1 → status error。
- 输入：`term.onData(d => ws.send(TextEncoder.encode(d)))`——L105 注释：输入必须以二进制帧发送（服务端把文本帧当 JSON 控制消息）。
- `ResizeObserver` → `fit()` + 发 `{type:'resize', cols, rows}` JSON 帧让后端调 PTY 尺寸。
- `watch([mode, shell, connId])`（L125-132）：任一变化 → manualClose=true、关旧 ws、`term.reset()`、重连。L123-124 注释解释了 manualClose 的必要性。
- `xtermPalette()`（L30-46）：终端恒深色（背景 #16171d、前景 #d8dae3、光标=CSS 变量 `--theme-1`、固定 16 色 Tokyo-Night 风调色板）；L33 注释：浅色主题下同样是深色终端。
- `watch(() => document.documentElement.className)`（L144-146）：主题/深浅色切换时重设 `term.options.theme`。
- Terminal 配置：cursorBlink、scrollback 5000、fontFamily Consolas/Cascadia Code/Menlo/DejaVu Sans Mono/Noto Sans Mono CJK SC、fontSize 13、lineHeight 1.25、allowProposedApi。
- L161-162 注释：模板里直接写 `term?.focus()` 会因模块级 `let` 被 TS 收窄成 null 报 never，故收进 `focusTerm()` 函数。

**异常点**：
- ⚠ 主题同步只 watch `documentElement.className`——若某主题只改 CSS 变量不改 class，终端光标色不会跟进（当前三主题均切 class，属潜在而非现行 bug）。
- `ws.onerror` 里 `ws.readyState > 1` 判断依赖 onerror 触发时序， CONNECTING 阶段的失败可能漏报（但 onclose 兜底）。

---

## 3. web/src/apps/terminal/ConnDialog.vue（301 行）

**职责**：SSH 连接管理对话框——列表（测通/编辑/删除）+ 新增/编辑表单（密码或私钥认证）。Teleport 到 body，z-index 250。

**对外接口**：
- emits：`close`、`saved(conns: SshConnView[], select?: number)`、`toast(msg, type?:'ok'|'err')`。
- 被 Terminal.vue 依赖（`v-if="connOpen"`）。

**依赖**：`api/modules` 的 `termApi`（conns/connSave/connUpdate/connDelete/connTest）与类型 `SshConnInput/SshConnView`。

**关键逻辑与数据流**：
- state：`conns`、`form`（name/host/port=22/username/authType='password'/password/privateKey）、`editing`、`saving`、`testing`（正在测通的连接 id）、`testResult`（Record<id,string>）、`view`（'list'|'form'）。setup 顶层直接 `refresh()`（L24）。
- `save()`（L35-68）：前端校验 name/host/username 必填；password 模式必填密码；key 模式必填私钥（完整 PEM）。payload `{...f, port: f.port||22}`；editing → `connUpdate(id)` 否则 `connSave`；成功后 refresh → 回列表视图 → `emit('saved', conns, saved.id)`（父组件据此自动选中新连接）。
- 编辑时 `editForm` 把 password/privateKey 置空——UI 显示「留空保持不变」（L173/177），后端 ConnUpdate 对空凭证字段合并原值（见 §11），语义闭环。
- `test(c)`：`connTest(id)` → 行内显示「连通 · <latencyMs>ms · <os>」或「失败：<msg>」。
- `del(c)`：原生 `confirm()` → `connDelete` → refresh → `emit('saved', conns)`（无 select）。
- 表单提示（L181）：「凭证使用服务器密钥 AES-256 加密存储；主机密钥采用 TOFU（首次连接信任，变更即拒绝）」——与后端实现一致（§11）。

**异常点**：
- ⚠ `view` ref 在 L97 声明，但 `save()`（L61）已引用——运行时因函数调用晚于初始化而正常，声明顺序易误导阅读。
- ⚠ `del()` 用原生 `confirm()`，与项目其它处 `uiDlg.confirm` 风格不一致。
- 编辑时若切换 authType（如 password→key），旧凭证字段留空会被后端保留——密码模式下保留的旧 password 与私钥并存，以后端 validate 为准（authType 决定用哪个），无功能 bug 但数据冗余。

---

## 4. web/src/apps/terminal/SftpPanel.vue（545 行，含样式）

**职责**：SSH 连接的 SFTP 文件管理面板——浏览/面包屑、新建目录、内联重命名、删除（递归确认）、上传（文件选择 + 拖拽 + 进度条）、下载、复制路径。

**对外接口**：props `{ connId: number }`；emits `toast(msg, type?)`。被 Terminal.vue 以 `:key="connId"` 挂载。

**依赖**：`api/modules`（termApi.fsList/fsOp/fsUpload/fsDownloadUrl、SftpEntry）、`utils/drop`（collectDropFiles，拖拽/文件夹上传解析）、`utils/clipboard`（copyText，含非安全上下文 execCommand 回退）。

**关键逻辑与数据流**：
- `termApi.fsList(connId, path)` → `{ path, parent, entries: SftpEntry[] }`；`SftpEntry = {name, type:'dir'|'file', size, modTime, perm}`。
- 上传走 `termApi.fsUpload`：XHR POST `/api/terminal/fs/upload?connId=&path=&name=[&overwrite=1]&t=<token>`，`upload.onprogress` 上报百分比，带 Authorization Bearer 头；401 → clearToken + 跳登录（modules.ts:569-591）。上传队列 UI 展示 pct/state（uploading/done/error）。
- 文件夹拖拽：`collectDropFiles` 解析相对路径（`__cpRel`/`webkitRelativePath`），落对应子目录（服务端自动建父目录）；空目录显式 `fsOp mkdir`。
- 重命名/删除/建目录均走 `termApi.fsOp({connId, op:'mkdir'|'delete'|'rename'|'move', path, target?})`。
- 下载：`a.href = fsDownloadUrl(connId, p)`（`/api/terminal/fs/download?...&t=<token>`）+ `a.download`。
- 右键菜单（ctx）+ 内联重命名 input + mkdir/delete 确认对话框 + 拖拽高亮提示层。

**异常点**：未见明显 bug；`perm` 字段取自后端但 UI 未展示（信息未用，非问题）。

---

## 5. web/src/apps/WebAppHost.vue（44 行）

**职责**：v9os 移植应用的通用 iframe 宿主容器（自包含静态应用，位于 `/webapps/<code>/`）。

**对外接口**：props `{ winId: number; props: any; webapp: string }`。由 `themes/registry.ts` 的 `webappLoader(code)` 包装注册（见 §7）。

**依赖**：`api/modules.rawUrl`、`webapp/bridge.webAppSrc`。

**iframe URL 契约**（`webAppSrc`，bridge.ts:162-174）：
```
/webapps/<code>/index.html?action=open&ext=<ext小写>&name=<名>&path=<相对路径>&pid=<policyId>&url=<rawUrl>&winId=<winId>
```
- `url` = `rawUrl(policyId, path)` = `/api/fs/raw?policyId=&path=&t=<token>`（modules.ts:515-517）。
- 无文件打开时仅 `?winId=`。

**关键逻辑**：
- L8-11 注释：与 OfficeEditor 的 PDF iframe 同先例——第一方代码，同源无 sandbox。
- `primary`：`props.props` 同时有 `policyId && path` 才算有效打开文件。
- **picasa 特例（同类文件列表）**：URL 契约只装得下单文件；`hasList`（webapp==='picasa' 且 props.list 非空）时 src 不带文件参数，改在 iframe `@load` 后 postMessage `{action:'addOpenFiles', files:[...]}`（`'*'` target），每项 `{policyId, path, name, ext, url:rawUrl(...)}`，当前文件标 `default:true` 并附 `expandFiles` 全列表（picasa 侧 buildItems 支持）。list 来源：Explorer.vue:1504/1607（siblings 过滤图片扩展名）、Photos.vue:156。

**异常点**：postMessage 用 `'*'` target——同源 iframe 可接受，但 rawUrl 含 token，跨源场景（若 webapp 被反代到别域）会泄漏 token；当前部署同源，属可接受设计。

---

## 6. web/src/webapp/bridge.ts（174 行）——宿主桥核心

**职责**：父窗口侧 `$v9os` 契约面（App.vue:15 调 `installHostBridge()`），供移植的 v9os 商店 webapps 使用；应用包自带 `js/v9os-webos-compat.js` 只依赖这一个契约面。iframe 侧对应 `web/public/webapps/_bridge/cloudpan.js`（替换原 sdk.js 标签）。

**对外接口（window.$v9os）**：
- `host`: location.origin
- `file.selectFile(_winId?, title?, filter?, _writable?)` → FilePicker 结果 + **`saveData: {policyId, path, name}`**（移植应用「写回原文件」凭证，ace/svg_editor 等据此进入可编辑模式；跨盘精确）。`_winId`/`_writable` 被忽略（死参数）。
- `file.saveFile(title, name, blob)` → 选目录（folder:true）；**blob 为空/size 0 = 仅选目录返回 true**（compat 层惯用法）；否则 saveBlob 落盘 + toast。
- `file.saveFileNoSelect(target, blob, ctx?)` → target 为 CloudPan 相对路径字符串或 `{policyId,path,name}` 对象（**对象形态优先**——跨盘选择时 ctx.policyId 是「打开上下文」的盘，不一定与所选文件同盘）；pid 兜底链：t.policyId → ctx.policyId → `fsApi.policies()[0]`；无盘抛「没有可用云盘」。
- `api.webDataPost(code, 'get'|'set', {key, val})` → 用户设置 KV，key 前缀 `app.<code>.`；set 存 `JSON.stringify(val)`，get 尝试 JSON.parse（失败原样返回，null 返回 null）。
- `msg.success/error` → 轻量 DOM toast（不依赖 Vue 响应式，桥接层是纯 JS 调用点）。
- `wallpaper.canChange()` → true；`wallpaper.set(url, type)` → 校验 `^https?://`（否则 toast「无效的壁纸地址」）；`type==='video'` → toast「桌面暂不支持动态（视频）壁纸」返回 false；否则 `useSession().setWallpaper('ext:' + url)`。
- `invoke('$wins', 'closeWindow', id)` → `useWindows().close(Number(id))`；其它 entity/method 返回 false。

**文件选择队列**：`requestFilePick(opts): Promise<PickFileResult|null>` 入队 `pickQueue`（ref<Pending[]>）；L33-35 注释：**整体替换数组而非 push**——`watch(pickQueue)` 无 deep，原地 push 不触发对话框。`FilePickerHost.vue` 消费。`PickFileResult = {policyId, path, name, ext, size, url(rawUrl 带 ?t=)}`；`PickOpts = {title?, filter?(逗号分隔扩展名), folder?, initial?{policyId?, dir?}}`。

**保存通道 `saveBlob(policyId, path, blob)`**（L52-69）：
- path 规范化（`\`→`/`、去前导 `/`），拆 dir/name。
- **文本类且 <2MB** → `fsApi.writeText(policyId, norm, text)`（POST /fs/text，免分片会话）。TEXT_EXT 集合含 txt/md/json/csv/代码类/excalidraw/drawio/smm/svg 等——⚠ 其中 `'txtx'` 疑为笔误（无此标准扩展名）。
- 其余 → 标准上传泵单分片：`uploadApi.init({policyId, parent:dir, name, size, hash:sha256Hex(blob), chunkSize:max(size,1)})` → `instant===true` 直接返回（L65 注释：布尔判别式必须显式比较，TS 真值判断不收窄）→ `chunk(sessionId, 0, blob)` → `complete(sessionId)`。

**与 docs/DOCS-v9os应用移植.md 第 6 节对照**（该文档为 GBK 编码）：6.3 节所列宿主桥新增能力（selectFile 返回 saveData、saveFileNoSelect 接受 string|对象、wallpaper.set 校验 https? → setWallpaper('ext:'+url)、视频壁纸提示不支持）与代码完全一致。文档 6.2 的 CSP/壁纸代理决策在代码侧的落点：`session.setWallpaper` → `assets/wallpapers.ts` 的 `wallpaperProxyUrl()`——外部 URL 统一走同源代理 `/api/fs/wallpaper?p=<b64url(url)>&t=<token>`（顶层 CSP img-src 只有 self data blob，代理端做 SSRF 段检查 + 20MB 上限，server/internal/handler/wallpaper.go）；同源相对路径直接引用。

**异常点**：
- ⚠ **wallpaper.set 是死契约面**：iframe 侧 `_bridge/cloudpan.js` 的 `$v9os` **不转发 wallpaper**（只转发 file/api/msg/invoke + event），当前所有 webapp 都经 cloudpan.js 访问桥，故宿主 `wallpaper.set` 实际不可达——它是 birdpaper（已下线删除）的遗留。compat 层 `webos.inface.changeWallpaper` 只会报「wallpaper api not connected」。
- ⚠ TEXT_EXT 的 'txtx' 疑笔误。
- `selectFile` 忽略 `_winId`/`_writable`（v9os 契约遗留参数）。

---

## 7. web/src/webapp/FilePickerHost.vue（206 行）

**职责**：全局文件选择对话框（盘选择 + 目录导航 + 文件列表），被 `requestFilePick()` 触发；App.vue:4 全局挂载 `<FilePickerHost />`。

**对外接口**：无 props/emits；消费 `bridge.pickQueue`，resolve 其 Promise。

**依赖**：`api/modules`（fsApi.policies/fsApi.list、rawUrl、Policy/FileItem 类型）、`webapp/bridge`（pickQueue、PickFileResult、PickOpts）。

**关键逻辑**：
- `watch(pickQueue, async q => { if (cur.value) return; const next = q[0]; if (next) await start(next) }, { immediate: true })`（L171-175）——一次只处理一个请求，队列驱动。
- `start(p)`：loadPolicies（inited 守卫，`fsApi.policies()`）→ cur=p → `pid = opts.initial?.policyId || policies[0]?.id || 0` → `curDir = opts.initial?.dir || ''` → enter。
- `enter(dir)`：`fsApi.list(pid, dir)`，过滤 `.gitkeep`，目录在前按名排序。
- `shown`：folder 模式只列目录；文件模式目录始终保留（导航用），filter 只作用于文件。`canOk`：folder 恒真；文件模式需选中。
- `finish(r)`（L132-140）：从 pickQueue 过滤掉当前项后**整体替换**（触发 watch 驱动排队下一项）→ `c.resolve(r)` → cur=null。
- `ok()`：folder → `{policyId, path: curDir, name: 末段||'/', ext:'', size:0, url:''}`；文件 → `{policyId, path, name, ext 小写, size, url: rawUrl(pid, path)}`。L160-162 注释记录历史坑：旧实现误用 `/api/shared/:id/raw`（shareId 端点传 policyId 返回 {code:404} JSON，播放器/PDF 拿到 JSON 静默失败），已改 `/api/fs/raw`。
- 模板：盘 select（@change=enter('')）、面包屑、文件行（.. 上行/📂📄/单击选中/双击进入）、filterText 提示、取消/确定、errMsg。

**异常点**：
- ⚠ `saving` 状态形同虚设：`ok()` 里 `saving.value=true` 后 `finish` 是同步调用（try/catch 包同步代码），「保存中…」按钮态永不显示——残留代码。

---

## 8. web/src/workers/hash.worker.ts（45 行）

**职责**：B14 优化——SHA-256 哈希彻底移出主线程（原上传泵哈希跑 UI 线程，大文件期间虚拟滚动/窗口拖拽/动画全部卡顿）。用于**秒传比对**（配合 transfer store / uploadApi.init 的 hash 参数，百度语义 file_hashes 台账）。

**接口**：`postMessage({file: File, size: number})` 入；回 `{hash}`、`{hash, buf}`（buf 为 transferable）或 `{error}`。

**关键逻辑**：
- 常量：`READ_CHUNK = 4<<20`（4MB）、`SMALL = 16<<20`（16MB）。依赖 `utils/sha256` 的 `{Sha256, EMPTY_SHA256, sha256Hex}`（纯 JS 增量实现）。
- `size===0` → 直接回 `EMPTY_SHA256`。
- `size<=16MB`：整块 arrayBuffer → 有 `crypto.subtle`（安全上下文）走原生 digest，否则纯 JS `sha256Hex` → `postMessage({hash, buf}, [buf])`——**≤16MB 整块 buffer 以 transferable 零拷贝回传，上传分片循环直接复用，不再重读盘**（头注释 L5）。
- `>16MB`：`new Sha256()` 逐 4MB 块 `update`，峰值内存 1 个读取块 → `digest()` 回传。
- `ctx = self as unknown as {...}` 借 any 绕开 Window.postMessage 重载签名（transfer 在第 2 参，L13 注释）。

**消费方**：`stores/transfer.ts:137-152` `hashInWorker(file, size)`——`new Worker(new URL('../workers/hash.worker.ts', import.meta.url), {type:'module'})`；`hashWorkerBroken` 标志（L136）：创建失败（旧内核/沙箱 webview）降级回主线程路径。transfer.ts 另有 localStorage 哈希缓存（HASH_CACHE_KEY，fingerprint，>200 条裁到 100）。

**异常点**：无。设计干净；`file` 经 structured clone 可 transfer（File 对象本身可结构化克隆，零拷贝由浏览器保证）。

---

## 9. web/src/workers/sprite.worker.ts（37 行）

**职责**：B7 优化——**视频 sprite 拼图**（预览边车：视频悬停缩略图网格）移出主线程。注意：不是图片缩略图雪碧图。主线程只负责 `<video>` seek 取帧（`createImageBitmap` 可跨线程 transfer），worker 内 OffscreenCanvas 完成网格拼图 + PNG 编码（解码/编码都不占 UI 线程）。

**接口**：入 `{frames: ImageBitmap[], cols, cellW, cellH}`；回 `{blob, rows}` 或 `{error}`。

**关键逻辑**：`rows = ceil(frames.length/cols)`；黑底填充；每帧 contain 适配 + 居中（`s = min(cellW/w, cellH/h)`，`>>1` 居中偏移，不同长宽比视频拼进同一网格不变形）；`f.close()` 逐帧释放 ImageBitmap；`convertToBlob({type:'image/png'})` → postMessage——L32 注释：**Blob 可克隆但不可 transfer（Chromium），直接克隆回传（几百 KB）**。

**消费方**：`utils/mediaPrep.ts:114-128` `composeSprite(frames)`——`postMessage({frames, cols:SPRITE_COLS, cellW:SPRITE_CELL_W, cellH:SPRITE_CELL_H}, frames)`（frames 作 transferable）；上游视频采样 <6 帧返回 null；meta `{kind:'video', n, cols, w, h, length}`；产物经 `previewUpload` POST `/fs/preview`（FormData：policyId/path/meta/sprite），读取走 `pvUrl(policyId, path, 'png')`（modules.ts:522-534，B7 媒体预览边车；不存在 404 由调用方降级）。同文件还有音频波形 `makeWavePeaks`（decodeAudioData + 桶峰值，主线程）。

**异常点**：无。

---

## 10. web/public/webapps/ 盘点

**目录**（11 个）：`ace`、`cad`、`eml_viewer`、`epub`、`music`、`pdfjs`、`photopea`、`picasa`、`svg_editor`、`tui_image`、`_bridge`。

顶层结构：
| 目录 | 顶层内容 |
|---|---|
| ace | js, lib, src-min, index.html, index.json, init.js, logo.png, md-senior.html |
| cad | assets, cad-data, index.html |
| eml_viewer | static, index.html, index.json, logo.png |
| epub | epub, js, index.html, index.json, logo.png |
| music | HeoMusic, imgs, js, index.html, index.json, logo.png |
| pdfjs | images, js, locale, index.html, index.json, logo.png, viewer.css, viewer.js |
| photopea | js, photopea, index.html, index.json, logo.png |
| picasa | static, index.html, index.json, logo.png, package.json |
| svg_editor | static, index.html, index.json, logo.png, package.json |
| tui_image | static, index.html, index.json, logo.png, package.json |
| _bridge | cloudpan.js（3076B，唯一共享桥副本） |

- ⚠ 各应用目录内**没有**独立 `_bridge/`——桥是 `_bridge/cloudpan.js` 单一共享副本，各 index.html 直接引 `/webapps/_bridge/cloudpan.js`。
- `birdpaper` 目录已不存在（`stores/apps.ts:49-50` 注释：与壁纸中心功能重复且依赖第三方公开 API，已下线）；但 `docs/DOCS-v9os应用移植.md` 第 6.1 节仍记载 birdpaper——**文档滞后于代码**。
- `index.json` + `logo.png` 为 v9os 商店清单元数据残留（cad 除外）。

**_bridge/cloudpan.js（iframe 侧桥，61 行）**：
- IIFE：`window.__winId = q.get('winId')`；`code` 从 pathname `/webapps/([^/]+)` 提取；`window.__cpFile` =（action=open 且有 path 时）`{policyId, path, name, ext, url}`（saveFileNoSelect 回传用）。
- 事件总线 `bus`（on/emit/off，emit 逐回调 try/catch）。
- `parent = try window.parent.$v9os catch`（顶层直开无宿主）。
- `window.$v9os = { host, event, file:{selectFile, saveFile, saveFileNoSelect}, api:{webDataPost}, msg:{success,error}, invoke }`——file/api/invoke 全部转发 parent（parent 缺失时 reject `Error('CloudPan 宿主桥未就绪')`）；`saveFileNoSelect(path, blob)` 固定附 `window.__cpFile` 作 ctx。**不转发 wallpaper**（§6 疑点②的根因）。
- **fileOpenEdit 握手**（L54-60）：`__cpFile` 存在时，注册 `on('initFileOpenEdit', → emit('fileOpenEdit', {target:code, data:__cpFile}))` 并 `setTimeout(emit, 0)` 立即应答——pdfjs/picasa/tui_image 等以 ?action=open 启动时先 emit('initFileOpenEdit') 再等宿主回文件信息；文件信息已在 URL 里，直接应答。

**compat 层 `js/v9os-webos-compat.js`**（5391B，ace/epub/music/pdfjs/photopea 五份相同副本）：把 `window.webos.*` 映射到 `$v9os`；`api() = window.$v9os || parent.$v9os || null`；getData/setData 走 webDataPost（fallback localStorage）；`selectFileExt(filter, cb)`：filter==='folder' 走 saveFile 选目录回调 `[]`；`uploadSmallFile(param)` → `saveFileNoSelect(param.saveData || param.fileData.saveData, blob)` 否则 saveFile；`webos.fileSystem.zl/zlByName/videoUrl/getDriveType/fileIconCalc/listFileByPath` 均为透传/空 stub。⚠ `base()` 引用 v9os 遗留路径 `/api/webplugin/<code>/`——CloudPan 语境死代码。

**各应用 index.html 桥接 script 方式**（实测 Select-String）：
| 应用 | 桥接 script | 备注 |
|---|---|---|
| ace | cloudpan.js + v9os-webos-compat.js | L4-5 注释：原 `sdk.js?naive=true`（core SDK+Vue3+NaiveUI UMD）改为 CloudPan 桥 + 本地 lib（v9os assets/expand 的 UMD 构建） |
| cad | 仅 cloudpan.js | 无 compat |
| eml_viewer | 仅 cloudpan.js | L7-8 注释：原 `sdk.js?jquery=true`；L36 内联 `const sdk = () => window.$v9os \|\| parent.$v9os \|\| null` |
| epub | cloudpan.js + compat | |
| music | cloudpan.js + compat | |
| pdfjs | cloudpan.js + compat | L38 注释：原 v9os 头部脚本用 location.href 重定向丢掉 winId，故移除 |
| photopea | cloudpan.js + compat | |
| picasa | 仅 cloudpan.js | L12 注释：缩略图懒加载 inScreen() 是 v9os 第三方 jQuery 插件，CloudPan 未引入；L79 sdk 内联 |
| svg_editor | 仅 cloudpan.js | L51-53 `waitV9os` 30ms 轮询 `window.$v9os && $v9os.event && $v9os.event.on` |
| tui_image | 仅 cloudpan.js | L28-44：action=open 时 `$v9os.event.on('fileOpenEdit', …)` + `emit('initFileOpenEdit', {type, confirm:true})` |

**photopea 两级桥（嵌套 iframe）**：
- `js/init.js`（64 行，photopea 原 loader）：`smartInitHook`（L52-63）——`config.versionUrl=''`、`plugins.photopea=[]`；`webos = try parent.webos catch`；无则 push `rootPath+'/common/sdk/plugins.sdk.js'`，有则 `window.webos = parent.webos`；再 push `rootPath+'/js/index-init.js'`。
- `js/index-init.js`（38 行）：`sdk() = window.$v9os || parent.$v9os || null`；`ensureFrame` 创建嵌套 `<iframe id="photopea-div" src="./photopea/index.html">`；`openFile(file)`：`fetch(file.url)` → arrayBuffer → `postMessage({action:'open', buffer, file}, '*')` 到嵌套帧（未 ready 先入 queue，收 `iframeInit` 后冲刷）；message 监听 `saveFile`：同名（小写比较）且有 `file.saveData` → `saveFileNoSelect(file.saveData, blob)` 覆盖原文件，否则 `saveFile('请选择保存目录', name, blob)`；`parseInitial` 从 URL 参数取 ext/name/size/url/saveData(JSON)；action=open 且无 url 时 `wait(__winId)` 后走 fileOpenEdit 握手。
- 两级桥链路：嵌套 photopea 编辑器 iframe ↔ 外层 webapp 文档（cloudpan.js `$v9os` + compat `webos`）↔ 顶层窗口（bridge.ts `$v9os`）。对应文档 6.1「tui_image podApi.fileSave 两级桥接存回云盘」同款模式。

**注册映射**（registry.ts:87-99 `webappLoader`）：musicplayer→music、picasa→picasa、pdfreader→pdfjs、imageeditor→tui_image、epubreader→epub、codeeditor→ace、svgeditor→svg_editor、emlviewer→eml_viewer、photopea→photopea、cadviewer→cad。`webappLoader`（L46-59）异步导入 WebAppHost.vue 后**直接返回组件本体**——L50-52 注释：defineAsyncComponent 只解包真 ESM 模块的 default，普通 `{default: comp}` 对象会被当成组件选项静默渲染空窗口。注释记录批次：批次 0 music/picasa；批次 1 pdfjs 替换旧 PDF 阅读器、tui_image 替换旧图片编辑器（旧 Vue 组件保留作回退参照不再注册）；批次 2 epub/ace/svg/EML；批次 3 photopea。

---

## 11. 后端 API 对应（server/internal/handler/）

**路由**（router.go:259-272，全部挂 `middleware.AppGate("terminal")`；L259 注释：默认仅管理员可用，默认用户组 AppPerms 禁用 terminal）：
`GET /api/terminal/ws`、`GET /platform`、`POST/GET /conns`、`PUT/DELETE /conns/:id`、`POST /conns/:id/test`、`GET /fs/list`、`POST /fs/op`、`GET /fs/download`、`POST /fs/upload`。

**terminal.go（524 行）**：
- `localShell` 抽象 `{read, write, resize, kill, wait, close}`——Unix creack/pty（openpty+setsid）完整 PTY；Windows ConPTY（CreatePseudoConsole），伪控制台失效自动回退普通管道（shell 自行回显整行）；实现在 terminal_unix.go（917B）/ terminal_windows.go（7553B）。
- 并发限额：`maxLocalPerUser=4`、`maxSSHPerUser=8`、`maxTermTotal=32`（L48-52）；`termAcquire/termRelease` 槽位 map `"local:uid"/"ssh:uid"`，超限 WS 回 **429**，DENY 日志区分全局限额/用户限额（L60-61 注释：429 对用户可见但对运维不透明）。
- `wsMsg`（L96-107）：`{type, mode?, os?, shell?, host?, user?, cols?, rows?, msg?, code?}`——文本帧 JSON 控制（hello/error/exit/closed/resize），**二进制帧 = PTY 原始字节透传**（L44-46 注释）。
- `termUpgrader.CheckOrigin`：空 Origin 放行（脚本/测试），否则要求 `u.Host == r.Host`。
- `WebSocket`（L154-222）：mode 必须 local|ssh 否则 400；**安全边界（L161-167）**：`mode==local && user.Role!='admin'` → 403「本地终端仅管理员可用」——注释：本地终端 = 项目服务器自身的 shell，普通用户/访客即使被授予终端功能权限也只能用 SSH 连自己的服务器，绝不允许拿到运行本项目的主机 shell。读限 1MB；单写者 `wmu` 锁串行化（输出 goroutine/心跳/控制消息共用）；心跳 30s ping、90s 无 pong 判死。
- `Platform`（L123-151）：Windows → `{os:'windows', shells:['cmd','powershell'], defaultShell:'cmd'}`；Unix 候选 `/bin/bash /bin/sh /usr/bin/zsh /usr/bin/fish` 逐个 os.Stat，空则 `['/bin/sh']`；default = `$SHELL` 若在清单否则 list[0]。
- `runLocal`（L242+）：shell 参数必须在 `localShells()` 白名单（不允许用户传任意可执行文件），否则 error 帧；`middleware.Audit(c, "terminal", "local "+shell)`；hello `{Mode:'local', OS, Shell}`。
- SSH 拨号 `sshDial`（L449-512）：主机名先 DNS 解析**逐 IP** 过 `sshHostBlocked`（拒绝链路本地/云元数据 169.254.169.254/本网络/组播保留段/IPv6 环回与链路本地——L425-434 注释：SSH 本就要连内网服务器，故内网公网均放行）；password → `ssh.Password`；key → `ssh.ParsePrivateKey`（失败「私钥解析失败，请检查 PEM 内容」）；**HostKeyCallback TOFU**：`cc.HostKey` 空 → 首次信任并 `encodePublicKey` 存储；不匹配 → 「服务器主机密钥已变更（TOFU 拒绝）：删除该连接后重新添加」。`stringEqual`（L514-524）手写比较（长度早退，⚠ 非常数时间，轻微）。

**sshfs.go（851 行）**：
- `NewTerminalHandler(secret []byte)` 记 `termSecret`（AES-GCM 加密密钥 = 服务器 secret.key，L34-40）。
- `sshConnsKey = "ssh_conns"`——连接配置整列表存 **UserSetting KV，整值 AES-256-GCM 加密**（L109 注释）。
- `sshConnCfg{ID, Name, Host, Port, Username, AuthType, Password, PrivateKey, HostKey(base64 公钥)}`（L47-57 注释：此结构体永不直接序列化进 API 响应，响应用 sshConnView，故 json 标签可保留、凭证不会泄漏）。
- `encryptBlob/decryptBlob`（L72-107）：`aes.NewCipher(termSecret)` + `cipher.NewGCM`，随机 nonce 前置拼接后 base64。
- `loadSSHConns`（L111-125）：UserSetting 查询（`user_id = ? AND key = ?`）解密；未配置过 → 空数组；解密失败「连接配置解密失败」。`saveSSHConns`（L127-146）：存在性检查必须带 user_id（L136 注释）。
- `ConnList`（L225+）：`connView` 只出 `{id, name, host, port, username, authType}`——**列表不含任何凭证**。
- `ConnSave`（L240-275）：`in.ID=0` 防伪造、`HostKey` 清空；`validateConnIn`（L190-222）：name≤64 必填、host≤255、port≤0||>65535→22、username≤128、password 模式密码必填、key 模式私钥必填且 `ssh.ParsePrivateKey` 校验（「私钥解析失败，请粘贴完整 PEM（含 BEGIN/END 行）」）；**上限 32 连接**（「最多保存 32 个连接」）；ID=max+1；Audit `terminal_conn` save。
- `ConnUpdate`（L278-335）：**留空字段合并原值**（Name/Host/Username/AuthType/Password/PrivateKey/HostKey 空 → 保持旧值，L295 注释「合并：留空的凭证保持原值」——与前端「留空保持不变」语义闭环）；`sshPoolEvict(uid, oldID)` 踢连接池；Audit update。
- `ConnDelete`（L338-364）：过滤 + saveSSHConns + sshPoolEvict + Audit delete。
- `ConnTest`（L367+）：拨号 + SFTP 子系统，TOFU 主机密钥回写 `_=updateSSHConn`。
- SFTP：`withSFTP`（L540）公共封装（每次操作独立拨号）；`FSList`（L584）/`FSOps`（L653，mkdir|delete|rename|move）/`FSDownload`（L718）/`FSUpload`（L775）。

**webapp 相关后端**：`/api/fs/raw`（rawUrl，?t= token）、`/fs/text`（writeText）、`/upload/init|chunk|complete`（上传泵）、`/settings`（webDataPost KV）、`/api/fs/wallpaper`（壁纸同源代理，wallpaper.go）、`/api/fs/preview`（媒体预览边车）。

---

## 12. 组内调用关系

```
App.vue ─ installHostBridge()（bridge.ts，window.$v9os）
       └─ <FilePickerHost/>（消费 pickQueue ← requestFilePick）
Explorer.vue / Photos.vue / WinWidgets.vue / 桌面图标
       └─ windows.open(appId, props) → registry.appComponent(appId)
            ├─ terminal → Terminal.vue ─ TermPanel.vue（WS /api/terminal/ws）
            │                        ├─ SftpPanel.vue（termApi.fs*）
            │                        └─ ConnDialog.vue（termApi.conns*）
            └─ musicplayer/picasa/pdfreader/imageeditor/epubreader/codeeditor/
               svgeditor/emlviewer/photopea/cadviewer
               → webappLoader(code) → WebAppHost.vue（iframe /webapps/<code>/index.html）
                    ├─ webAppSrc URL 契约（?action=open&…&url=<rawUrl>&winId=）
                    ├─ iframe 内 _bridge/cloudpan.js → parent.$v9os（bridge.ts）
                    │    └─ compat 层 v9os-webos-compat.js（webos.* → $v9os）
                    │    └─ fileOpenEdit 握手（URL 文件上下文直接应答）
                    └─ picasa：@load 后 postMessage addOpenFiles（同类列表）
transfer.ts ─ hashInWorker → workers/hash.worker.ts（秒传 SHA-256）
mediaPrep.ts ─ composeSprite → workers/sprite.worker.ts（视频 sprite 拼图）
```

---

## 13. 改动痕迹（无 git，取文件内注释证据）

- hash.worker.ts 头注释「B14：SHA-256 哈希彻底移出主线程」；sprite.worker.ts「B7：视频 sprite 拼图移出主线程」；modules.ts pvUrl 段「B7 媒体预览边车」。
- registry.ts/apps.ts 注释：webapp 移植批次 0（music/picasa）→ 批次 1（pdfjs/tui_image）→ 批次 2（epub/ace/svg/EML）→ 批次 3（photopea）；「birdpaper 已下线」「imageviewer 已下线：图片打开统一走 picasa」「ImageViewer.vue 保留作回退参照」。
- FilePickerHost.vue L160-162 注释记录一次已修复的 bug（误用 /api/shared/:id/raw）。
- Terminal.vue L72-74 注释记录 termReady 门控的动机（避免空 shell 占槽位）。
- DOCS-v9os应用移植.md 第 6 节标注「2026-09-19 完成」。

---

## 14. 疑点列表（汇总）

1. **bridge.ts `wallpaper.set` 为死契约面**：cloudpan.js 不转发 wallpaper，birdpaper 下线后无任何 webapp 可达（建议：删除或补转发）。
2. **bridge.ts TEXT_EXT 含 `'txtx'`**：疑笔误（无此标准扩展名）。
3. **FilePickerHost.vue `saving` 残留**：finish 同步调用，「保存中…」永不显示。
4. **ConnDialog.vue**：`view` ref 声明（L97）晚于使用（L61）；`del()` 用原生 `confirm()` 未用 uiDlg。
5. **Explorer.vue 传 terminal `{policyId, path}` props 被忽略**（死参数，误导性）。
6. **compat 层 `base()` 的 `/api/webplugin/<code>/`**：v9os 遗留死代码路径。
7. **TermPanel 主题同步只 watch className**：只改 CSS 变量的主题不触发光标色更新（潜在）。
8. **docs/DOCS-v9os应用移植.md 第 6.1 节仍列 birdpaper**：目录已删，文档滞后。
9. **terminal.go `stringEqual` 非常数时间**（长度早退）：主机密钥比较，轻微。
10. **WebAppHost postMessage `'*'`**：rawUrl 含 token，当前同源部署可接受，跨源反代场景会泄漏。
11. 未发现 TODO/FIXME（terminal 目录与 webapp 目录 grep 无命中）。
12. ConnDialog 编辑时切换 authType 会保留旧凭证字段（后端按 authType 取用，无功能 bug，数据冗余）。

—— 报告完 ——