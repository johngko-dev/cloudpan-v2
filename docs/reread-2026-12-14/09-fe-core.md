# 09 · 前端核心重读报告（入口 / 路由 / API 层 / 核心 store）

> 重读日期：2026-12-14。依据：本地镜像 `C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r` 磁盘文件（生产服务器镜像），未访问网络/远程。行数以 read 工具为准。
> 覆盖范围：构建配置、入口/路由、API 层（http/modules）、AppIcon、9 个核心 store（+spec）、3 个 utils、assets CSS、PWA 件（manifest/sw）。transfer.ts、windows.ts、dialog.ts、notify.ts 不在本组（他人负责），仅在涉及处提及。

---

## 一、构建与配置

### 1. `web/package.json`（58 行）
- **职责**：前端工程清单 `cloudpan-web@1.0.0`，`"type": "module"`，private。
- **scripts**：`dev`=vite、`build`=vite build、`preview`、`typecheck`=vue-tsc --noEmit、`typecheck:strict`=vue-tsc -p tsconfig.strict.json、`test`=vitest run、`lint`=eslint src。
- **dependencies（22 项）**：vue ^3.5.13、vue-router ^4.5.0、pinia ^2.3.0、axios ^1.7.9；重型应用依赖：@excalidraw/excalidraw ^0.18.1、@xterm/xterm ^6.0.0（+addon-fit/addon-web-links ^0.11/^0.12）、artplayer ^5.4.0、aplayer ^1.10.1、docx-preview ^0.4.0、pptx-preview ^1.0.7、xlsx ^0.18.5、tesseract.js ^7.0.0、react ^18.3.1 + react-dom（excalidraw 的 peer）、marked ^18.0.12、dompurify ^3.4.15、crypto-js ^4.2.0（+@types）、lunar-typescript ^1.8.6、qrcode ^1.5.4、exifr ^7.1.3。
- **devDependencies**：vite ^6.0.5、vitest ^5.0.2、vue-tsc ^3.3.11、typescript ~5.6.3、eslint ^10.11.0 + eslint-plugin-vue ^10.11.1 + @typescript-eslint ^8.70.1、@vue/test-utils ^2.5.1、@vitejs/plugin-vue ^5.2.1、@types/react(-dom) ^18.3.x。
- **allowScripts**：esbuild@0.25.12、vue-demi@0.14.10 = true（pnpm 构建脚本白名单）。
- **疑点**：`@types/crypto-js` 放在 dependencies（应在 devDependencies）；`aplayer ^1.10.1` 是老库（媒体播放器实际用 artplayer？aplayer 仍在依赖里，可能供 musicplayer webapp 用——需他人组确认）。无 engines 字段。

### 2. `web/vite.config.ts`（30 行）
- **职责**：构建配置。dev 端口 5173，proxy `/api` 与 `/dav` → `http://localhost:18322`（changeOrigin）。
- **build**：`chunkSizeWarningLimit: 1500`；`manualChunks` 按第三方库拆包：`react`、`xlsx`、`excalidraw`、`players`(artplayer+aplayer)、`xterm`(xterm+两 addon)、`officepreview`(docx-preview+pptx-preview)。注释明确动机：单库改动只失效对应 chunk，避免改一个应用打掉整包 vendor 缓存。
- **未设置 outDir**：默认产出 `web/dist`，由 build.sh 拷入 `server/internal/web/dist` 再 go:embed（与 AGENTS.md §2 一致）。**无 vite-plugin-pwa**——PWA 全靠 public/ 静态件（见下）。
- **被依赖**：build.sh / npm scripts；不被源码 import。

### 3. tsconfig 三件套 + vitest 配置
- **`web/tsconfig.json`**（20 行）：target ES2021、module ESNext、moduleResolution bundler、jsx preserve、`strict: false`、noUnusedLocals/Parameters false；include `src/**/*.ts` + `src/**/*.vue`。
- **`web/tsconfig.strict.json`**（11 行）：extends 基础配置，`strict: true` + noImplicitAny + noUnusedLocals/Parameters，types 仅 `vite/client`；**include 白名单**：`src/api/**`、`src/stores/**`、`src/apps/explorer/**`、`src/apps/admin/**`、`src/test/**`。→ 渐进严格化策略：核心层已 strict，其余未达标。`typecheck:strict` 只查这些目录。
- **`web/vitest.config.ts`**（12 行）：独立于 vite.config（注释：测试配置不污染生产构建，build.sh 只走 vite build）；environment **'node'**（非 jsdom），setupFiles `src/test/setup.ts`，include `src/**/*.spec.ts`。
- 存在的 tsconfig*：**只有** tsconfig.json 与 tsconfig.strict.json 两个。

### 4. `web/index.html`（23 行）
- lang=zh-CN；viewport `viewport-fit=cover`；meta description「自托管网盘与 Web 云桌面」。
- **PWA 头**：`<link rel="manifest" href="/manifest.json">`、icon-192.png、apple-touch-icon-180.png、theme-color `#2473DC`、mobile-web-app-capable、apple-mobile-web-app-capable/title=CloudPan、status-bar-style=black-translucent。注释：图标由 `scripts/gen-pwa-icons.mjs` 从 `icons/win12/logo.svg` 生成。
- body：`<div id="app">` + `<script type="module" src="/src/main.ts">`。无 CSP meta（CSP 由后端动态下发）。

### 5. `web/.env*`
- **不存在**（glob 无结果）。所有环境差异走后端 env.local / 运行时 `/api/site/public`。

### 6. `web/public/manifest.json`（60 行）
- name「CloudPan 云盘」、short_name CloudPan、`start_url: "/#/desktop"`、scope `/`、display standalone、orientation any、background `#1f2430`、theme `#2473DC`。
- icons：192、512、maskable-512（均 /icons/pwa/*.png）。
- **share_target**：`POST /share-target`，multipart/form-data，params title/text/url + files 两组（图/视频组 accept jpg,jpeg,png,webp,gif,heic,heif,bmp,mp4,webm,mov,mkv,avi；文本组 txt,md,csv,log）。
- **shortcuts**：「上传文件」→ `/#/desktop?app=explorer`。
- 与 sw.js 的 handleShare、utils/pwa.ts drainShareInbox 构成 B9 移动端分享闭环。

### 7. `web/public/sw.js`（82 行）——⚠️ 核实结论：**存在**
- **TEST-REPORT.md 说法已过时**：`docs/test-evidence/TEST-REPORT.md` L1084 写「**不加 service worker**：数据全在线、离线价值低…」，L1106 又把 service worker/离线列入「明确不做」。但 sw.js 实际存在且被 main.ts → `registerSW()`（utils/pwa.ts）注册（`navigator.serviceWorker.register('/sw.js', { scope: '/' })`，仅安全上下文/localhost）。sw.js 头注释自述属「B9 移动端闭环」波次，晚于 TEST-REPORT 的 B 系列结论——**文档滞后，代码为准：SW 已加入**。
- **职责**（明确不做预缓存，注释解释：应用 chunk 带 hash 由 HTTP 缓存管理，SW 预缓存会造成更新后旧壳长期驻留）：
  1. **Share Target**：fetch 拦截器只处理 `POST /share-target`；`handleShare` 解析 formData → 条目 `{at: Date.now(), files:[{name,type,blob}], text, url}` 写入 IndexedDB `cp_share`/`queue`（keyPath 'at'）→ 303 重定向 `/#/desktop?share=<at>`（空内容 → `?share=bad`）。
  2. **Web Push**：`push` 事件解析 JSON 载荷（失败退空对象）→ `showNotification(title, {body, tag, icon/badge: /icons/pwa/icon-192.png, data:{notify:true}})`；`notificationclick` → close 通知 → 聚焦已有窗口并 `postMessage({type:'cp-notify-open'})`，无窗口则 `openWindow('/#/desktop')`。
  3. install=skipWaiting、activate=clients.claim。
- 尾注释：`pushsubscriptionchange` 不做 DELETE（SW 内无登录凭据）；应用端 PUT 覆盖同端点，服务端对 410 自动清理失效订阅。
- **疑点**：`?share=bad` / `?share=<at>` 查询参数由 drainShareInbox（pwa.ts）消费，SW 只投递、不处理业务——设计自洽。

---

## 二、入口 / 路由 / 类型 / 测试基座

### 8. `web/src/main.ts`（35 行）
- **职责**：应用引导。顺序：createApp(App) → pinia → `session.initTheme()`（防主题闪烁）→ `session.loadSite()`（异步拉站点信息套管理员主题）→ `viewport.bindMedia()`（首渲染前定移动态，防布局闪变）→ **有令牌才** `ensureBootData()` + `viewport.loadPref()`（无令牌首访零请求，避免 /apps、/settings 打出无意义 401）→ `app.use(router)` → mount → `registerSW()`。
- **CSS 引入顺序（关键约定）**：`base.css` → `themes/registry`（静态加载三主题 CSS）→ `mobile.css`。注释明确：mobile.css 必须排最后，`[data-mobile]` 作用域规则才能覆盖主题默认值。
- **依赖**：App.vue、router、stores/session、stores/boot、stores/viewport、api/http(getToken)、utils/pwa、assets 两 css、themes/registry。
- 注释说明 ensureBootData 与 ShellHost 桌面就绪门 / App.vue 身份 watcher **共享去重 promise**，整次刷新只打一组请求。

### 9. `web/src/App.vue`（26 行）
- **模板**：`<router-view />` + `<FilePickerHost />`（v9os 商店 webapp 的选/存文件对话框宿主，由 `webapp/bridge.ts` 的 pickQueue 驱动）。
- **script**：`installHostBridge()` 安装 `window.$v9os` 宿主桥（供 /webapps/* 静态应用经同源 iframe 调用）；`watch(() => session.user ? id:role : '')` → 身份确定/切换后调 `ensureBootData()` 补拉功能清单（注释：启动时 load() 发生在登录前无令牌 401；/apps 的 allowed 与用户相关，身份确定后必须重拉，否则被禁用功能的入口不会隐藏；ensureBootData 按 loadedFor 身份戳幂等/跨身份重拉，不再裸调 apps.load()）。
- **被依赖**：router 渲染目标；无导出。

### 10. `web/src/router/index.ts`（32 行）——hash 路由全清单
- `createWebHashHistory()`。**路由表**：
  | path | 组件 | 备注 |
  |---|---|---|
  | `/` | redirect → `/boot` | |
  | `/boot` | ShellHost `props:{screen:'Boot'}` | 同步导入 |
  | `/login` | ShellHost `screen:'Login'` | 同步 |
  | `/register` | ShellHost `screen:'Register'` | 同步 |
  | `/desktop` | ShellHost `screen:'Desktop'` | 同步 |
  | `/s/:token` | lazy `shell/SharePage.vue` | 匿名可访问 |
  | `/office` | lazy `shell/OfficePage.vue` | 登录态整页 Office（Cloudreve 模式） |
  | `/s/:token/office` | lazy `shell/OfficePage.vue` | 公开分享 Office，匿名 |
  | `/app/:app` | lazy `shell/StandaloneApp.vue` | 独立应用全屏模式，匿名（未登录先走极简登录） |
  | `/:pathMatch(.*)*` | redirect → `/boot` | 兜底 |
- **守卫**：`NEED_AUTH = ['/desktop', '/office']`；`beforeEach`：命中且 `!getToken()` → `{path:'/login'}`。注释：原先无守卫，手改 hash 到 #/desktop 会先渲染外壳再被桌面踢回（闪一下）；/s/:token、/s/:token/office、/app/:app 允许匿名不拦截。
- **疑点/观察**：`/office` 在 NEED_AUTH 内但注释称「分享 Office /s/:token/office 匿名」——两者不矛盾（不同 path）。守卫只看 path 精确匹配，`/desktop?app=explorer`（manifest shortcut 用）query 不影响 `to.path`，正常放行。ShellHost 四屏同步导入（外壳必须即点即用），其余懒加载。
- **依赖**：vue-router、shell/ShellHost.vue、api/http(getToken)。被 main.ts、http.ts（401 时改 `location.hash`）间接依赖。

### 11. `web/src/shims.d.ts`（5 行）
- 仅类型声明：`declare module '*.css' / '*.scss' / '*.less'`（Vite 支持直接 import CSS，TS 需声明）。注释注明仅类型层面生效。

### 12. `web/src/test/setup.ts`（30 行）
- **注意：任务清单写 `web/test/setup.ts`，实际路径是 `web/src/test/setup.ts`**（vitest.config.ts setupFiles 所指；`web/test/` 目录不存在）。
- 内容：Node 环境兜底——`MemoryStorage` 类（Map 实现）赋给 `globalThis.sessionStorage`；`globalThis.location = { hash: '' }`；`globalThis.window = globalThis`（store/组件普遍用 window.setInterval 等）。
- **疑点**：location 只有 hash 属性，无 protocol/host——pwa.ts 的 `swSupported()` 若被单测触到会因 `location.hostname` undefined 而抛错（目前 spec 未触及，属潜在坑）。

---

## 三、API 层

### 13. `web/src/api/http.ts`（129 行）
- **axios 实例**：`export const http = axios.create({ baseURL: '/api', timeout: 60000 })`。
- **双 token（sessionStorage）**：键 `cp_token` / `cp_refresh`。导出 `getToken()`、`getRefreshToken()`、`setToken(t, rt?)`（rt 传 undefined 时不动 refresh 键）、`clearToken()`（两键都删）。注释：sessionStorage 按标签页隔离；localStorage 同源共享会让多标签页登录互顶（如游客登录顶掉其他标签会话）。
- **信封**：`interface Envelope<T> { code; msg?; data? }` 对应 Go 侧 dto.R，code===0 成功。
- **请求拦截器**：有 token 则加 `Authorization: Bearer <t>`。
- **响应拦截器（成功分支）**：`resp => resp.data`——**全应用拿到的是信封而非 AxiosResponse**，类型上用 `requestEnvelope()` 集中断言一次（注释解释 axios 类型表达不了这种解包）。
- **401 单飞 refresh**（核心逻辑，L75-111）：
  - `doRefresh()`：模块级 `refreshPromise` 单飞。`axios.post('/api/auth/refresh', { refreshToken }, { timeout: 15000 })`（**裸 axios，不走 http 实例**，避免递归）。三态语义：返回 string=新令牌（code===0 且 data.token，setToken 落库）；返回 null=服务端明确否定（业务码非 0，或 HTTP 401/403）→ 应登出；**抛出**=暂时性故障（网络/超时/5xx）→ 不能据此登出。finally 清 refreshPromise。
  - 错误分支：401 且 `cfg._retried` 未置位 → 置位；仅当 `getRefreshToken()` 存在且当前不在 `#/login` 才尝试刷新。刷新成功 → 用新 Bearer 头 `http.request(cfg)` 重试一次；`transient`（doRefresh 抛出）→ 直接 reject 保留凭证（弱网不误登出）；null → 落到末尾 `clearToken()` + `location.hash = '#/login'`（非 #/login 时）。
  - **428**：A3 强制两步验证——用后端信封 msg（缺省「本站已强制两步验证，请先绑定」）改写 axios message，并 `useToast().error(msg)` 弹一次（try/catch 兜 pinia 未就绪的极早期请求）。
- **导出**：`api<T>(method, url, data?, cfg?)`——code!==0 抛 `Error(msg||'请求失败')`，否则返回 data；快捷 `get/post/put/del`。
- **与上传相关的约定（transfer.ts 他人负责，此处记录接口面）**：分片上传走 `uploadApi`（modules.ts）：chunk 请求 `timeout: 0`（大分片慢网可超 60s 全局超时）、complete `timeout: 180000`（服务端异步合并、远端 DB 慢时跃迁链路可超 60s）、init 返回三态 UploadInit（instant/skipped/session）。`termApi.fsUpload` 用**裸 XHR**（进度上报 + `?t=` 令牌 + 自带 401 处理：clearToken + 跳 #/login，不走拦截器）。资源 URL 一律 `?t=`（见 modules.ts rawUrl 族）。
- **疑点**：① refresh 成功后重试 `http.request(cfg)`，但 cfg 是原请求 config——若原请求 data 是流/FormData 一般可重放，风险低但未显式处理；② `location.hash !== '#/login'` 判断依赖 hash 路由约定，若未来切 history 路由会失效；③ 401 且**无 refreshToken** 时（如旧会话只有单 token）直接 clearToken 跳登录，合理。

### 14. `web/src/api/http.spec.ts`（128 行）
- vitest；`vi.mock('axios')` 造替身：捕获注册的 401 响应拦截器（`h.errHandler`）直接驱动断言；替身带 `isAxiosError` 标记与真实 axios 一致。
- 覆盖用例：并发 401 共享同一次刷新（single-flight，post 只调一次）；刷新成功后带新 Bearer 重试原请求；refresh 网络故障（无 response）保留凭证不跳登录；refresh 5xx 视为暂时性保留凭证；refresh 401 清凭证 + `location.hash='#/login'`；非 401 错误原样抛出；`api()` code!==0 抛 msg、code===0 解包 data。
- **与实现一致性**：完全对齐（含 transient 三态语义）。

### 15. `web/src/api/modules.ts`（600 行）——前后端契约总表
**类型接口**（导出）：User（含 appPerms 个人覆盖、totpEnabled）、UserGroup（quotaMB/allowShare/allowWebdav/allowArchive/allowOffline/shareAllowDownload/readOnly/downloadSpeedKB/recycleRetentionDays/keepVersions/versionRetentionDays/allowedPolicyIds/isDefault/remark/appPerms 组级）、Policy（totalBytes/quotaBytes 按角色分离展示口径）、AdminPolicyRow（多 options/statusMsg，注释警告别当 Policy 用）、FileItem（tags/letter/snippet）、NotifyItem、StarItem、TagItem、TagObject、RecentItem、ApiTokenItem、RecycleItem、FileVersionItem、FileProps（sha256 仅文件、>4GB 给 sha256Note）、StorageAnalysis 族（StorageTypeBucket/DirBucket/LargestItem/DupGroup{hardLinked}/truncated/scanned）、SearchHit、ContentSearchResult{items,partial,note}、TaskItem（**props 是 JSON 字符串，用前必须 JSON.parse**）、OfficeStatus、UserShareItem（**owner=昵称、ownerName=用户名，与公开分享字段名不同别混用**）、UserShareInfo、SharedEntry、ShareItem（手工 gin.H，hasPassword 非 passwordHash）、ShareCreated=Omit<ShareItem,'hasPassword'>&{encSalt}、UploadStatus、UploadInit 三态联合（**注释：判别式 instant 是布尔字面量，TS 真值判断不收窄，必须 `if (r.instant === true)`**；skipped=百度式同名策略命中；name=rename 策略实际保存名）、MeUpdateIn、AdminUserCreateIn/UpdateIn、PolicyIn、ShareCreateIn（collectOnly 文件收集模式）、LoginResult（needTotp=两步验证待二次）、SysApp、AuditItem、PageOut<T>、AdminDashboard、AdminSystem（**CPU 逐核字段名 perCore**）、AdminUser、AdminNotification、AdminShare、AdminUserShare、OfficeDs（**jwt 明文，仅管理员端点**）、OfficeDsState、UpdateCheck、UpdateStatus、UpdateLog、TranscodeProbe、SshConnView/Input、SftpEntry。

**API 模块 → 端点全清单**（`http.ts` 的 baseURL='/api'，下表省略 /api 前缀；`?t=` 结尾者为令牌直连 URL 构造函数，非 axios 调用）：
| 模块 | 端点 |
|---|---|
| authApi | POST /auth/login（totp 可选）、POST /auth/guest、POST /auth/register、GET /auth/me、PUT /users/me、PUT /users/me/password、PUT /users/me/webdav-password |
| totpApi | GET /me/totp、POST /me/totp/setup、GET /me/totp/qrcode**?t=**、POST /me/totp/enable、POST /me/totp/disable、POST /me/totp/recovery-regen |
| s3Api（C1 S3 兼容网关） | GET /me/s3、POST /me/s3/create、POST /me/s3/reset、POST /me/s3/delete（secret 明文仅创建/轮换响应一次） |
| pushApi（B9） | GET /push/vapid、PUT /push/subscribe、DELETE /push/subscribe?endpoint=、GET /push/subs |
| ocrApi（C2，前端 tesseract 识别后回传文本） | POST /fs/ocr |
| clipApi（C4 网页剪藏，服务端代抓+正文抽取，SSRF 防护同离线下载） | POST /clip（timeout 45000） |
| siteApi | GET /site/public（siteName/registerOpen/needInviteCode/officeConfigured/announcement/guestLogin/theme/demoShare/standaloneApps/totpEnforce?/s3Enabled?/wallpaperCatalog/brandLogo?） |
| officeApi | GET /office/status?qs、POST /office/status-batch（批量只读，不登记编辑者；公开分享端点 /s/:token/office/status 匿名同款） |
| webhookApi（B16） | GET /webhooks?scope=、GET /webhooks/events、POST /webhooks、PUT /webhooks?id=、DELETE /webhooks?id=、POST /webhooks/test?id=、GET /webhooks/deliveries |
| notifyApi | GET /notify?limit=、GET /notify/unread、POST /notify/read（{id} 或 {all:true}）、POST /notify/clear |
| fsApi（最大模块） | GET /policies；GET /fs/list、POST /fs/mkdir、/fs/rename、/fs/move、/fs/copy、/fs/cross-copy、/fs/cross-move、/fs/delete、GET /fs/search、GET /fs/global-search（kind=content 返回 ContentSearchResult 包装）、GET /fs/properties、GET /fs/analysis、GET /fs/dlink、GET+POST /fs/text、POST /fs/archive、GET /fs/archive/list、GET /fs/archive/raw**?t=**、GET /tasks、GET/POST/DELETE /stars、POST /fs/dup-purge、GET/POST /tags、PUT/DELETE /tags/:id、GET /tags/:id/objects、POST /tags/set（整组替换语义）、GET /fs/path-tags、GET/POST /recent、GET /fileversions、POST /fileversions/restore、GET /fileversions/download**?t=**、GET /recycle、POST /recycle/restore、/recycle/purge、GET /fs/pdf/info、POST /fs/pdf/merge、/fs/pdf/split |
| shareApi | POST /shares、GET /shares、DELETE /shares/:id、POST /s/:token/save?st=（转存，带提取码需 st） |
| appsApi | GET /apps → SysApp[]（key/name/icon/desc/version/enabled/allowed） |
| speedtestApi | GET /speedtest/ping**?t=**、/speedtest/download?size=**?t=**、/speedtest/upload**?t=**（流式直连避免 Bearer 头） |
| browserApi | GET /browser/session → {pt}（内置浏览器票据；iframe 子资源凭 ?pt= 走代理，避免真实 JWT 进资源 URL） |
| tokenApi（API 令牌） | GET /tokens、POST /tokens、DELETE /tokens/:id |
| settingsApi（用户设置 KV） | GET /settings?keys=、PUT /settings {key,value} |
| auditApi | GET /audit/mine?page=&size=&keyword=（后端按 user_id 严格过滤） |
| adminApi | GET /admin/dashboard、/admin/system、/admin/users（+POST 创建、PUT /:id、PUT /:id/password、DELETE /:id）、/admin/groups（POST 保存、DELETE /:id）、/admin/policies（POST、PUT /:id、PUT /:id/status、DELETE /:id）、GET/PUT /admin/settings、GET /admin/logs（+logsExport **?t=**）、GET /admin/notifications、GET /admin/tasks、GET /admin/shares（DELETE /:id）、GET /admin/usershares（DELETE /:id）、POST /admin/apps/:key/toggle、POST /admin/office-test、GET/POST /admin/office-dses、GET /admin/update/check、POST /admin/update/start、GET /admin/update/status、/admin/update/history、GET /admin/transcode/probe |
| uploadApi（分块上传） | POST /upload/init、PUT /upload/chunk/:sid/:idx（octet-stream，**timeout:0**）、POST /upload/complete（**timeout:180000**）、DELETE /upload/:sid、GET /upload/:sid/status |
| userShareApi（站内共享） | GET /users、GET /groups、GET/POST /usershares、DELETE /usershares/:id、GET /usershares/with-me、GET /shared/:id/info、GET /shared/:id/list?rel=、POST /shared/:id/mkdir、/shared/:id/delete、/shared/:id/upload（FormData 小文件直传）、POST /shared/:id/upload/init（分片 init，分片/完成/状态/取消复用 /upload/*）、GET /shared/:id/raw**?t=**、/shared/:id/download**?t=** |
| termApi（终端） | GET /terminal/platform、GET/POST /terminal/conns、PUT/DELETE /terminal/conns/:id、POST /terminal/conns/:id/test、GET /terminal/fs/list、POST /terminal/fs/op（mkdir/delete/rename/move）、GET /terminal/fs/download**?t=**、fsUpload（裸 XHR POST /terminal/fs/upload?t=，进度回调）、`termWsUrl(mode, params)` → ws(s)://host/api/terminal/ws?mode=&t=（WS 无法自定义头，令牌走 ?t=） |

**`?t=` 约定自由函数**（img/video/iframe/a/WS/SSE 无法带 Authorization 头）：
- `rawUrl(policyId, path)` → `/api/fs/raw?policyId=&path=&t=`
- `coverUrl(policyId, path)` → 同上 + `cover=1`（媒体内嵌封面，无封面 404 由调用方 onerror 回退）
- `pvUrl(policyId, path, want:'json'|'png')` → + `pv=<want>`（B7 媒体预览边车：video sprite PNG+元数据 / audio 波形 peaks，不存在 404 降级）
- `previewUpload(policyId, path, meta, sprite?)` → POST /fs/preview（FormData）
- `downloadUrl(policyId, paths[])` → `/api/fs/download?policyId=&path=…(&path=…)…&t=`（多 path 重复参数）
- 另有分散的 URL 构造：totpApi.qrcodeUrl、speedtestApi 三 URL、fsApi.archiveRawUrl、fsApi.fileVersionDownloadUrl、adminApi.logsExport、termApi.fsDownloadUrl、userShareApi.rawUrl/dlUrl、termWsUrl。
- **注意**：`POST /api/auth/refresh` 只在 http.ts 内裸调，**不在 modules.ts 任何模块中**——契约总表若只扫 modules.ts 会漏掉它。

---

## 四、组件

### 16. `web/src/components/AppIcon.vue`（244 行）
- **props**：`name: string`（必填）、`size?: number`（默认 24）。无 emit。
- **双通道渲染**：win12 主题且 `WIN12_ICONS[name]` 命中 → `<img src="/icons/win12/<file>">`（Windows 原版图标优先）；否则 → 自绘 SVG（`v-html="path"`，24 viewBox，stroke 线条图标）。
- **WIN12_ICONS 登记表**（约 45 项）：应用/文件类型名 → 素材路径（如 explorer.svg、apps/explorer/folder.svg、files/word.png、calc.svg、setting.svg、msstore.svg、defender.svg、office.png、edge.svg、taskmgr.png、vscode.png、taskmgr.png、files/none.png 兜底等）。注释列出**刻意不登记**的名字（book/cad/mail/ps/share/share2/speedtest/vector/wallpapers/link/star/starFill——仓库无合适原生素材，保留自绘 tile；Win11 应用图标本就是彩色圆角方块，混排不违和）。
- **tile 工厂**：`tile(c1, c2, glyph, extra?)` 生成 21×21 rx5 圆角方块 + 对角渐变底（id `__G__`）+ 顶部白色高光光泽层（id `__H__`）+ 居中白色 glyph（stroke 2.1）。
- **渐变 id 唯一性**：`const uid = String(getCurrentInstance()?.uid ?? ++seq)`——同页 20+ 图标共享 id 时所有 `url(#g*)` 会解析到文档第一个渐变（全部变同色），故用 Vue 实例 uid；`path` computed 把 `__G__`/`__H__` 替换为 `g+uid`/`h+uid`。
- **图标映射两表**：`apps`（应用 tile：windows 开始按钮=accent 平涂四格 currentColor、folder、explorer、thispc、recycle、notepad、terminal、calculator、settings、admin、image、media、office、share、drive、video、music、appstore、speedtest、tasks、wallpapers、browser、archive、mindmap、whiteboard、flowchart…）与 `ui`（操作图标：play、openwith、pause、edit、archive、logout、sun、rotate/rotate2/rotateR、flip/flipH/flipV、expand、file 兜底…，S() 包裹统一 stroke 属性）。
- **取值优先级**：`apps[name] || ui[name] || ui.file`。
- **依赖**：stores/session（osTheme）。被所有主题桌面/Dock/开始菜单/资源管理器广泛使用。
- **疑点**：① WIN12_ICONS 里 `video: 'files/vidio.png'`、`fileVidio: 'files/vidio.png'`、`mediacenter: 'files/vidio.png'`——"vidio" 是素材文件名拼写（仓库文件即此名），非代码 bug 但易误读；② `media` 与 `music` 都映射 `files/music.png`（media 用音乐图标，可能有意）；③ `++seq` 兜底分支实际不会走到（getCurrentInstance 在 setup 内必有值），属防御代码。

---

## 五、核心 store

### 17. `web/src/stores/session.ts`（121 行，defineStore('session')，Options 式）
- **state**：user、group、isGuest（游客共享账号）、site（默认值对象 = publicInfo 返回形态，theme:'win12'）、wallpaper（localStorage `cp_wallpaper` 兜底 'win12'）、darkMode 三态（'auto'|'light'|'dark'）、dark（生效值）、osTheme（ThemeId，站点设置全局决定）、locked（锁屏）。
- **模块级**：`sysDarkMQ = matchMedia('(prefers-color-scheme: dark)')`；`initDarkMode()` 存量迁移——读 `cp_dark_mode`（auto/light/dark），无则读旧键 `cp_dark`（'1'→dark），再无 → auto；`effDark()` auto 时取系统。
- **applyTheme(dark, osTheme)**：`<html>` 上移除所有已注册主题 rootClass、加当前主题 rootClass、toggle 'dark'；**强调色注入** `--accent`/`--accent-weak`（ThemeDef.accentColor/accentWeak，应用层只引用这两个 token，切主题即整体换色）。
- **actions**：
  - `initTheme()`：applyTheme + applyWallpaperEffect（外部 URL 壁纸注入 CSS 变量）；auto 模式下系统深浅色切换实时跟随（sysDarkBound 只挂一次；addEventListener 缺失退 addListener，Safari<14 兜底）。
  - `loadSite()`：siteApi.publicInfo() → this.site；**站点主题同步**：validTheme(site.theme) 且 != osTheme 则 applyOsTheme（登录页/桌面挂载时拉到管理员设置即切换，含壁纸回落）。catch 静默（offline）。
  - `loadMe()`：authApi.me() → user/group/isGuest。
  - `setWallpaper(w)`：localStorage + applyWallpaperEffect。
  - `setDark(v)` 快捷开关（auto 下点一次即离开 auto 固定手动）；`setDarkMode(m)`：withViewTransition 包裹（全站交叉淡化代替 token 硬闪），写 `cp_dark_mode` + 同步旧键 `cp_dark`（兼容旧读取点）。
  - `applyOsTheme(id)`：不持久化（主题以站点设置为准）；当前壁纸不属于新主题则回落新主题默认壁纸。
  - `setOsTheme(id)`：管理员——adminApi.settingsSet({site_theme}) + 本地立即生效（对全体用户生效）。
  - `logout()`：clearToken + user=null + locked=false + `location.hash='#/login'`。**注意：logout 未调后端接口**（无服务端登出端点；TokenVer 由改密/后端登出路径递增，此处纯客户端清理——与 AGENTS.md §3「登出 → TokenVer+1」的表述需以后端 handler 为准，前端 logout 本身不打后端）。
- **TokenVer 相关**：本文件不出现 tokenVer；401/TokenVer 失效由 http.ts 拦截器统一处理（refresh 被否定 → clearToken → #/login）。
- **依赖**：api/modules（authApi/siteApi/adminApi）、api/http(clearToken)、assets/wallpapers(applyWallpaperEffect)、themes/types+registry（resolveTheme/availableThemes）、utils/viewTransition。被 App.vue、main.ts、AppIcon、apps/appstate/desktopIcons、ShellHost 等极广泛依赖（核心中的核心）。

### 18. `web/src/stores/apps.ts`（160 行）——应用注册表
- **AppDef 接口**：id、name、icon、w、h（默认窗口尺寸）、desktop?（上桌面）、pinned?（固定开始菜单/Dock）、adminOnly?、feature?（关联系统功能 key：功能停用则该应用从所有入口隐藏）、installable?（可自装应用，安装态存用户设置 KV）、multi?（可多开；缺省 false=单实例，再次打开聚焦已有窗口）。
- **APPS 全清单（35 项，按注册顺序）**：
  1. explorer 文件资源管理器（desktop/pinned/multi）
  2. thispc 此电脑（desktop/pinned）
  3. recycle 回收站（desktop/pinned）
  4. notepad 记事本（desktop/pinned/multi）
  5. terminal 终端（desktop/pinned，feature:'terminal'）
  6. calculator 计算器（desktop/pinned）
  7. speedtest 网络测速（pinned，feature:'speedtest'；无 desktop）
  8. browser 浏览器（desktop/pinned，feature:'browser'）
  9. mediaviewer 媒体播放器（multi；注释：imageviewer 已下线，图片统一走 picasa）
  10. officeeditor Office 编辑器（feature:'office'，multi）
  11. archiveviewer 压缩包浏览器（feature:'archive_view'，multi）
  12. mindmap 思维导图（feature:'mindmap'，multi）
  13. whiteboard 白板（feature:'whiteboard'，multi）
  14. flowchart 流程图（feature:'flowchart'，multi）
  15. imageeditor 图片编辑器（desktop，feature:'image_editor'，multi）
  16. pdfreader PDF 阅读器（feature:'pdf_reader'，multi）
  17. musicplayer 音乐播放器（feature:'music_player'，multi；v9os 移植）
  18. picasa Picasa 图片预览（feature:'picasa'，multi）
  19. epubreader Epub 阅读器（feature:'epub_reader'，multi；批次 2）
  20. codeeditor 多功能编辑器（feature:'code_editor'，multi）
  21. svgeditor SVG 编辑器（feature:'svg_editor'，multi）
  22. emlviewer EML 查看器（feature:'eml_viewer'，multi）
  23. photopea 在线PS（desktop，feature:'photopea'，multi；批次 3；注释：birdpaper 已下线——与壁纸中心重复且依赖第三方 API）
  24. cadviewer CAD 看图（desktop，feature:'cad_viewer'，multi）
  25. mediacenter 媒体中心（installable）
  26. tasks 任务中心（desktop/pinned；聚合本机 transfer 队列 + 服务端离线任务）
  27. wallpapers 壁纸中心（pinned；无 desktop）
  28. storage_analysis 存储分析（pinned，feature:'storage_analysis'；icon 复用 'tasks'）
  29. pdfbox PDF 工具箱（feature:'pdf_toolbox'；从资源管理器右键进入，不占开始菜单——无 desktop/pinned）
  30. photos 图库（installable；icon 'gallery'）
  31. shared 来自他人的共享（pinned，feature:'usershare'）
  32. myshares 我的共享（pinned；**无 feature 门控**——双页签按 share/usershare 功能可用性独立显示）
  33. appcenter 应用中心（pinned，feature:'app_center'）
  34. settings 设置（desktop/pinned）
  35. admin 管理控制台（pinned，adminOnly）
- **与后端 manifest 对照**：`server/internal/apps/manifest.go` 实数 **31 个** SystemApp key（app_center、offline_http、bt、webdav、office、archive_view、mindmap、whiteboard、flowchart、image_editor、pdf_reader、pdf_toolbox、thumbnail、version、notify、global_search、storage_analysis、share、usershare、browser、system_monitor、terminal、speedtest、music_player、picasa、epub_reader、code_editor、svg_editor、eml_viewer、photopea、cad_viewer）。**35 ≠ 31 不是缺陷**：apps.ts 是前端窗口注册表（含 thispc/recycle/settings/admin/tasks/wallpapers/mediaviewer/photos/mediacenter/myshares 等无后端功能 key 的纯前端或复用 key 应用），manifest 是后端可启停功能门（含 webdav/thumbnail/version/notify/global_search/system_monitor/share/offline_http/bt 等无桌面应用的接口门）。交叉核对：apps.ts 的 22 个 feature key 全部存在于 manifest；canUseOffline() 另引用 offline_http/bt；manifest 中 7 个 key（webdav/thumbnail/version/notify/global_search/system_monitor/share）不被任何应用的 feature 字段引用（纯接口门控，合理）。
- **导出函数**：`appDef(id)`；`visibleApps()`——**管理员全量返回**（不受全局开关/组权限/安装态约束，与后端 AppAllowed 对管理员全放行一致）；非管理员过滤 adminOnly、`!a.feature || apps.isAvailable(a.feature)`、`!a.installable || apps.isInstalled(a.id)`；`installableApps()`；`canUseOffline()` =（isAvailable('offline_http')||isAvailable('bt')）&& group.allowOffline。
- **useDesktopIcons(base)**：组合式——icons = base（主题固定图标：此电脑/回收站）+ visibleApps 中 desktop===true 且不在 base 的动态部分，按 `apps.iconOrder` sortByOrder；watch [loaded, installed, enabled, allowed, session.user?.role, iconOrder] 六源同步（注释：adminOnly 要等角色到位；/apps 返回瞬间按真实权限收敛；KV 到位后重排）。dragStart（H5 拖拽必须 setData 才进 drop 阶段）/drop（moveIcon 后 setIconOrder 立即写回，watch 渲染前重排）。
- **疑点**：① `visibleApps()` 内调用 `useSession()`/`useAppState()`——纯函数里取 store，要求 Pinia 已激活（测试需 setActivePinia）；② speedtest/wallpapers/storage_analysis 无 desktop 标志但 pinned（进开始菜单/Dock 不上桌面），排版上是有意为之；③ `mediacenter`/`photos` installable 但无 feature——安装即可用，无后端门（媒体处理在浏览器端？需他人组确认）。

### 19. `web/src/stores/boot.ts`（52 行）——数据就绪门
- **背景**（头注释）：刷新 #/desktop 时图标「先缺后补」权限竞态——桌面挂载即渲染，而 /auth/me、/apps、installed_apps 三请求并行，就绪窗口内 session.user=null 会把管理员误判为普通用户，响应返回后图标逐批「长」出来。
- **机制**：模块级 `inflight`（并发去重 promise）+ `loadedFor`（身份戳 `id:role`）。`run()`：无令牌 → false；loadMe（失败 → false，http 拦截器已把 hash 踢到 #/login）；同身份且 loaded && installedLoaded → true 幂等跳过；否则 `apps.load()` + `apps.loadInstalled()`，ok 才记 loadedFor。
- **导出**：`ensureBootData(): Promise<boolean>`（false=无令牌或身份确认失败，调用方应跳登录）；`isBootDataReady(): boolean`（同步判断，ShellHost 跳过过渡幕避免回桌面闪一帧）。
- **调用方**：main.ts（有令牌时）、App.vue（身份 watcher）、ShellHost（进桌面前 await）。三处共享同一 inflight。
- **疑点**：`apps.load()` 失败（401）时 run 返回 false 但不记 loadedFor——下次仍会重拉，正确；网络失败（loadFailed=true, loaded=true）时 `ok` 为何值取决于 appstate.load 返回值（网络失败返回 true）→ loadedFor 被记录，**loadFailed 状态下也视为就绪**（外壳据 loadFailed 提示重试，见 appstate 注释）——语义自洽。

### 20. `web/src/stores/ui.ts`（48 行）
- **实际内容**：两个 store——`useContextMenu`（defineStore('ctxmenu')：visible/x/y/items + show()/hide()，MenuItem 接口支持 label/icon/danger/disabled/separator/checked/children/onClick）与 `useClipboard`（defineStore('clip')：mode ''|'copy'|'cut' + ClipItem[]{policyId,path,name,isDir} + set()/clear()）。
- **疑点**：文件名叫 ui.ts 但导出的是 ctxmenu/clip 两 store，**没有名为 'ui' 的 store**——命名与内容不符（历史遗留），检索 `useUI` 会落空；AGENTS.md §1 把 stores 列表写作「session / windows / transfer / apps / appstate / dialog / notify / ui」，与文件实况（ui.ts=右键菜单+剪贴板）对得上但名字有误导。

### 21. `web/src/stores/desktopIcons.ts`（74 行）+ `desktopIcons.spec.ts`（89 行）
- **纯逻辑**（与渲染解耦便于单测）：KV 键 `desktop_icon_order` = JSON.stringify(string[])，只存图标 id；三主题自有图标 id 相同 → 同一份顺序三主题通用；应用增删/权限变更**不写回 KV**，渲染时实时合并（KV 有的按 KV 排，其余追加末尾）。
- **导出**：`OrderableIcon{id}`；`normalizeOrder(raw)`（非数组→[]；丢空串/非字符串；去重保首位）；`parseOrder(raw?)`（坏 JSON→[]，顺序丢失只回默认序）；`sortByOrder<T>(icons, order)`（rank Map；双缺项保持原相对序；单缺项排后；纯函数不改入参）；`moveIcon(ids, fromId, toId)`（先摘 from 再在 to 索引插入 → 向上拖落目标前、向下拖落目标后；任一侧不存在或相同原样返回）。
- **spec 覆盖**：normalizeOrder 三例、parseOrder 三例、sortByOrder 五例（空表/重排/缺项追加/失效 id/纯函数）、moveIcon 六例（上拖/下拖/首位/末位/自身与未知 id/不改入参）。**实现与测试完全对齐**。

### 22. `web/src/stores/appstate.ts`（104 行）+ `appstate.spec.ts`（72 行）——appstate 门控语义
- **state**：enabled{}（全局功能开关）、allowed{}（当前用户权限，组/个人解析后）、loaded、loadFailed、installed[]（自装应用 id，KV）、iconOrder[]（KV）、installedLoaded（就绪门用）。
- **门控语义（核心）**：
  - **未加载完成前一律视为禁用**（isOn/isAllowed/isAvailable 都先判 loaded）——宁可图标晚 100ms，不能让访客在 /apps 返回瞬间看到无权限图标（权限竞态）。
  - `load()`：先回落 loaded=false（登录/切号必须重拉，否则旧空 allowed 让访客在两次响应间看到全量图标）；成功 → enabled/allowed 按 key 建表、loaded=true、返回 true；**401 → 返回 false 且保持未决**（不标 loadFailed；调用方 boot 踢登录，避免登出瞬间闪现全量入口）；**其他失败 → loaded=true + loadFailed=true**，入口仍放行（enabled 空表时 `enabled[key] !== false` 为 true）——理由：/apps 持续异常若把入口全隐藏，用户没有任何自助恢复入口；权限由后端 AppGate 逐请求兜底，前端只影响显隐。
  - getters：`isOn(key)`=loaded ? enabled[key]!==false : false；`isAllowed(key)`=loaded ? allowed[key]!==false : false；**`isAvailable(key)`**=未 loaded → false；**admin → true（不受约束，与后端 AppAllowed 一致）**；否则 isOn && isAllowed。
  - `loadInstalled()`：settingsApi.get(['installed_apps','desktop_icon_order']) 同批拉；**必须无条件覆盖**（KV 空也要清空列表，否则同页切号沿用上一账号安装态 → 图标越权显示）；finally installedLoaded=true。
  - `setInstalled(id,on)` / `setIconOrder(ids)`：本地立即改 + fire-and-forget 持久化（失败时 UI 仍有效，下次加载回退服务端值）。`isInstalled(id)`。
- **spec 覆盖**：成功（loaded/loadFailed/权限生效）、网络失败（loaded=true+loadFailed=true、入口放行 isOn/isAvailable=true）、401（返回 false、保持未决、isOn=false）、重试成功 loadFailed 归位。mock 了 api/modules 与 session（user role:'user'）。
- **疑点**：① `isAvailable` 的 admin 分支在 `!this.loaded` 检查**之后**——未加载时 admin 也返回 false（注释「未加载完成前一律 false」覆盖 admin，一致）；② load() 的 401 判定是**结构式**（`(e as {response?:{status?:number}})`），注释明确「不引入 axios 依赖」——与 http.spec 用 axios.isAxiosError 的风格不同，但等价；③ 网络失败放行语义意味着**前端显隐可被绕过**（安全依赖后端 AppGate，AGENTS.md §4 红线一致）。

### 23. `web/src/stores/viewport.ts`（71 行）
- **职责**：移动态集中判定。头注释：不用裸 @media（三主题各写一遍媒体查询重复易漏），统一算布尔 → 挂 `<html data-mobile>`/`data-touch` → 样式集中 assets/mobile.css 一份。
- **setup 式 store（'viewport'）**：state narrow/coarse/override('auto'|'on'|'off')；computed `mobile = resolveMobile(override, narrow)`；`apply()` 同步 html 属性（**注意置空字符串仍命中 [data-mobile]，必须真正 removeAttribute**）；`bindMedia()` 订阅 `(max-width: 640px)` 与 `(pointer: coarse)` 两条 matchMedia（测试环境无 matchMedia 静默跳过；旧内核 addListener 能力判断兜底）；`loadPref()` 读 settingsApi KV `mobile_layout`（失败保持 auto 不阻塞启动）；`setOverride(v)` 乐观更新 + fire-and-forget 写 KV。
- **依赖**：utils/mobile（resolveMobile/parseOverride/MobileOverride）、api/modules(settingsApi)。被 main.ts（bindMedia/loadPref）、mobile.css 规则、命令式代码（isMobileLayout）消费。

### 24. `web/src/stores/weather.ts`（125 行）+ 与计划文档核对
- **职责**：桌面天气卡 / 日历天气条 / 小组件 WxCard 的单一数据源。Open-Meteo 免费无 key（CSP connect-src 已放行 api.open-meteo.com / air-quality-api.open-meteo.com——核对：注释与计划一致，后端零改动）。
- **实现要点**：TTL 30min；城市持久化 `cp_wx_city`（localStorage，默认 CITIES[0]=北京）；`reqSeq` 请求序号防竞态（仅最新响应可落地）；一次请求 current+hourly(8 格)+daily(15 天)（forecast_days=15，timezone=auto，AbortSignal.timeout(10000)）；AQI 独立端点 us_aqi（timeout 8000，失败仅隐藏 aqi=-1）；ok 状态下刷新保留旧数据直到新数据落地；error 文案「暂无法获取天气（离线或网络不可达）」。接口 `WxCurrent/WxHour/WxDay` 与类型化 `MeteoForecast/MeteoAir`（外层可选、内层数组必给、缺省兜底——比计划稿的 `j: any` 更严格，是改进）。
- **与 `docs/superpowers/plans/2026-09-20-desktop-weather-calendar.md` 核对**：
  - Task 1（utils/weather.ts）：**1:1 一致**（城市表 8 城经纬度、WMO 映射、wmoIcon、WIND8、windDir 逐字符相同）。
  - Task 2（stores/weather.ts）：**一致且更优**——store 结构/端点/TTL/键名/竞态处理与计划相同，差异仅在把计划的 `any` 收紧为 MeteoForecast/MeteoAir 接口（计划本身也注明「字段名来自接口返回，非猜测」）。
  - Task 3-6 产物核验（grep 消费方）：`shell/WeatherWidget.vue`、`themes/windows/WinDateBox.vue`（天气条 wxText：`{icon} {temp}° {desc} {low}~{high}° · {city}`，loading/error 文案与计划一致）、`themes/windows/widgets/WxCard.vue` 均存在并 import useWeatherStore + CITIES——**计划已落地**。
  - 计划中「不引入测试框架（项目现状无单测基建）」的约束**已过时**：现仓库有 vitest + 多份 spec（含 http/appstate/desktopIcons/mobile），属计划撰写后的演进，非偏差。
  - **疑点**：wmoIcon 的夜间判定 `hour<6||hour>=19` 硬编码；逐时起点查找 `findIndex(t => hour >= hNow)` 在跨日/时区边界（timezone=auto 返回当地小时）下若当前时刻超过 23 点会 start=-1 → Math.max(0,-1)=0 从当天 0 点取 8 格（轻微不精确，边缘场景）；城市表固定 8 城，无定位/自定义城市（计划即如此约定）。

---

## 六、utils

### 25. `web/src/utils/weather.ts`（34 行）
见上（与计划 Task 1 逐字符一致）：`City` 接口、`CITIES` 8 城（北京 39.9042/116.4074 … 哈尔滨 45.8038/126.535）、`WMO` 码表（0 晴…99 雷雨冰雹，51/53/55 同映射毛毛雨等）、`wmoIcon(code, hour?)`（晴分昼夜 🌙/☀️）、`WIND8` 八方位、`windDir(deg)=WIND8[Math.round(deg/45)%8]`。

### 26. `web/src/utils/mobile.ts`（38 行）+ `mobile.spec.ts`（36 行）
- **设计**：`<html data-mobile>` 是唯一事实来源——CSS 用 [data-mobile] 作用域（mobile.css）、命令式代码用 `isMobileLayout()` 读它（不依赖 Pinia 实例）、响应式组件用 stores/viewport 的 mobile。纯函数便于单测。
- **导出**：`MobileOverride = 'auto'|'on'|'off'`；`resolveMobile(override, narrow)`（on→true、off→false、auto→narrow）；`parseOverride(raw)`（非法值一律回退 auto，不能被坏 KV 卡死在手机布局）；`isMobileLayout()`（hasAttribute data-mobile）；`isTouchLayout()`（data-touch）。
- **spec**：resolveMobile 三例（含 on 宽屏强制手机——便于平板/桌面验手机样式）、parseOverride 六例（裸字符串 'on' 非 JSON → auto；'"weird"' → auto；坏 JSON → auto；'null' → auto）。实现与测试对齐。

### 27. `web/src/utils/pwa.ts`（143 行）
- **职责**：B9 PWA 前端件——SW 注册、Web Push 订阅、Share Target 收件箱排空。头注释：SW 只做「收」（share 落 IndexedDB / push 弹通知），「处理」（上传、落盘、订阅上报）都在登录态应用内做——SW 里没有登录凭据。
- **导出**：
  - `swSupported()`：serviceWorker in navigator && (isSecureContext || hostname ∈ {127.0.0.1, localhost})。
  - `registerSW()`：register('/sw.js', {scope:'/'})，失败静默（无痕/旧内核）。被 main.ts 调用。
  - `pushSupported()`：swSupported && PushManager && Notification。
  - `enablePush()`：权限请求（denied/default 分支返回文案）→ sw.ready → pushApi.vapid() 取公钥（无公钥返回「服务器未生成 VAPID 公钥」）→ urlBase64ToKey 转 Uint8Array → pushManager.subscribe({userVisibleOnly:true}) → pushApi.subscribe({endpoint,p256dh,auth}) 上报 → 「已开启浏览器推送」。
  - `resubscribePush()`：静默补订阅（权限已 granted 时重启后自动重新上报，幂等 upsert）。
  - `drainShareInbox(...)`（收件箱排空）：读 IndexedDB cp_share/queue 全部条目；files → `transferAdd(policyId, dir, files)` 进上传队列（**这就是 http.ts/transfer.ts 上传约定的消费端**）；text/url → 链接优先走 clipApi.clip（C4 服务端 readability 正文剪藏，失败退回 fsApi.writeText 存 `剪藏-<YYYYMMDDHHMMSS>.md`）；每条处理完从队列删除；**单项失败保留待下次**（未登录/无权限等）；成功计数后 toast「已接收 N 条分享（文件进上传队列，文本/链接存到 <dir>）」。处理完派发 `cp-refresh-explorer` CustomEvent（detail.policyId/path）刷新资源管理器。
- **疑点**：① `swSupported()` 在 Node 测试环境会因 location.hostname undefined 抛错（setup.ts 的 location 只有 hash）——目前无 spec 触及；② drainShareInbox 的 policyId/dir 由调用方传入（分享落到哪个盘由应用决定，SW 不管）；③ 剪藏失败回退写 .md 的时间戳格式 `toISOString().replace(/[-:T]/g,'').slice(0,14)` = UTC 时间（非本地时区，文件名与用户本地时间有偏差，小疑点）。

---

## 七、assets CSS

### 28. `web/src/assets/base.css`（668 行）——关键结构
- **定位**（头注释）：主题无关基础层。:root 默认 token 取 Windows 12 值（.theme-win12 不覆盖即默认）；外壳结构类（.window/.win-resize/.ctx-menu/.np-*）供各主题复用（定位与外观由 themes/<id>/<id>.css 覆盖）；应用内部类（.app-root/.tool-btn/.file-grid 等）被 apps/*.vue 使用，保持全局。
- **token 体系**：基础色（--text/--bg/--card/--hover/--contextmenu/--stroke/--shadow 等浅色默认）、窗口阴影 --shadow-window(-foc)（mac/deepin 各自覆盖）、弹层阴影 --shadow-pop、主题渐变 --theme-1（紫 #ad6eca）/--theme-2（蓝 #3b91d8）、--danger、语义色 --success/--warning（+bg 变体，注释：应用层统一引用，裸写 hex 会在切主题/深色下失效）、**--accent/--accent-weak（由 ThemeDef 注入，见 session.ts）**、面层别名 --surface/--surface-2/--border、圆角 --radius-sm(8)/--radius(12)/--radius-2xl(18)/3xl(22)/4xl(28)、字体（各主题覆盖）。
- **结构类区块**：.ctx-menu（popover + @starting-style 入场动画 + .ctx-fallback 退回渲染 + .ctx-item/.ctx-sub/.ctx-sep）、通知中心（.np-head/.np-all/.np-actions/.np-clear/.np-body/.np-empty/**.np-degraded（SSE 重连中/已放弃改定时刷新的降级提示）**/.np-item(.unread)/.np-title/.np-content/.np-time）、传输浮窗（.transfer-panel fixed right/bottom 380px z-7000/.transfer-item/.progress-track/.progress-fill）、.app-root 应用容器、.file-grid/.file-item 等（后半部分）。
- **尾部**：.dsk-chip（桌面 chip 选择器）、.cp-brand-logo、B10 标签拖出成窗幽灵（.exp-tear-ghost/.exp-tab.tearing）、**View Transition 动画类**（html.vt-fwd/.vt-back 的 ::view-transition-old/new 横移淡入淡出 0.2-0.26s + prefers-reduced-motion 关闭）——session.setDarkMode 的 withViewTransition 即消费此。

### 29. `web/src/assets/mobile.css`（121 行）——关键结构
- **机制**（头注释）：唯一一份手机布局样式表（替代三主题各写媒体查询）；所有规则限定 `html[data-mobile]` 下，桌面端零影响；引入顺序排 themes/registry 之后（main.ts 保证）；关联 utils/mobile.ts + stores/viewport.ts。
- **区块**：① 触屏点击去灰色高亮；② 100dvh + overscroll-behavior:none 禁橡皮筋；③ 安全区（.desktop-icons top 70px+safe-area-inset-top、bottom var(--shell-bottom)+14px+inset-bottom；.notify-panel bottom 56px+inset-bottom）；④ win12 浮动任务栏 .w12-dockbox 窄屏改左对齐+横向滚动+放开 pointer-events（注释解释原居中悬浮胶囊设计窄屏裁掉右侧控制中心/日期，且 pointer-events:none 触屏无法滚动容器——仅手机布局生效，桌面保持空白处穿透点击）；⑤ Explorer 应用覆写（注释解释特异度策略：scoped [data-v-*] 懒加载 chunk 在 mobile.css 之后注入，故用 html[data-mobile] .app-root xxx 三类拉开差距，侧栏内联样式只能 !important）：.app-toolbar flex-wrap、.m-nav 侧栏开关按钮（桌面 display:none）、.exp-side 覆盖式抽屉（translateX(-100%) 默认出屏，.m-open 归位，width min(260px,80vw)!important）、.preview-pane/.m-hide 隐藏、.file-grid 84px 列、.app-root .drive-grid minmax(150px,1fr)、.file-list 隐藏第 3（修改时间）/5（大小）列（列序注释：1 复选框·2 名称·3 修改时间·4 类型·5 大小）、.f-check 触屏常显放大 20px。

### 30. web/src 全部 CSS 清单（6 个）
| 文件 | 主题组归属 |
|---|---|
| assets/base.css | 本组（已读） |
| assets/mobile.css | 本组（已读） |
| themes/windows/win.css | 主题组（win12） |
| themes/macos/mac.css | 主题组（macOS） |
| themes/deepin/deepin.css | 主题组（Deepin） |
| apps/admin/console.css | 管理控制台（admin 组） |

---

## 八、组内调用关系

```
main.ts ─→ session.initTheme/loadSite、viewport.bindMedia/loadPref、
│           ensureBootData(boot.ts)、registerSW(pwa.ts)、router
App.vue ─→ installHostBridge(webapp/bridge)、ensureBootData、FilePickerHost
router ─→ ShellHost(Boot/Login/Register/Desktop)、SharePage、OfficePage、StandaloneApp（lazy）
boot.ts ─→ session.loadMe + appstate.load/loadInstalled（inflight 去重、loadedFor 身份戳）
apps.ts ─→ session(user.role) + appstate(isAvailable/isInstalled) + desktopIcons(sortByOrder/moveIcon)
appstate.ts ─→ appsApi.list(/apps) + settingsApi.get/set(KV) + session(admin 判定)
viewport.ts ─→ utils/mobile(resolveMobile/parseOverride) + settingsApi(KV mobile_layout)
session.ts ─→ authApi/siteApi/adminApi + http.clearToken + themes/registry + wallpapers + viewTransition
weather.ts ─→ utils/weather(CITIES/WMO/wmoIcon/windDir)；消费方：WeatherWidget、WinDateBox、WxCard
pwa.ts ─→ pushApi/fsApi/clipApi + transfer.ts(transferAdd，他人组) + http 上传约定
http.ts ─→ dialog(useToast，仅 428)；被 modules.ts 及全体 store/组件依赖
AppIcon.vue ─→ session.osTheme（win12 原图优先）
```

## 九、与后端 API 对应关系
- 全部端点映射见 §15 契约总表。补充核对：`GET /api/site/public`（siteApi）与 AGENTS.md §7 验证命令一致；`/apps`（appsApi）返回 enabled+allowed 双字段驱动 appstate；`/settings` KV 承载 installed_apps、desktop_icon_order、mobile_layout 三个前端键；`/upload/*` 四端点支撑 transfer 泵；`/push/*` 三端点 + sw.js 构成 Web Push；`/share-target` 由 SW 拦截（不到后端）；`/browser/session` 的 pt 票据是浏览器代理的独立凭据体系（不进 URL 的是真实 JWT）。
- **http.ts 的 /api/auth/refresh 不在 modules.ts**（见 §15 疑点）。

## 十、改动痕迹（注释/代码中可见的演进线索）
- 路由守卫是后加的（注释：「原先没有守卫…闪一下」）。
- App.vue 从「裸调 apps.load()」演进为 ensureBootData 统一门（注释明说替代原因）。
- imageviewer 应用已下线（apps.ts 注释：图片统一走 picasa）；birdpaper 已下线（与壁纸中心重复）；海报设计应用下线（AGENTS.md 注，manifest 无对应 key，一致）。
- AppIcon WIN12_ICONS 补登一批应用图标（注释引用「P3.8 风格骨折」整改），并明确列出刻意不登记清单。
- session 深色偏好从旧键 cp_dark 布尔迁移到三态 cp_dark_mode（存量迁移函数 + 双写兼容）。
- sw.js 属「B9 移动端闭环」波次，晚于 TEST-REPORT「不加 SW」结论（文档未更新）。
- weather store 比计划稿把 any 收紧为类型化接口（计划后的质量改进）。
- appstate 的 loadFailed「失败仍放行」语义是防「/apps 异常把桌面清空无自助恢复入口」的后加兜底（注释完整）。

## 十一、疑点汇总（按严重度排序）
1. **TEST-REPORT.md L1084/L1106「不加 service worker」与代码矛盾**——sw.js 存在且已注册（B9 波次加入）。文档滞后，建议 TEST-REPORT 补记。
2. **任务清单路径笔误**：`web/test/setup.ts` 实为 `web/src/test/setup.ts`（web/test/ 不存在）。
3. **ui.ts 名实不符**：导出 ctxmenu/clip 两 store，无 'ui' store；检索 useUI 落空。
4. **test/setup.ts 的 location 替身只有 hash**：pwa.ts swSupported() 若进单测会因 hostname undefined 抛错（潜在坑）。
5. **modules.ts 契约盲区**：/api/auth/refresh 只在 http.ts 裸调，不在任何模块——仅扫 modules.ts 会漏。
6. AppIcon `files/vidio.png` 素材名拼写（vidio）易误读为代码 bug；media/music 共用 music.png。
7. pwa.ts 剪藏时间戳用 UTC（文件名与本地时间有偏差）。
8. weather 逐时起点在 23 点后跨日边界取 0 点起 8 格（边缘不精确）；wmoIcon 夜间阈值 6/19 硬编码。
9. session.logout() 纯客户端清理，不打后端（TokenVer 递增依赖后端改密/登出路径，前端登出不会使旧 JWT 服务端失效——若安全上要求「登出即废 token」，此处是缺口；以 handler 实况为准，本组未读后端）。
10. package.json：@types/crypto-js 误置 dependencies；aplayer 依赖存疑（待媒体组确认消费方）。
11. viewport 的 narrow 阈值 640px 与 mobile.css 规则解耦（CSS 不看 narrow 只看 data-mobile），改阈值只需改 viewport.ts——设计良好，仅记录数值。
12. apps.ts `visibleApps()`/`canUseOffline()` 为模块级函数内取 Pinia store，脱离激活 Pinia 环境不可用（测试需 setActivePinia，appstate.spec 已示范）。

—— 报告完（09-fe-core）。所有结论均以本地镜像磁盘文件为准；行数以 read 工具显示为准。