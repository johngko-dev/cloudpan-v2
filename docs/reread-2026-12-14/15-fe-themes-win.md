# 重读报告 15：win12 主题 + 主题契约（ThemeDef / registry）

- 任务：lead 委托（fe-themes-win），2026-12-14
- 依据：本地镜像 `C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r` 磁盘文件（无 .git，改动痕迹只能取自代码注释）；未访问网络/远程；未改任何源码。
- 范围：`web/src/themes/types.ts`、`web/src/themes/registry.ts`、`web/src/themes/windows/` 全部 18 个文件（含 widgets/ 3 个）。行数按 read 工具实际输出统计。
- 佐证阅读（为核实契约与疑点，非交付范围）：`utils/lunar.ts`、`stores/weather.ts`、`assets/wallpapers.ts`、`apps/explorer/fileIcons.ts`（仅签名）、`assets/base.css`（--theme-*/wp-ph-*）。

## 0. 特别要求核验结论（先给答案）

1. **registry 懒加载**：`APP_LOADERS` 共 **35 个键**（explorer/thispc 同指 Explorer.vue，故组件 34 个）；其中 **10 个走 `webappLoader`**（music/picasa/pdfjs/tui_image/epub/ace/svg_editor/eml_viewer/photopea/cad）。空闲预加载实际 **18 个 chunk**（35 − PRELOAD_SKIP 17），**不是任务书说的 26**（文档过时）。404 自动 reload 一次（`cp_chunk_stale` 防重入）✓；webapp 工厂 ✓（见 §2）。
2. **types.ts 契约**：ThemeDef 全字段见 §2.1；**未知主题回落 win12 在 `registry.ts:19-21` `resolveTheme()`**，所有消费方（windows.ts/useWindowChrome/ShellHost/session/SettingsApp/WallpaperCenter/SharePage）都经它，回落集中一处 ✓。
3. **WinDateBox**：Task 3 **已落实**——天气条（共享 weather store）+ 干支/农历 + 节假日副标签（labelKind 配色、调休「班」、title 注「（调休上班）」）；宽度 **380px**（组件注释 + win.css:688 + WinTaskBar positionPanel `W = p==='datebox' ? 380 : 350` 按面板取宽）✓。
4. **widgets**：ClockCard（干支/农历/标签徽章）✓；CalendarCard（**42 格**补齐、农历、labelKind 优先级 work>label>初一/lunarShort）✓；WxCard **Task 6 已落实**——数据源=共享 `stores/weather.ts`（注释明示单一数据源、30min TTL、城市全局同步）；**计算器已删**（无 CalculatorCard.vue、无引用、面板注释未提）✓。
5. **WinWindowFrame**：`<component :is="comp" :win-id="w.id" :props="w.props" />`，`comp = computed(() => appComponent(w.app))`（未知应用回落 notepad）；窗口 chrome 全部委托 `shell/useWindowChrome(w)`；8 向缩放手柄 + SnapFlyout + 入场动画只播一次 ✓。
6. **win.css**：`.w12-panel` 弹起（translateY(700px)/opacity .5 → .show 复位，400ms cubic-bezier(0.05,0.96,0.11,1)）✓；`w12-win-in` 入场 `scale(0.96) translateY(12px)` 220ms（注释：原 scale(0.7) 回弹过大）✓；标题溢出处理=.titlebar `overflow:hidden` + `.t-txt` `flex-grow:1; nowrap; ellipsis`（deepin `.dde-tb-center` 的 win12 对应物）✓；深色 token 化：外壳全部走 `--w12-*`（浅/深两套），但 **widgets 系 scoped 样式全为浅色硬编码**（最大缺口，见疑点 6/7）。
7. **wallpapers 关系**：`themes/windows/wallpapers.ts` 与 `assets/wallpapers.ts` **互不引用、各司其职**（目录 vs 渲染函数），经 `wp-<key>` 类名约定衔接；assets 版的 `WALLPAPERS` 导出无人消费（死代码），其注释「定义于 styles.css」过时（styles.css 不存在）✓ 详见 §2.4。
8. **WinSearchWin P3.8 修复已落实**：`iconOf(f) = fileIcon(f, 'win12')`（`apps/explorer/fileIcons.ts` 唯一映射）+ `<AppIcon>` 分发，注释明示「不再硬编码任何 /icons/win12/ 路径——这正是 P3.8『图标体系统一』要消掉的重复」✓。

## 1. 文件清单与行数

| 文件 | 行数 | 一句话职责 |
|---|---|---|
| themes/types.ts | 43 | ThemeDef/WallpaperDef/ThemeGeometry/ThemeId 契约 |
| themes/registry.ts | 151 | 主题注册表 + 应用组件懒加载/预热/404 自愈 + webapp 工厂 |
| windows/index.ts | 33 | win12 ThemeDef 组装（default export） |
| windows/wallpapers.ts | 15 | win12 壁纸目录（10 项：4 照片 + 6 渐变） |
| windows/WinBoot.vue | 108 | 开机 BIOS 双进度条 + 花朵 logo 加载动画 |
| windows/WinLock.vue | 70 | 锁屏（壁纸模糊 + 大时钟 + 密码解锁） |
| windows/WinLogin.vue | 189 | 登录（账号二次因子/游客 + 欢迎过场） |
| windows/WinRegister.vue | 49 | 注册（邀请码可选） |
| windows/WinDesktop.vue | 165 | 桌面容器（图标/窗口层/右键菜单/热键/锁屏/传输） |
| windows/WinTaskBar.vue | 258 | 浮动 dock + 六面板调度 + 通知铃铛 + 电池 |
| windows/WinStartMenu.vue | 152 | 开始菜单（900×594 双栏） |
| windows/WinControl.vue | 108 | 控制中心（350×250，6 磁贴全真实功能 + 亮度） |
| windows/WinDateBox.vue | 78 | 日历面板（380×500，时钟+农历+节假日+天气条） |
| windows/WinSearchWin.vue | 103 | 搜索窗（600×594，逻辑在 shell/useGlobalSearch） |
| windows/WinWidgets.vue | 187 | 小组件面板（1000×600 双栏） |
| windows/WinWindowFrame.vue | 58 | 窗口框（38px 标题栏 + 内容挂载 + 缩放） |
| windows/win.css | 943 | win12 全部样式（token/dock/面板/窗口/壁纸） |
| windows/widgets/ClockCard.vue | 67 | 时钟卡（数字+指针+干支农历） |
| windows/widgets/CalendarCard.vue | 107 | 日历卡（42 格+农历+节假日） |
| windows/widgets/WxCard.vue | 110 | 天气卡（当前+AQI+逐时 8+15 天） |

## 2. 逐文件报告

### 2.1 themes/types.ts（43 行）
- **职责**：三主题唯一类型契约。`ThemeId = 'win12'|'macos'|'deepin'`；`WallpaperDef {key; name}`；`ThemeGeometry {top;bottom;left;right}`（注释：须与各主题 CSS `--shell-*` 一致）。
- **对外接口（导出）**：`ThemeDef` 字段——`id/name/icon`（AppIcon 名）、`rootClass`（挂 `<html>`）、`Boot/Login/Register/Lock/Desktop/WindowFrame`（六个组件）、`geometry`、`accentColor`（→`--accent`）、`accentWeak`（→`--accent-weak`）、`caption: 'left'|'right'`（macOS=left 红绿灯）、`snapEdges: boolean`、`wallpapers: WallpaperDef[]`、`defaultWallpaper`。
- **依赖/被依赖**：仅 vue `Component` 类型；被 registry、三主题 index.ts、useWindowChrome（snapEdges）、stores/windows.ts（geometry）依赖。
- **异常点**：`resolveTheme` 的 `THEMES.win12!` 非空断言隐含「win12 必注册」；geometry 与 CSS `--shell-*` 的一致性靠注释约束（win12 当前一致：0/50/0/0 ↔ win.css:13-16）。

### 2.2 themes/registry.ts（151 行）
- **职责**：主题包注册表 + 应用组件统一懒加载入口（三主题窗口框架共用）+ 空闲预热 + chunk 404 自愈 + v9os 商店 webapp 桥接工厂。
- **对外接口**：`THEMES`（L8-12，win12/macos/deepin 默认导入）、`availableThemes()`、`resolveTheme(id?)`（L19-21：`(id && THEMES[id]) || THEMES.win12!`，**未知主题回落 win12**）、`appComponent(id)`（L110-112：`APP_COMPONENTS[id] || APP_COMPONENTS.notepad!`，未知应用回落记事本）、`preloadApps()`（L137-151）。
- **404 自愈**（L25-40）：`asyncApp(loader)` 包 `defineAsyncComponent`；`onError` 中 `attempts<=1` 且 sessionStorage 无 `STALE_KEY='cp_chunk_stale'` → 置位 + 300ms `location.reload()`（构建升级旧 chunk 404 自动刷新一次，且只刷一次）；`attempts<=2` `retry()`；否则 `fail()`。
- **webapp 工厂**（L46-59）：`webappLoader(code)` 动态 `import('../apps/WebAppHost.vue')`，返回 `defineComponent({ name: 'WebApp_<code>', props:['winId','props'], setup: p => () => h(Host, { winId, props, webapp: code }) })`。注释（L50-52）：`defineAsyncComponent` 只解包真 ESM 的 default，普通 `{default: comp}` 会被当组件选项静默渲染空窗口，故直接返回组件本体。桥接层 `web/public/webapps/_bridge/cloudpan.js ↔ web/src/webapp/bridge.ts`；移植新应用=放静态资源+登记一行（方案见 docs/DOCS-v9os应用移植.md）。
- **APP_LOADERS（L63-105，35 键）**：25 个直接 import（explorer/thispc→Explorer.vue、recycle、notepad、terminal、calculator、speedtest、browser、mediaviewer、mediacenter、tasks、wallpapers→WallpaperCenter、storage_analysis、pdfbox、photos、officeeditor、archiveviewer、mindmap、whiteboard、flowchart、shared→SharedBrowser、myshares→ShareCenter、appcenter、settings→SettingsApp、admin→AdminConsole）+ 10 个 `webappLoader`（musicplayer→music、picasa→picasa、pdfreader→pdfjs、imageeditor→tui_image、epubreader→epub、codeeditor→ace、svgeditor→svg_editor、emlviewer→eml_viewer、photopea→photopea、cadviewer→cad），按批次注释 批0/批1/批2/批3 登记；L72 注释：imageviewer 已下线（图片统一走 picasa，ImageViewer.vue 留作回退参照）；L97 注释 birdpaper 已下线（见 stores/apps.ts）。
- **APP_COMPONENTS**（L107-108）：`Object.entries(APP_LOADERS)` 循环 `asyncApp` 生成。
- **预热**（L114-151）：`PRELOAD_SKIP` 17 项（photopea/cadviewer vendored 大应用、whiteboard/mindmap/flowchart excalidraw 全家桶、codeeditor/svgeditor、officeeditor、mediaviewer/mediacenter/musicplayer、terminal/archiveviewer/epubreader/emlviewer/imageeditor、admin）；`PRELOAD_FIRST` 16 项（explorer/thispc/recycle/notepad/settings/tasks/appcenter/photos/wallpapers/browser/calculator/speedtest/shared/myshares/picasa/pdfreader）；`preloadApps()` 幂等（`preloading` 标志），first 逐个 `setTimeout(200+i*150)`，rest（=pdfbox/storage_analysis 2 个）`offset=700+16*150=3100` 起 `i*200`；`requestIdleCallback(start,{timeout:4000})` 否则 `setTimeout(start,1200)`；预热失败静默（首开仍会重试）。
- **依赖/被依赖**：依赖三主题 index（默认导出）、vue；被 ShellHost（resolveTheme/preloadApps）、session、windows.ts、useWindowChrome、WinWindowFrame、StandaloneApp、SharePage、SettingsApp、WallpaperCenter 依赖。
- **异常点**：①任务书「26 个 chunk」与实际 18 不符（文档过时）；②`THEMES.win12!`/`APP_COMPONENTS.notepad!` 两处非空断言；③`onError` 里 reload 前 `return`（不 retry/fail）——首试失败即整页刷新，属有意设计（注释 L25-26）。

### 2.3 themes/windows/index.ts（33 行）
- **职责**：win12 ThemeDef 组装，`export default theme`（L33）。
- **关键字段**：`id:'win12'`、`name:'Windows 12'`、`icon:'windows'`、`rootClass:'theme-win12'`、六组件（WinBoot/WinLogin/WinRegister/WinLock/WinDesktop/WinWindowFrame）、`geometry:{top:0,bottom:50,left:0,right:0}`（L11-12 注释：与 win.css `--shell-*` 一致；底部 10px 浮动 dock 高 40px→保留区 50px）、`accentColor:'#3b91d8'`、`accentWeak:'#3b91d825'`、`caption:'right'`、`snapEdges:true`、`wallpapers: WALLPAPERS`、`defaultWallpaper:'ph-alpine'`。
- **副作用**：L2 `import './win.css'`（样式随主题包加载）。
- **依赖/被依赖**：依赖 6 组件 + ./wallpapers + ./win.css + ../types；仅被 registry.ts 默认导入。
- **异常点**：L11-24 缩进不齐（`const theme` 块内 2/4 空格混用，批量编辑痕迹）；无功能问题。

### 2.4 themes/windows/wallpapers.ts（15 行）＋ 与 assets/wallpapers.ts 的关系（特别要求 7）
- **本文件**：`WALLPAPERS: WallpaperDef[]` 10 项——照片 4（`ph-alpine` 雪山/`ph-mist` 晨雾/`ph-valley` 山谷/`ph-coast` 海岸，图在 `public/wallpapers/win12/*.jpg`）+ 渐变 6（`win12` Concept 12/`bloom` 初始之花/`aurora` 极光/`midnight` 午夜/`sunset` 黄昏/`mint` 薄荷）。注释：类名 `wp-<key>` 定义于 base.css/win.css；照片见 public/wallpapers/。**仅被 windows/index.ts 引用**（ThemeDef.wallpapers 目录）。
- **assets/wallpapers.ts（45 行，跨主题渲染助手）**：
  - `WALLPAPERS`（L3-10，6 项渐变 key：win12/bloom/aurora/midnight/sunset/mint）——**grep 全仓无任何文件导入它**（各主题 index.ts 导入的是各自 ./wallpapers）→ 死导出。
  - `wallpaperClass(key)`（L14-18）：空→`wp-win12`；`ext:` 前缀→`wp-ext`；否则 `wp-`+key。被 WinLogin/WinLock/WinRegister/WinDesktop、macos/deepin 对应件、SettingsApp、WallpaperCenter、StandaloneApp、SharePage 使用。
  - `wallpaperProxyUrl(u)`（L33-37）：外部 http(s) URL 走同源代理 `/api/fs/wallpaper?p=<b64url>`（+`&t=`token）——顶层 CSP img-src 只有 `'self' data: blob:`，代理端做 SSRF 段检查 + 20MB 上限（server/internal/handler/wallpaper.go）；未登录 401 → 背景回落渐变。同源地址（/vendor/…）直连。
  - `applyWallpaperEffect(key)`（L40-45）：`ext:` → 设 `--wp-ext-url`。被 stores/session.ts 使用（启动/切换壁纸时调用）。
- **关系结论**：两文件**互不引用**；themes 版=「主题提供什么壁纸」（目录，喂给设置/壁纸中心/ShellHost），assets 版=「怎么把 key 渲染成背景」（类名/代理/变量）。衔接点是 `wp-<key>` 命名约定：`ph-alpine`→`wp-ph-alpine`（base.css:482-485，win12 四张）；`win12`→`wp-win12`（win.css:895-899，`url('../../assets/win12-bloom.svg')`，文件存在 ✓）；渐变 5 个 `wp-bloom/aurora/midnight/sunset/mint` 在 win.css:900-943 纯 CSS 渐变（无版权风险）。
- **异常点**：assets 版注释 L12「类名 wp-<key> 定义于 styles.css」——**styles.css 不存在**（glob 验证），实际在 base.css:482-493（wp-ph-*）与 win.css:894-943 → 注释过时；`WALLPAPERS` 死导出。

### 2.5 windows/WinBoot.vue（108 行）
- **职责**：开机画面两阶段。stage0「BIOS」：dos 字体（@font-face /fonts/dos.ttf，win.css:6-9，public/fonts/dos.ttf 存在 ✓）+ `Starting` + 双进度条（loadW/backW，400ms 总宽，步长曲线 `[0,0,1,3,7,17,20]`×300ms）+ F2 提示；stage1「loadback」：SVG 花朵 logo（`.w12-lb-logo`，L18）+ 转环（`.w12-lb-spin`，L49），100ms `logoOn` → 1500ms `.fading` → 1800ms `router.replace('/login')`。
- **接口**：无 props/emits（路由级组件）；被 registry ThemeDef.Boot → ShellHost 引用。
- **关键逻辑**：`onMounted` 先查 `getToken()`——有值直接 `replace('/desktop')` 跳过全部动画（会话恢复；注释：曾表现为「一刷新就要重新登录」）；`alive` 标志 + `onUnmounted` 清全部定时器（注释：防残留定时器把已登录用户踢回 /login）。
- **异常点**：win.css:111 `.w12-lb-text` 类**无任何模板使用**（死 CSS）；进度条步长数组为魔法数。

### 2.6 windows/WinLock.vue（70 行）
- **职责**：锁屏——壁纸（`wallpaperClass(session.wallpaper)`）+ 顶部大时钟（10s tick）+ 居中头像/密码 + 右下电源（注销/重启）。
- **接口**：emits `unlock`；无 props。依赖 stores/session、assets/wallpapers.wallpaperClass、api/modules.authApi。被 ShellHost/WinDesktop（`v-if session.locked`）使用。
- **关键逻辑**：`unlock()`=**重新验密** `authApi.login(session.user!.username, pwd)`，成功 `emit('unlock')`（由外层解除 locked），失败「密码错误，请重试」1.4s 自清 + `.shake`；`logout()`=session.logout()；`reboot()`=location.reload()；挂载 nextTick 聚焦密码框。
- **异常点**：`session.user!` 非空断言（锁屏前提是已登录，风险低）；样式复用 `.w12-login*` 类（win.css 登录区块）。

### 2.7 windows/WinLogin.vue（189 行）
- **职责**：登录页——账号/游客双模式 + 欢迎过场动画。
- **接口**：无 props；依赖 session（site 配置）、router。被 registry ThemeDef.Login。
- **关键逻辑**：游客 tab 仅 `session.site.guestLogin` 时显示（watch 关闭时强制回账号）；游客=`authApi.guest()`（动态 import api/modules）；账号=动态 import `shell/usePasswordLogin` 的 `loginWithSecondFactor(username,password)`（二次因子）；均 `setToken(res.token!, res.refreshToken!)` + `session.loadMe()`。`enterDesktop()`：stage='welcome' → 1400ms 后给 `.w12-login` 加 `.close`（压暗）→ 550ms opacity 0 → 900ms `replace('/desktop')`。公告 `renderMD(session.site.announcement)` + v-html（DOMPurify 消毒，注释）；注册入口 `site.registerOpen`；演示文档 `site.demoShare` → `#/s/<token>`；brandLogo；关机 → `replace('/boot')`；时钟 10s。
- **异常点**：scoped 样式仅 `.w12-login-demo`（演示入口白字毛玻璃）；`res.token!` 断言。

### 2.8 windows/WinRegister.vue（49 行）
- **职责**：注册页——同款无卡片外壳；`reg{username,password,nickname,inviteCode}`；邀请码输入仅 `session.site.needInviteCode`；`authApi.register` → `setToken` → `loadMe` → `location.hash='#/desktop'`。
- **接口**：无 props/emits。依赖 session/authApi/wallpaperClass。
- **关键逻辑**：`focusNext` 用 `querySelectorAll('.w12-login .w12-login-pwd')` 按序聚焦（DOM 查询做焦点流转）。
- **异常点**：DOM 选择器耦合登录页类名（脆弱但内聚）。

### 2.9 windows/WinDesktop.vue（165 行）
- **职责**：桌面容器（主题核心装配层）。
- **接口**：无 props/emits；被 registry ThemeDef.Desktop。
- **结构**：`.desktop`（`wallpaperClass`）+ desktop-icons（`useDesktopIcons(stores/apps)`；默认两项：thispc→explorer `{thispc:true}` 1000×640、recycle）+ `<WeatherWidget>`（shell/，注释：DOM 先于窗口层→被窗口盖住）+ `<TransitionGroup name="win-anim">` 包 `<WinWindowFrame v-for="w in store.visibleWins">`（注释：多窗口必须 TransitionGroup，Transition 会吞第二个窗口）+ ContextMenu + DialogHost + AltTabSwitcher（useShellHotkeys）+ HotkeysHelp + CommandPalette + `<WinLock v-if="session.locked">` + `<TransferPanel v-if="transfer.visible">` + WinTaskBar + 框选矩形。
- **关键逻辑**：`onMounted` 监听自定义事件 `cp-close-window` → `store.close`；无 user 则 `loadMe` 失败 → `/login`；setup 尾部直接 `session.loadSite()`。触屏：`onIconUp` pointerType!=='mouse' && isMobileLayout() → launch；`onIconDblClick` 在 mobile+touch 吞掉（防双击=两次单击启动）。桌面右键菜单：刷新（`cp-refresh-explorer` 事件）/深色切换/个性化（后两项仅 role==='admin'）/显示桌面（minimizeAll）/关于 → settings{tab:'about'}。图标右键：回收站=打开/清空（`fsApi.recycleList()` 计数，失败 count=1 不禁用；`emptyRecycle` 二次确认 → `fsApi.recyclePurge([], true)` → `cp-refresh-recycle` 事件）；其他=打开/刷新/属性。
- **依赖**：stores（windows/apps/session/transfer）、useDesktopIcons、useShellHotkeys、WeatherWidget、WinWindowFrame、WinTaskBar、WinLock、shell 组件群、wallpaperClass、fsApi。
- **异常点**：无明显 bug；事件名（cp-*）为跨组件隐式契约。

### 2.10 windows/WinTaskBar.vue（258 行）
- **职责**：浮动胶囊 dock（开始/搜索/小组件｜任务胶囊｜主题日月亮｜任务视图+控制中心｜日期胶囊）+ 六面板调度 + 通知中心 + 电池。
- **接口**：无 props/emits；被 WinDesktop 装配。
- **面板模型**：`PanelId='start'|'search'|'widgets'|'desks'|'ctrl'|'datebox'`；`openPanel(p)` 同 panel 再点则关；`ctrl/datebox` 打开前 `positionPanel(p)`：`W = p==='datebox' ? 380 : 350`（**按面板取宽** ✓，与 win.css .w12-ctrl 350px/.w12-datebox 380px 一致），`left = clamp(10, innerWidth-W-10, 按钮中心-W/2)` 写入 `ctrlLeft/dateLeft` 传面板 `:left`；`shown` 20ms 后置 true（触发弹起动画）；`closePanel` 220ms 延迟卸载（等动画）。
- **面板组件**：WinStartMenu（`@search` → openPanel('search')）、WinSearchWin、WinWidgets、desks=`.dsk-anchor`+DesktopStrip（shell）、WinControl（`:left`）、WinDateBox（`:left`）。
- **其他逻辑**：通知中心独立 div 由 `notify.open` 驱动（不走 panel 状态）；`notifyAvail = appstate.isAvailable('notify')` 隐藏铃铛（与后端 AppGate 一致）；dock 自动收起 `dockHidden = 任一窗口 maximized && !peek && panel===null`，`onMove` 中 `peek = clientY > innerHeight-60`（贴底 60px 回弹）；`clickWin`：聚焦且未最小化→minimize，否则 focus；时钟 1s；电池 `navigator.getBattery`（不支持显示满电，最小 0.05）；`watch(globalSearchTick>0) → openPanel('search')`（Ctrl/⌘+K 全局搜索）；`onGlobalClick` 关面板 + `notify.close()`；`notify.startPolling/stopPolling` 随挂载；`toggleTheme = session.setDark(!session.dark)`；任务胶囊 `data-min-anchor` + WindowPeek 悬停预览 + min 态弹跳动画；`.w12-opendock` 弹跳提示按钮。
- **异常点**：①模板整体多缩进 2 空格（L1-124，批量编辑痕迹）；②`.w12-bell-badge` 用 `var(--danger)`（base.css token）；③面板卸载延迟 220ms 与 CSS 400ms transform 过渡不完全对齐（动画尾部可能被卸载截断——视觉影响极小）。

### 2.11 windows/WinStartMenu.vue（152 行）
- **职责**：开始菜单（900×594 双栏，win.css:455-458；窄屏 win.css:595 宽 calc(100vw-16px)）。
- **接口**：props `{shown}`；emits `{close, search}`。依赖 session/stores/apps(visibleApps)/stores/windows/api(fsApi)/AppIcon。
- **左栏**：用户头像（内联 SVG，紫蓝渐变 `id="w12user-fill1/2"` 硬编码）+ 用户名（`nickname||username||'Administrator'`）+ 搜索框（`@focus="emit('search')"` → 打开搜索窗）+「可用」应用列表 `allApps = visibleApps().filter(≠thispc, ≠recycle)`（AppIcon 28）。
- **右栏**：row1=文件夹快捷（文档/图片/音乐 → `img /icons/win12/folder/<icon>.svg`，`openFolder(_f)` **忽略参数**直接开 explorer）+ 时钟（10s tick，HH:MM + 完整日期）+ 电源三钮（lock=`session.locked=true`/logout/reboot=`location.reload()`）；pinned=（「已固定」+「所有应用」morebtn→appcenter；`allApps.filter(a=>a.pinned).slice(0,8)` AppIcon 40）；「推荐的项目」=（`stars = fsApi.starList()`，`slice(0,4)`，`img /icons/win12/apps/explorer/folder.svg`，副标题固定「收藏的文件夹」，`openStar` → explorer `{policyId, path}` w1000 h640；空态提示「在文件资源管理器中右键文件夹即可收藏」）。
- **launch(id)**：explorer 特判带 title「文件资源管理器」，其余 `store.open(id)`；一律 `emit('close')`。
- **异常点**：①文件夹/推荐图标硬编码 `/icons/win12/*.svg`（与 P3.8 方向不一致，但属主题专属位图资产，可接受）；②`openFolder(_f?)` 参数未用；③SVG 渐变 id 硬编码（同页多实例会撞 id，当前单实例无碍）；④推荐固定 4 条、固定 8 条为魔法数。

### 2.12 windows/WinControl.vue（108 行）
- **职责**：控制中心（350×250，win.css:653）——6 磁贴**全部真实功能**（注释 L2-3：网盘没有蓝牙/飞行模式/热点，不放假开关）+ 亮度滑杆。
- **接口**：props `{shown, left?}`；emits `{close}`。依赖 windows/session/notify/transfer stores。
- **磁贴**（L43-50）：`wifi`→网络测速 `wins.open('speedtest')`、`notify`→通知中心 `notify.openPanel()`、`transfer`→传输任务 `transfer.panel()`（三者 `emit('close')`）、`eye`→护眼（`--w12-sepia` 0.25 + localStorage `cp_w12_eye`，**不关面板**）、`dark`→`session.setDark(!session.dark)`（**不关面板**）、`lock`→`session.locked=true`（**不关面板**）。
- **activeOf**：eye=本地态；dark=session.dark；notify=notify.open；transfer=transfer.visible（跟随真实状态高亮）；测速/锁屏是一次性动作。
- **initialEye**（L53-57）：`cp_w12_eye` 优先，缺失回落 `JSON.parse(cp_w12_ctrl||'{}').eye`（旧键迁移兼容）。
- **亮度**：`bright = 0.3 + p*0.9`（范围 0.3~1.2），写 `--w12-bright`（win.css:259-262 `.theme-win12 .desktop` filter 作用点）+ `cp_w12_bright` 持久化；`down()` document 级 mousemove/mouseup 拖拽；滑杆填充宽 `(bright-0.3)/0.9*100%`。
- **异常点**：①L85 setup 顶层直接 `document.documentElement.style.setProperty('--w12-bright', …)`（组件创建即副作用，幂等无害但不优雅）；②dark/lock 不 emit('close') 与其他磁贴不一致（疑有意：深色需即时预览，未注明）；③`--w12-sepia` 0.25、亮度上下限 0.3/1.2 为硬编码；④护眼持久化双键（cp_w12_eye/cp_w12_ctrl）迁移逻辑。

### 2.13 windows/WinDateBox.vue（78 行）——特别要求 3
- **职责**：日历面板（380×500，win.css:688）——35px 时钟 + 日期 + 干支/农历 + 节假日副标签 + 天气条 + 周一始日历。
- **接口**：props `{shown, left?}`；无 emits（外部点击由 WinTaskBar onGlobalClick 关闭）。依赖 utils/lunar(dayInfo/DayInfo)、stores/weather。
- **Task 3 落实核验**：
  - 天气条 ✓：`wxText` computed——loading「获取天气中…」/error「天气暂不可用」/ok `icon temp° desc  low~high° · city`；`onMounted(() => weather.load())`（注释 L67：面板打开=组件挂载，load() 带 30min TTL）。
  - 农历 ✓：`todayInfo = dayInfo(now)` → `ganzhi` + `lunarShort`（L7）。
  - 节假日副标签 ✓：L7 顶部 `label` 徽章（`:class="labelKind"`）；日历格 `subOf(info)`（L47-51）：**调休「班」(work) > 节日名(label，红/橙/绿按 labelKind) > 农历灰**；title 注「（调休上班）」/「农历+月日」。
- **关键逻辑**：1s tick 更新 `now`；`cells` 用 `ymKey = y*12+m` 缓存（注释 L53：只依赖月份翻转才重算，避免每秒 tick 触发 31 次农历计算）；周一始偏移 `(getDay()+6)%7`（注释 L43：**「演示站的公式在 JS 负取模下某些月份会错位」——修复痕迹**）；`today` 渐变高亮。
- **异常点**：①L46 注释「副标签规则与小组件 CalendarCard 一致」——CalendarCard 实际多一个 `d===1?'初一'` 分支，**注释与代码矛盾**（见疑点 1）；②天气条无手动刷新入口（依赖 30min TTL + 重挂载）。

### 2.14 windows/WinSearchWin.vue（103 行）——特别要求 8
- **职责**：搜索窗（600×594 居中，win.css:601-603）——输入 + 页签 + 左列表/右详情。
- **接口**：props `{shown}`；emits `{close}`。依赖 shell/useGlobalSearch、apps/explorer/fileIcons、AppIcon。
- **P3.8 核验 ✓**：搜索逻辑**全部**来自 `useGlobalSearch({ inputEl, onClose })` composable（注释 L90-91：与 mac/deepin 通用搜索面板共用同一份，本组件只负责 w12 模板与图标）；`iconOf(f) = fileIcon(f, 'win12')`（L102，注释 L100-101：「统一走 explorer/fileIcons（唯一一份映射）+ AppIcon 分发。这里不再硬编码任何 /icons/win12/ 路径——这正是 P3.8『图标体系统一』要消掉的重复」）。模板全部用 `<AppIcon :name>`（应用 25/详情 70）。
- **页签/状态**：tabs 来自 composable（全部/应用/文档/文件夹/照片/设置/网页）；有关键词=搜索命中，无关键词=各盘顶层首屏（浏览态，小字标注来源盘 `f.policyName`）；空态七分支区分「正在搜索/正在读取文件/此类型下暂无文件/未找到相关结果/未找到相关应用/未找到相关设置/输入关键词…」（L50-56）；右侧详情：文件（打开/复制路径）、应用（打开）、设置深链（openSettings）、网页（openWeb 交内置浏览器）。
- **异常点**：①`iconOf` 硬编码 `'win12'`——本组件只在 win12 主题挂载，合理；但 `fileIcon(f: IconEntry, osTheme: string)` 第二参为 string 弱类型（fileIcons.ts:15）；②`sel.idx` 列表索引与详情联动依赖 composable 内部一致性。

### 2.15 windows/WinWidgets.vue（187 行）
- **职责**：小组件面板（1000×600 双栏，win.css:741-743；左=小组件 ClockCard/CalendarCard，右=「网盘动态」）。
- **接口**：props `{shown}`；emits `{close}`（openStar/openTasks/openGithub 均 emit）。依赖 ClockCard/CalendarCard/WxCard、stores（session/group/transfer/appstate）、api（fsApi/termApi）、useWindows。
- **右栏内容**：WxCard（注释 L20：iOS 风格，Open-Meteo 免费无 key）；**存储空间**卡——`fsApi.policies()` 各盘用量条（`_pct = max(3, round(usage/max*100))` 按最大盘归一）+「我的配额」`group.quotaMB`（不限量=4% 装饰性细条）+ `quotaText`；**传输任务**卡——`transfer.tasks.slice(0,3)` + `taskState` 中文映射（queued 排队中/hashing 校验中/uploading 上传中/merging 合并中/paused 已暂停/done 已完成/error 失败/instant 秒传）+ 点击 → tasks 窗口 780×580；**收藏**卡——`stars.slice(0,5)`，`openStar` 打开 path 父目录（explorer w1000 h640）；**SSH 快捷连接**卡——`termAllowed = appstate.isAvailable('terminal')` 才显示，`termApi.conns().slice(0,5)`，`openSsh` → terminal `{mode:'ssh', connId}` 1040×640；**CloudPan 宣传卡**——`openGithub` → `window.open('https://github.com/johngko/cloudpan','_blank','noopener')`。
- **加载**：`onMounted` 三路并行 try/catch（ssh 需 termAllowed / policies / starList），失败静默。
- **异常点**：①scoped 样式（L156-186）全部浅色硬编码（`.wg-card` rgba(255,255,255,0.72)、文字 #1b1b1f/#333/#889 等），不跟随 `--w12-*` 深色 token（深色模式下卡片仍为浅色——内部自洽但未深色化）；②左栏「＋」按钮 `title="占位"`（L5，死 UI）；③`fmtBytes` 阈值魔法数；④右栏标题写死「网盘动态」+「实时」字样。

### 2.16 windows/WinWindowFrame.vue（58 行）——特别要求 5
- **职责**：窗口框——38px 标题栏（22px AppIcon + 15px 标题 + 应用操作区 + min/max/close）+ 内容挂载 + 8 向缩放。
- **接口**：props `{win: WinState}`；无 emits。被 WinDesktop（TransitionGroup v-for）使用。
- **渲染机制**：`comp = computed(() => appComponent(w.app))`（L51，registry 懒加载；未知应用回落 notepad）；`<div class="win-body"><component :is="comp" :win-id="w.id" :props="w.props" /></div>`（L28-30）——**应用组件统一收到 `winId` + `props` 两参**。
- **窗口 chrome**：全部委托 `useWindowChrome(w)`（L49 解构 style/focusWin/minimize/toggleMax/close/onTitlebarDown/onResizeDown/tbActions/snapFly/flyEnter/flyLeave）；标题栏 `@pointerdown` 拖动、`@dblclick` 最大化；`.win-tb-actions`（L8，`@pointerdown.stop @mousedown.stop`）为应用 Teleport 注入位（如 Office「编辑/下载」，紧邻控制钮左侧）；控制钮 45×33（max=单空框/restore=双叠框，Win11 标准，close hover 红）；非最大化时 8 向 `.win-resize` 手柄（dirs n/s/e/w/ne/nw/se/sw）；`<SnapFlyout v-if="snapFly">`（贴边布局预览，@keep/@leave → flyEnter/flyLeave）。
- **入场动画**：`entering` ref 初始 true，340ms 定时器摘除（注释 L54-55：只播一次，之后最小化/恢复的动画类切换才不会重放入场）；class 绑定 `entering && !w.minimizing && !w.restoring`。
- **依赖**：stores/windows(WinState)、registry.appComponent、shell/useWindowChrome、shell/SnapFlyout、AppIcon。
- **异常点**：①340ms 为魔法数（对应 w12-win-in 220ms + 余量）；②`w = props.win` 直接引用（依赖 WinState 响应式对象可变性，与 useWindowChrome 协作）。

### 2.17 windows/win.css（943 行）——特别要求 6
- **结构总览**：L6-9 @font-face dos；L11-47 `html.theme-win12` 浅色 token；L48+ `.theme-win12.dark` 深色重定义；登录/锁屏区块；桌面；dock；面板；开始菜单；搜索窗；控制中心；日历面板；小组件面板；窗口；滚动条；壁纸。
- **token 化程度**：`html.theme-win12`（L11-47）定义 `--shell-top/bottom/left/right: 0/50px/0/0`（L13-16，注释：与 index.ts geometry 一致）、`--font-ui`（Segoe UI Variable 栈）、24 个 `--w12-*`（text/text2/bg/bg50/bg70/shadow/card/hover/hover-half/hover-b/bggrey/fill/mm/cm/bar/hr/caret/unfoc/msg/href/s3d/stroke/mica/ease-win，L20-43）、`--w12-bright:1`/`--w12-sepia:0`（L45-46，控制中心作用变量）；`.theme-win12.dark` 全部重定义（text #eeeeee、bg #000000 等）。外壳（dock/面板/窗口/标题/按钮/菜单）**全部走 token** ✓；残留硬编码灰色半透明（滚动条 #7f7f7f70 L888、窗口边框 #6f6f6f30、ctx-sep #7f7f7f7f、db-hr #afafaf50、任务栏非聚焦指示 #7f7f7f 等）——深色下仍可用但未 token 化；**widgets 系 scoped 样式完全未 token 化**（见疑点 6）。
- **桌面**：`.theme-win12 .desktop { filter: brightness(var(--w12-bright,1)) sepia(var(--w12-sepia,0)); transition: filter .25s }`（L259-262）——WinControl 亮度/护眼的实际作用点；`.desktop-icons` flex wrap 网格（L263-267）；`.desk-icon` 85×102（L268-271）。
- **dock**：`.w12-dockbox` fixed bottom:10px 高 40px z-index:5000（L295-298），`.hide{bottom:-60px}`（L300）/`.peek{bottom:10px}`（L301）；`.w12-dock` mica `blur(20px) saturate(2)`（L302-309）；开始按钮花朵 logo ↔ 菜单图标双图交叉过渡（L319-330）；搜索按钮蓝芯 scale+rotate360（L331-335）；小组件按钮四色彩瓦错位动画（L336-346）；`.w12-taskbar` `position:relative; z-index:2`（L347-356，注释：backdrop-filter 自成层叠上下文，不抬 z 悬停预览卡会被后面 DOM 的 dock 组盖住——hover 断流修复）。
- **面板弹起（.w12-panel，L440-452）**：`display:none`；`.show-begin{display:flex}`（L451）；`position:fixed; bottom:60px; transform:translateY(700px); opacity:.5; border-radius:20px; background:var(--w12-bg50); backdrop-filter:saturate(4) contrast(.8) blur(70px); z-index:4900; transition:300ms, transform 400ms cubic-bezier(0.05,0.96,0.11,1), opacity 300ms`（L441-449）；`.show{opacity:1; transform:none !important}`（L452）。各面板覆写初始位移：start 继承 700px（L455-458，900×594 居中）、search 660px（L603）、ctrl 320px（L653）、datebox 600px（L688）、widgets 660px（L743）；小组件卡错峰入场 `@keyframes w12-wg-in{from{opacity:0;translateY(10px)}}`（L768）+ hover translateY(-1px)（L771）。
- **窗口动画**：`.window.entering` → `w12-win-in 220ms cubic-bezier(0.1,0.9,0.2,1)`（L811），`@keyframes` `from{opacity:0; transform:scale(0.96) translateY(12px)}`（L813-816；注释 L812：**原 scale(0.7) 回弹过大显得卡顿感重，改为轻微上浮+放大，更快更稳**）；`.minimizing`/`.restoring` → `w12-min-out/in` `scale(0.3) translateY(45vh)` 300ms（L817-820）；`win-anim-leave-to` scale(0.94) 0.15s（L821-822）；`.win-dragging{transition:none}`（L800-801，注释：保证 1:1 跟手，useWindowChrome 挂类）；`.foc` mica 渐变背景（L802-809）；`.maximized{border-radius:0;border:none}`（L810）。
- **标题栏溢出处理（L824-836）**：`.win-titlebar` `min-height:38px; height:38px; overflow:hidden; opacity:.5`（非聚焦；`.window.foc .win-titlebar{opacity:1}` L830）；**`.t-txt{font-size:15px; flex-grow:1; white-space:nowrap; overflow:hidden; text-overflow:ellipsis}`（L833-836）——即 deepin `.dde-tb-center` 的 win12 对应物**（标题单行省略号）。
- **壁纸（L894-943）**：注释「照片类 .wp-ph-* 见 base.css」；`.wp-win12{background-image:url('../../assets/win12-bloom.svg'); cover; center}`（L895-899，文件存在 ✓）；`.wp-bloom`（L900-907 四层 radial+linear 渐变）+ `.wp-bloom::before` conic blur(42px)（L908-917）；`.wp-aurora`（L918-924）、`.wp-midnight`（L925-930）、`.wp-sunset`（L931-937）、`.wp-mint`（L938-943）——纯 CSS 渐变（无版权风险）。照片 4 张 win12 + 8 张 macos/deepin 的 `.wp-ph-*` 在 base.css:482-493。
- **异常点**：①死 CSS：`.w12-lb-text`（L111，WinBoot 未用）、`.w12-news-card`（L772-785，无组件引用——widgets 右栏已改「网盘动态」）；②`.w12-search-item img` 选择器（模板已改 AppIcon svg，img 规则基本失效，无害残留）；③硬编码灰色残留（上文）；④`--theme-1/--theme-2` 引自 base.css:29-30（#ad6eca 紫/#3b91d8 蓝；win12 accent 与 --theme-2 同色），mac.css/deepin.css 各自重定义。

### 2.18 widgets/ClockCard.vue（67 行）
- **职责**：时钟卡——数字钟（hh:mm:ss，秒小字）+ 日期 + 干支/农历 + 节日徽章 + 指针钟 SVG。
- **接口**：无 props/emits；被 WinWidgets 使用。依赖 utils/lunar（dayInfo/WEEKDAYS_CN/DayInfo）。
- **关键逻辑**：1s tick；`today = dayInfo(now)`；徽章：`today.label` + `:class="today.labelKind"`——默认红 #d65a4a（holiday）、`.work` 蓝 #5a8fd6、`.fest` 橙 #d69a4a、`.jieqi` 绿 #6aa86a（L55-58）；指针角度 `hourDeg=(h%12)*30+m*0.5`、`minDeg=m*6+s*0.1`、`secDeg=s*6`；12 刻度 SVG。
- **异常点**：①注释 L13「秒针平滑扫动（CSS 过渡对齐到秒边界）」——**`.ca-hand/.ca-sec` 无任何 transition**（grep 验证，仅 stroke-linecap/stroke），秒针实际每秒跳变，**注释与代码矛盾**（疑点 3）；②scoped 样式浅色硬编码（#1b1b1f/#445/#667 等）。

### 2.19 widgets/CalendarCard.vue（107 行）
- **职责**：日历卡——月导航（上月/今天/下月）+ 42 格月历（农历+节假日）+ 周末红/今日蓝。
- **接口**：无 props/emits；被 WinWidgets 使用。依赖 utils/lunar。
- **42 格核验 ✓**（L44-66）：`cells` computed——上月补齐（`startWd=first.getDay()`，`for i=startWd..1` push `prevDays-i+1`，`dayInfo(new Date(y,m-2,d))`）+ 本月（`isToday = d===td && m===tm && y===ty`）+ 下月补齐 `while(out.length<42)`（`dayInfo(new Date(y,m,nd))`）→ 恒 42 格（6×7）。**周日起始**（表头 日一二三四五六，周末 `.we` 红）。`:key="ym.y*12+ym.m"` 强制换月重渲染。
- **副标签优先级**（模板 L19-23）：out 格→`lunarShort`；本月格：`labelKind==='work'`→「班」> `label`（节日名）> `d===1?'初一':lunarShort`；class 绑 labelKind（holiday 红/work 蓝/fest 橙/jieqi 绿，L99-102）。title：今天/label+（调休上班）/农历+月日。
- **today 标记**：`t = new Date()` 模块级（setup 时定格，L33）——面板打开后跨天不刷新今日格（面板打开即挂载，影响小）。
- **入场**：`cal-in 0.2s scale(0.92)`（L85-86）；今日格蓝底白字（L103-106）。
- **异常点**：①**`c.info.d === 1 ? '初一'` 可疑**——`d` 是公历日（lunar.ts:39 `d = dt.getDate()`），任何月的公历 1 日都会显示「初一」（哪怕当天农历不是初一）；DayInfo 无农历日字段，无法正确判断「农历初一」；疑为字段语义误解或遗留启发式（疑点 1）；②与 WinDateBox.subOf 不一致（后者无此分支），而 WinDateBox 注释声称两者一致；③周日起始 vs WinDateBox 周一始（各自布局，非 bug）；④scoped 浅色硬编码。

### 2.20 widgets/WxCard.vue（110 行）——特别要求 4
- **职责**：天气卡——当前（大温度+低/高+状况+AQI 徽章+体感/风/湿度）+ 逐时 8 格 + 15 天预报；刷新按钮 + 城市下拉。
- **接口**：无 props/emits；被 WinWidgets 使用。依赖 stores/weather（useWeatherStore）、utils/weather（CITIES）、AppIcon（refresh 图标）。
- **Task 6 核验 ✓**：L52 注释「数据源 = 共享 weather store（城市与桌面天气卡/日历天气条全局同步，30min TTL）」；`store.load()`（onMounted）、`store.refresh()`、`store.setCity(...)`。**计算器已删**：widgets/ 无 CalculatorCard.vue，WinWidgets 无引用，面板注释未提计算器。
- **AQI**：`aqiLabel`（优/良/轻度/中度/重度/严重，≤50/100/150/200/300 分档）+ `aqiColor`（iOS 色板 #34c759/#ffd60a/#ff9500/#ff3b30/#af52de/#7d2a2a；`aqi<0` 隐藏徽章，`v-if="store.current.aqi >= 0"`）。
- **状态分支**：`status==='ok'` 渲染全量；error→`store.err` 文案；其余→「获取中…」。逐时 `store.hours`（t/icon/d）；15 天 `store.days`（label 今天/明天/周X、icon、降水 %、lo~hi，`max-height:236px; overflow:auto`）。
- **异常点**：①scoped 浅色硬编码；②城市列表 CITIES 硬编码于 utils/weather（store 同源）；③`store.current.icon` 为 emoji（wmoIcon 映射）。

### 2.21 佐证文件（非交付范围，核实契约用）
- **utils/lunar.ts（66 行）**：`DayInfo{y,m,d,weekday(0=周日),lunarShort(八月初八),ganzhi(丙午（马）年),label,labelKind('holiday'|'work'|'fest'|'jieqi'|''),isWeekend}`；`dayInfo(dt)` 用 lunar-typescript（6tail）`Solar.fromYmdHms→getLunar`；`lunarShort = getMonthInChinese()+'月'+getDayInChinese()`；`ganzhi = getYearInGanZhi()（getYearShengXiao()）年`；法定节假日 `holidayOf(y,m,d)` 按年惰性缓存 `HolidayUtil.getHolidays(y)`（key `y-pad(m)-pad(d)`，越界年份空表静默降级，L23-36）；**label 优先级：法定节假日（work?work:holiday）> 农历节日（fests[0]，fest）> 节气（jq，jieqi）**（L51-62）；`WEEKDAYS_CN`。
- **stores/weather.ts（125 行）**：共享天气 store（注释 L1-3：桌面天气卡/日历天气条/小组件天气卡单一数据源；Open-Meteo 免费无 key，CSP connect-src 已放行 api.open-meteo.com / air-quality-api.open-meteo.com；一次请求取当前+逐时+15 天，AQI 独立端点失败仅隐藏；30min TTL 复用缓存）。`TTL=30*60*1000`、`CITY_KEY='cp_wx_city'`；`load(force)`：TTL 内跳过（force 除外）、`reqSeq` 请求序号防竞态（仅最新响应落地，L46/L59）、ok 状态下刷新保留旧数据（L52）；预报 URL 字段显式声明（MeteoForecast 接口 L19-30，注释：字段名来自接口返回非猜测）；逐时从当前整点起 8 格（`hNow` findIndex）；15 天 label 今天/明天/周X（`T12:00:00` 正午解析防时区漂移）；AQI `current=us_aqi` 独立请求（timeout 8000，失败 aqi=-1 隐藏）；`setCity` 持久化 + `load(true)`；`refresh()`。导出 `{city,status,err,current,hours,days,updatedAt,load,setCity,refresh}`。
- **apps/explorer/fileIcons.ts**：`fileIcon(f: IconEntry, osTheme: string): string`（L15）——P3.8 统一图标映射（WinSearchWin 调用点）。
- **assets/base.css**：`--theme-1:#ad6eca`（紫）/`--theme-2:#3b91d8`（蓝）（L29-30）；`.wp-ph-alpine/mist/valley/coast` → `/wallpapers/win12/*.jpg`（L482-485）；macos/deepin 照片类 L486-493。

## 3. 组内调用关系

```
ShellHost.vue ──resolveTheme(session.osTheme)──► registry ──► themes/windows/index.ts (ThemeDef)
     │                                              │                 └─ import win.css + 6 组件 + wallpapers.ts
     ├─ theme.rootClass → <html class="theme-win12">│
     ├─ preloadApps()（空闲预热 18 chunk）           ├─ appComponent(id) ◄── WinWindowFrame / StandaloneApp
     └─ theme.Boot/Login/Register/Lock/Desktop      └─ resolveTheme().geometry ◄── windows.ts(L9) / useWindowChrome(L80-81)
session.ts ──resolveTheme（应用 rootClass/--accent/--accent-weak）+ applyWallpaperEffect(assets/wallpapers)
WinDesktop ──► WinWindowFrame(×N, TransitionGroup) ──► <component :is="appComponent(w.app)" :win-id :props>
     │            └─ useWindowChrome(w) + SnapFlyout + AppIcon + registry
     ├─► WinTaskBar ──► WinStartMenu / WinSearchWin / WinWidgets / WinControl / WinDateBox
     │            │              │            │            │(positionPanel: datebox 380 / ctrl 350)
     │            │              │            │            └─ stores/notify、stores/transfer、session.setDark
     │            │              │            └─ WinControl(:left) / WinDateBox(:left)
     │            │              └─► useGlobalSearch(shell) + fileIcons(apps/explorer) + AppIcon   [P3.8]
     │            └─► DesktopStrip / WindowPeek / ContextMenu(shell)；notify 独立面板；globalSearchTick→搜索
     ├─► WeatherWidget(shell) ──► stores/weather
     └─► WinLock(v-if session.locked) / TransferPanel / ContextMenu / DialogHost / AltTabSwitcher / CommandPalette
WinWidgets ──► ClockCard / CalendarCard（utils/lunar.dayInfo）+ WxCard（stores/weather + utils/weather.CITIES）
WinDateBox ──► utils/lunar.dayInfo + stores/weather.load()（30min TTL）
registry.APP_LOADERS ──25 直接 import apps/*.vue──┬──10 webappLoader → WebAppHost.vue（webapp:<code>）
                                                  └── web/public/webapps/<code>/ + _bridge/cloudpan.js ↔ src/webapp/bridge.ts
```

## 4. 改动痕迹（无 .git，取自注释/代码）

1. **P3.8 图标体系统一**：WinSearchWin.vue:100-101 注释明示「不再硬编码任何 /icons/win12/ 路径——这正是 P3.8 要消掉的重复」，改走 fileIcons+AppIcon。
2. **Task 3（2026-09-20 计划）**：WinDateBox 天气条+农历+节假日副标签已落实（L2/L46/L67 注释）。
3. **Task 6**：WxCard 改接共享 weather store（L52 注释「单一数据源」）；计算器已删（无文件无引用）。
4. **WinDateBox.vue:43**：「演示站的公式在 JS 负取模下某些月份会错位」——周一始偏移公式修复痕迹。
5. **win.css:812**：w12-win-in「原 scale(0.7) 回弹过大显得卡顿感重，改为轻微上浮+放大」——窗口入场调优痕迹。
6. **win.css:349-350**：.w12-taskbar z-index:2「backdrop-filter 让本元素自成层叠上下文，不抬 z 卡片会被盖住（hover 断流）」——层叠修复痕迹。
7. **registry.ts:72/97**：imageviewer 下线（图片走 picasa，ImageViewer.vue 留作回退参照）；birdpaper 下线（见 stores/apps.ts）。webapp 按批0/批1/批2/批3 移植登记（L85-99）。
8. **WinBoot**：getToken() 会话恢复跳过动画（注释：曾表现为「一刷新就要重新登录」）；alive 标志（防残留定时器把已登录用户踢回 /login）。
9. **WinControl.vue:53-57**：护眼键 cp_w12_ctrl → cp_w12_eye 迁移兼容（旧 JSON 键回落）。
10. **assets/wallpapers.ts:27-32**：外部壁纸走同源代理（CSP img-src 收紧 + SSRF 段检查 + 20MB 上限，server/internal/handler/wallpaper.go）——安全加固痕迹。
11. **格式痕迹**：WinTaskBar.vue 模板整体多缩进 2 空格；windows/index.ts L11-24 缩进不齐——疑为批量编辑/工具改写残留。

## 5. 疑点列表（按严重度排序）

1. **CalendarCard.vue:22 `c.info.d === 1 ? '初一'` 疑为 bug**：`d` 是公历日（lunar.ts:39），任何月的公历 1 日都显示「初一」（哪怕当天农历不是初一，如 2026-12-01 农历十月廿二也会显示「初一」）；DayInfo 无农历日字段，当前结构无法正确判断「农历初一」。且与 WinDateBox.subOf（无此分支）不一致，而 WinDateBox.vue:46 注释声称「副标签规则与小组件 CalendarCard 一致」——**注释与代码矛盾**。建议：删除该分支或给 DayInfo 补农历日字段后按农历判断。
2. **ClockCard.vue:13 注释与代码矛盾**：「秒针平滑扫动（CSS 过渡对齐到秒边界）」但 `.ca-hand/.ca-sec` 无 transition（grep 验证），秒针实际每秒跳变。要么补 transition，要么改注释。
3. **任务书「空闲预加载 26 个 chunk」与实际不符**：实际 35 APP_LOADERS − 17 PRELOAD_SKIP = **18**（first 16 + rest 2：pdfbox/storage_analysis）。文档过时，代码为准。
4. **win.css 死 CSS**：`.w12-lb-text`（L111，WinBoot 只用 w12-lb-logo/w12-lb-spin）、`.w12-news-card`（L772-785，无组件引用——widgets 右栏已改「网盘动态」）、`.w12-search-item img`（模板已改 AppIcon svg）。可清理。
5. **assets/wallpapers.ts**：`WALLPAPERS` 导出（L3-10）全仓无消费者 → 死代码；注释 L12「类名 wp-<key> 定义于 styles.css」过时（styles.css 不存在，实际 base.css:482-493 + win.css:894-943）。
6. **深色 token 化缺口**：WinWidgets/ClockCard/CalendarCard/WxCard 的 scoped 样式全部浅色硬编码（rgba(255,255,255,0.72) 卡底、#1b1b1f/#333/#889 文字等），不跟随 `--w12-*` 深色 token——深色模式下小组件卡仍为浅色（内部自洽、可读，但未深色化）。win.css 内也有残留硬编码灰色（滚动条 #7f7f7f70、窗口边框 #6f6f6f30、ctx-sep #7f7f7f7f、db-hr #afafaf50 等，深色下勉强可用）。
7. **WinControl 磁贴行为不一致**：dark/lock 不 `emit('close')`（L77-78），wifi/notify/transfer 会关面板（L69-71）——疑有意（深色需即时预览）但未注明。
8. **WinStartMenu**：文件夹快捷/推荐图标硬编码 `/icons/win12/*.svg`（L41/L86，与 P3.8 方向不一致，但属主题专属位图资产，可接受）；`openFolder(_f)` 忽略参数（L142）；SVG 渐变 id 硬编码（单实例无碍）。
9. **WinSearchWin.vue:102**：`iconOf` 硬编码 `'win12'`——本组件只在 win12 挂载，合理；但 `fileIcon(f, osTheme: string)` 第二参弱类型（fileIcons.ts:15）。
10. **非空断言**：WinLock `session.user!`（L58）、WinLogin `res.token!`、registry `THEMES.win12!`/`APP_COMPONENTS.notepad!`——均依赖前置条件成立，风险低。
11. **CalendarCard today 定格**：`t = new Date()` 于 setup（L33），面板长期打开跨天后今日标记不刷新（面板打开即挂载，影响小）。
12. **WinWidgets**：「＋」按钮 `title="占位"`（L5）死 UI；`fmtBytes` 阈值魔法数；宣传卡外链 GitHub（noopener ✓）。
13. **WinTaskBar**：面板卸载延迟 220ms < CSS transform 400ms，动画尾部可能被截断（视觉影响极小）。

## 6. 局限

- 无 .git，改动痕迹全部取自代码注释（§4），无法给出提交级证据。
- macos/deepin 主题、shell/（useWindowChrome/useGlobalSearch/WeatherWidget/SnapFlyout/DesktopStrip/WindowPeek）、stores/（session/windows/notify/transfer/appstate）、apps/* 仅按需查证签名/调用点，未通读（属其他子代理范围）。
- 行数按 read 工具输出；win.css 943 行与早前 pwsh 统计 915 的差异源于 CRLF/编码统计口径，以 read 工具为准。