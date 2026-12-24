# 前端主题重读报告（16）：macOS 与 Deepin 主题

- 重读日期：2026-12-14
- 范围：`web/src/themes/macos/` 全部 12 文件、`web/src/themes/deepin/` 全部 11 文件
- 依据：仅本地镜像源码（`C:\Users\john-\.dsh\remote-workspaces\wmxjw2r6diw5r`），未访问网络
- 行数来源：read 工具返回的总行数（与 `Measure-Object -Line` 略有出入，后者不计末行空行）

---

## 一、主题注册机制与 ThemeDef 契约（特别要求 1）

### 契约（web/src/themes/types.ts，43 行）
`ThemeDef` 字段：id / name / icon / rootClass（挂 `<html>` 的类）/ Boot / Login / Register / Lock / Desktop / WindowFrame（六个外壳组件）/ geometry / accentColor（--accent）/ accentWeak / caption（'left'|'right'，注释明确 macOS=left 红绿灯、Windows/Deepin=right）/ snapEdges（注释：Windows/Deepin 有，macOS 用 zoom 语义）/ wallpapers / defaultWallpaper。`ThemeGeometry` 注释要求「各主题 CSS 中的 --shell-top/bottom/left/right 变量须与此保持一致」。

### 注册（web/src/themes/registry.ts，151 行）
- `THEMES = { win12, macos, deepin }`（Partial<Record<ThemeId, ThemeDef>>）；`resolveTheme(id)` 未知 id 回落 `THEMES.win12`。
- 三个主题均为**静态 import**（CSS 随注册表静态加载，main.ts:9 `import './themes/registry'`）；懒加载只发生在 APP_COMPONENTS（应用窗口内容）。
- 消费方：
  - `stores/session.ts:23-27 applyTheme()`：从 `<html>` 移除全部主题 rootClass 再加当前主题的；`osTheme` 默认 'win12'，站点主题变化时 `applyOsTheme` 切换。
  - `shell/ShellHost.vue:34`：`theme = computed(() => resolveTheme(session.osTheme))`，模板 `<component :is="theme[screen]" />`（screen: Boot|Login|Register|Desktop），切主题热替换组件、窗口状态存 Pinia 不丢。
  - `stores/windows.ts:7-9`：`themeGeometry()` 取当前主题 geometry 作屏幕保留区；`shell/useWindowChrome.ts:18,80` 注释「屏幕保留区来自当前主题 geometry，是窗口几何的唯一事实来源」。
  - `ShellHost.vue:59-68` 壁纸轮换：池 = 当前主题 `wallpapers` 的 key + 管理员目录/我的壁纸（ext: 前缀）。

### macos/index.ts（32 行）
```
id:'macos', name:'macOS', icon:'cloud', rootClass:'theme-macos',
geometry:{top:24,bottom:78,left:0,right:0}, accentColor:'#0a84ff', accentWeak:'#0a84ff26',
caption:'left', snapEdges:false, defaultWallpaper:'ph-yosemite'
```
组件映射：MacBoot/MacLogin/MacRegister/MacLock/MacDesktop/MacWindowFrame；`import './mac.css'`。文件头注释提醒 geometry 与 mac.css `--shell-*` 一致。

### deepin/index.ts（33 行）
```
id:'deepin', name:'Deepin', icon:'cloud', rootClass:'theme-deepin',
geometry:{top:0,bottom:48,left:0,right:0}, accentColor:'#1F6EE7', accentWeak:'#1F6EE721',
caption:'right', snapEdges:true, defaultWallpaper:'ph-lake'
```
注释「DDE 25 布局：无顶部面板，底部全宽 48px 任务栏（dock 即任务栏）」。

### 一致性核验（全部通过）
| 主题 | geometry (index.ts) | CSS --shell-top/bottom | 一致 |
|---|---|---|---|
| macos | 24 / 78 | mac.css:7-8 = 24px / 78px | ✓ |
| deepin | 0 / 48 | deepin.css:14-15 = 0px / 48px | ✓ |
| win12（对照） | 0 / 50 | win.css:13-14 = 0px / 50px | ✓ |

snapEdges 消费点：`useWindowChrome.ts:81` computed；:144 拖拽贴边显示 SnapGhost 预览、:152 释放贴边分屏、:206 均先判 `snapEdges.value`。macOS=false → 无贴边分屏，MacWindowFrame 也不渲染 SnapFlyout（与 Win/Deepin 不同）。

---

## 二、macOS 主题逐文件

### 1. macos/wallpapers.ts（14 行）
导出 `WALLPAPERS: WallpaperDef[]` 共 9 项：
- 照片 4：`ph-yosemite` 优胜美地、`ph-field` 原野、`ph-forest` 森林、`ph-starry` 星空
- CSS 渐变 5：`sonoma` / `sequoia` / `ventura` / `monterey` / `bigsur`（macOS 各版本风格）

照片类 `.wp-ph-*` 定义在 **base.css:486-489**（`url('/wallpapers/macos/*.jpg')`），文件实际存在于 `web/public/wallpapers/macos/`（field/forest/starry/yosemite.jpg，102KB~795KB）。渐变类 `.wp-sonoma` 等定义在 mac.css:340-375。`wallpaperClass()`（assets/wallpapers.ts:14-17）：空→wp-win12，`ext:` 前缀→wp-ext，其余→`wp-<key>`。

### 2. MacBoot.vue（36 行）
无 props/emits。`.boot-screen` + AppIcon 'cloud' 84px + 细进度条。onMounted：`getToken()` 有令牌→`router.replace('/desktop')`（会话恢复）；否则进度 8→100（每步 220ms）→350ms→`replace('/login')`。`alive` 标志 + onUnmounted 防卸载后残留 replace（注释：防止把已登录用户踢回登录页）。依赖：api/http.getToken、vue-router、AppIcon。

### 3. MacLock.vue（65 行）
emits：`unlock`。props：无。`session.locked` 时由 MacDesktop 挂载（`v-if="session.locked" @unlock="session.locked = false"`）。结构：`.login-screen.lock-screen` + 壁纸类 + 大时钟（top:22% 内联）+ `.mac-login-card`（头像首字母/昵称/密码框）+ 右下「注销」。`unlock()`：`authApi.login(session.user!.username, pwd)` 重新登录验密→成功 emit('unlock')，失败 wrong=true 1.2s 后复位。时钟 10s tick。scoped：`.lock-screen { z-index: 9600; }`。
⚠️ 日期格式**无年份**（`${月}月${日}日 星期X`），而 MacLogin/MacRegister/DeepinLock 都带年——不一致（见疑点清单）。

### 4. MacLogin.vue（179 行）
无 props/emits（成功直接 `router.replace('/desktop')`）。真实 macOS 登录形态：壁纸上大时钟（.mac-clock）+ `.mac-login-form`（无卡片）。
- 模式选项卡 `.mac-login-tabs`：`session.site.guestLogin` 为真才显示「账号登录/游客」两 tab；`mode` 默认 **'account'**（:67）；watch guestLogin 关闭时强制回 account（:80）。
- 游客路径 `doGuestLogin()`：动态 `import('../../api/modules').then(m => m.authApi.guest())` → setToken → loadMe → stage='welcome' → 900ms 后 replace('/desktop')；失败 shake + 回落 account。
- 账号路径 `doLogin()`：动态 `import('../../shell/usePasswordLogin').then(m => m.loginWithSecondFactor(u, p))`（两步验证），其余同上。
- 站点元素：brandLogo 图、siteName、「创建新账号」（registerOpen 门控）、demoShare「体验在线文档」、announcement（`renderMD` DOMPurify 消毒，v-html，底部毛玻璃卡）。
- 右下 `.mac-power` → `router.replace('/boot')`（"关机"回开机动画）。
- scoped 样式：mac-login-tabs 毛玻璃胶囊（激活白底深字）、mac-login-go-text、mac-login-hint、mac-login-demo。
⚠️ 模板头注释（:2-3）写「**默认游客登录**（不暴露任何账号名）」，但代码默认 mode='account'，且 :66 注释也说「account=主入口/默认」——注释与代码矛盾（见疑点清单）。

### 5. MacRegister.vue（59 行）
无 props/emits。`.login-screen` + 时钟 + `.mac-login-card` 卡片：用户名（2-32位）/密码（至少6位）/昵称（可选）/邀请码（`session.site.needInviteCode` 门控）。`doReg()`：`authApi.register(...)` → setToken → loadMe → `location.hash = '#/desktop'`（注意：用 hash 赋值而非 router，见疑点）。返回登录链接 `#/login`。

### 6. MacDesktop.vue（131 行）
主题桌面根。结构顺序（与要求核对）：
1. `.desktop`（壁纸类 + 桌面按下取消选中 + 右键菜单）
2. `.desktop-icons`：`useDesktopIcons([{thispc:'访达'}, {recycle:'废纸篓'}])`（stores/apps 提供 icons/dragStart/drop）；图标 mousedown 选中、pointerup（手机布局触屏单击启动）、dblclick、右键、dragstart/drop
3. **`<WeatherWidget />`（:14）——位于 .desktop-icons 之后、窗口 TransitionGroup 之前，无内联 z-index** ✓（注释：「mac.css --shell-top:24px 使其落在菜单栏下方」）
4. `<TransitionGroup name="win-anim">` 渲染 `MacWindowFrame v-for="w in store.visibleWins"`（注释：多窗口必须 TransitionGroup，Transition 只渲染第一个子节点）
5. `<MacMenuBar />`、`<MacDock @launchpad="launchpad=true" />`、`<MacLaunchpad v-if="launchpad" @close>`
6. 共享 shell 组件：ContextMenu、DialogHost、AltTabSwitcher（useShellHotkeys 提供 altTab/tabWins 等）、HotkeysHelp、CommandPalette、MacLock（session.locked）、TransferPanel（transfer.visible）

关键逻辑：`onMounted` 注册 `window 'cp-close-window'` 事件 → store.close；无 user 则 loadMe，失败 replace('/login')。`launch()`：recycle→open('recycle')；explorer/thispc→open('explorer',{thispc:true},{title:'访达',w:1000,h:640})。桌面右键菜单：刷新（dispatch 'cp-refresh-explorer'）+ 管理员才有「个性化」（settings tab=person）。图标右键：打开/显示简介（都指向 settings）。底部 `session.loadSite()`（会话恢复）。
⚠️ `onBeforeUnmount(() => {})` 空实现，'cp-close-window' 监听器**从不移除**（见疑点）。

### 7. MacDock.vue（119 行）
emits：`launchpad`。无 props。
- `dockApps = visibleApps().filter(a => a.id !== 'thispc' && a.id !== 'recycle' && a.id !== 'settings')`——thispc 是桌面快捷方式不重复进 Dock，settings 也不进（Launchpad 里却有，见疑点）。
- 结构：Launchpad 入口（grid 图标）→ 应用列表 → `.dock-sep` → 废纸篓（TRASH 常量 AppDef）。
- 每项：AppIcon 48、运行圆点 `.dot`、tooltip `.tip`、`WindowPeek`（shell 共享，运行中窗口预览）。
- `clickApp`：recycle 特判（先 bounce 再 open）；explorer 特判（已有未最小化窗口→focus，否则 bounce+open thispc 形态）；其他应用：已存在→若当前激活且未最小化则 minimize（macOS 点击已激活应用最小化语义），否则 focus；不存在→bounce+open。
- `bounce(id)`：Set 管理，1s 后移除（配合 mac.css `.bouncing` dock-bounce 动画）。
- **高斯放大**：`sigma=64, lift=22`；onMove 按鼠标 x 与每个图标中心距离算 `1 + 0.55*exp(-d²/2σ²)`，内联 transform `translateY(-(s-1)*lift) scale(s)`（transform-origin: bottom center）；mouseleave 清空。
- 右键 quitMenu：应用名 + 退出（关闭该应用全部窗口）。
- 依赖 stores：windows、apps(visibleApps/AppDef)、ui(useContextMenu)；shell/WindowPeek。
- ⚠️ `onMounted(() => {})` / `onBeforeUnmount(() => {})` 均为空（死代码）。

### 8. MacMenuBar.vue（202 行）——特别要求 2 重点
无 props/emits。结构：
- 左区 `.mb-left`：logo 菜单（cloud 图标，toggle('logo')）、当前应用名（粗体）、文件/视图/窗口/帮助四个菜单。
- 右区 `.mb-right`（顺序）：**小组件**（grid 图标→openWidgets）、任务视图（layers→desksOpen）、**搜索**（search→openSearch）、网络测速（wifi→openSpeedtest）、**铃铛通知**、传输（download→transfer.panel()）、时钟（点击→openSettings）。
- **Spotlight 搜索入口：确认接 shell/GlobalSearchPanel**（:44 `<GlobalSearchPanel v-if="searchOpen" @close="searchOpen=false" />`；:83 import；openSearch() 先 closeMenu+notify.close 再开面板，避免层叠）。另有 `watch(globalSearchTick, () => searchOpen=true)`（:101，Ctrl/⌘+K，tick 定义在 shell/hotkeys.ts:53）。
- **小组件入口：确认接 shell/WidgetsPanel**（:48 `<WidgetsPanel v-if="widgetsOpen" @close>`；:86 import；openWidgets() 同先收菜单/通知）。
- **铃铛门控：确认在位**——模板 :20 `v-if="notifyAvail"`；:93 `const notifyAvail = computed(() => useAppState().isAvailable('notify'))`，注释「通知被管理员对该用户禁用时隐藏铃铛（与后端 AppGate 一致）」。⚠️ 小瑕疵：computed 内每次求值直接调 `useAppState()`（Pinia store 取用本身廉价，但非常规写法；DeepinDock:101 同款）。
- 铃铛带未读徽标（99+ 截断），点击 `notify.openPanel()`。
- **通知中心面板为组件内联实现**（:51-71，非共享组件）：`.notify-panel`（样式在 mac.css:232-241：top:36px right:12px width:360 max-height:52vh 毛玻璃），含 streamDown 降级提示、全部已读/清除、条目点击 markRead；挂载时 `notify.startPolling()`、卸载 stopPolling + 移除 document click（点外部关菜单和通知）。
- 下拉菜单 `.mb-menu`（fixed top:26px，menuX 由点击元素 getBoundingClientRect 算，clamp 到视口内）：logo 菜单=关于(settings)/锁定屏幕(session.locked=true)/注销/重新启动(location.reload)；文件=资源管理器/回收站/刷新；视图=刷新+管理员「个性化…」；窗口=任务视图+visibleWins 列表（focus）+全部最小化；帮助=CloudPan 帮助(→settings)。
- 虚拟桌面条：`dsk-anchor dsk-anchor-mac` 包 DesktopStrip（shell 共享；锚点样式 base.css:634 `top:40px; right:18px`）。
- `activeAppName`：聚焦窗口应用名（explorer→'访达'，其余 appDef(w.app)?.name），无窗口显示 'CloudPan'。⚠️ :111 `w.app === 'explorer' ? (w.props?.thispc ? '访达' : '访达') : ...` **三元两分支同值**，疑似遗留（见疑点）。
- 时钟 10s tick，格式 `M月D日 周X HH:MM`。

### 9. MacLaunchpad.vue（45 行）
emits：`close`。无 props。全屏 `.launchpad`（mac.css:122-131：z-index 8000、blur(52px)、lp-pop 弹出动画）：右上搜索框（autofocus，Escape 关闭，click.self 关闭）+ 5 列网格（每项按 `--i` 级联延迟入场）。`all = visibleApps().filter(a => a.id !== 'recycle')`（注意：**含 settings**，与 Dock 过滤策略不同）；kw 按 name 包含过滤。`open()`：thispc→explorer thispc 形态（1000×640）、explorer→open('explorer')、其余 open(a.id)，随后 close。

### 10. MacWindowFrame.vue（41 行）——特别要求 5
props：`{ win: WinState }`。核心全部委托 `useWindowChrome(w)`（shell/useWindowChrome.ts）解构出 `style/focusWin/minimize/toggleMax/close/onTitlebarDown/onResizeDown/tbActions`。
- chrome 实现：`.mac-titlebar`（28px，mac.css:196-215）——左侧 `.traffic` 红绿灯三钮（`.tl close/min/zoom`，圆点色 #ff5f57/#febc2e/#28c840，字形 ×/−/+ 平时 opacity:0、hover `.traffic` 时显形）；标题 `.mac-title` 居中；右侧 `.mac-tb-spacer`（52px 占位平衡）+ `.win-tb-actions`（应用组件 Teleport 注入操作区，注释：macOS 控制钮在左，操作区落右端）。
- 窗口体：`<component :is="comp" :win-id :props>`，comp = `appComponent(w.app)`（registry 懒加载表）。
- 8 向 resize 把手（非最大化时）；`entering` ref 340ms 后摘除（入场动画只播一次，注释「同 WinWindowFrame」）。
- **与 WinWindowFrame 差异**：无标题栏应用图标（Win 有 22px t-ico）；控制钮为彩色圆点（Win 为内联 SVG 细线、Win11 单框/叠框字形）；**无 SnapFlyout / 无 snapFly/flyEnter/flyLeave**（snapEdges:false，Win/Deepin 有）；标题栏 28px vs Win 38px。窗口外观差异在 mac.css:160-193（不透明 #f5f5f7/暗色 #2c2c2e、radius 10、几何过渡 0.2s、最小化飞向底部 mac-min-out scale(0.08)+52vh）。

### 11. mac.css（390 行）——特别要求 6
- `html.theme-macos` 变量（:6-25）：--shell-top:24px / bottom:78px / left:0 / right:0；--font-ui（-apple-system/SF Pro/PingFang SC 栈）；--theme-1:#0a84ff、--theme-2:#5e5ce6；radius 5 档；--shadow-window/-foc（覆盖 base.css win12 基值）；--danger-close:#ff5f57、--badge-red:#ff453a（注释「集中管理不散落字面量」）。
- **深色模式**：:26 `.theme-macos .dark body, .dark.theme-macos body { background:#0d0d12 }`；menubar/dock/tip/menu/notify/login-card/input 均有 `.dark` 覆写；窗口 :186-187 `.theme-macos .dark .window, .theme-macos.dark .window`（两种 dark 挂载位置都覆盖）。**无深色 accent 覆写**（对比 deepin.css:33 有）。
- 菜单栏（:29-54）：fixed 24px z-5000，blur(28px) saturate(1.8)；徽标 .mb-badge .badge。
- 下拉菜单（:57-73）：fixed top:26px z-9000，blur(40px)。
- Dock（:76-119）：fixed bottom:8px 居中 z-5000，高 66px，blur(30px)；dock-app 54px transform-origin bottom；dock-bounce 关键帧；tip bottom:64px。
- Launchpad（:122-157）：z-8000 blur(52px)；lp-search 右上 220px（内联 SVG 放大镜背景）；lp-grid 5×130px；lp-item-in 级联。
- 窗口（:160-193）：见上节；`.win-dragging { transition:none }` 保 1:1 跟手；win-anim-leave 退场。
- 红绿灯（:201-215）、标题栏 28px。
- 桌面图标（:218-229）：`.theme-macos .desktop-icons { top:34px; bottom:calc(var(--shell-bottom)+14px); left:10px; right:96px; flex-direction:column }`（上下双向约束防顶穿菜单栏）；选中态蓝色 rgba(10,132,255,*)。
- 通知中心（:232-241）：菜单栏右下。
- 登录/锁屏（:244-320）：mac-clock（96px 细体）、mac-login-form（bottom:16%）、胶囊输入、公告卡、欢迎页、mac-power、mac-login-card（注册/锁屏用）、mac-lock-logout。
- 开机（:323-337）：纯黑底、boot-in、130×4px 进度条。
- 渐变壁纸 5 个（:340-375）：wp-sonoma/sequoia/ventura/monterey/bigsur（多层 radial-gradient + linear-gradient）。
- 窄屏（:380-390）：≤960px Dock 可横向滚动（隐藏滚动条，注释强调 geometry.bottom/--shell-bottom 维持 78px 不变）；≤640px 菜单栏/图标缩小。
- ⚠️ 本文件无 `.mac-ctrl` 类（mobile.css 却引用，见疑点）。

---

## 三、Deepin 主题逐文件

### 1. deepin/wallpapers.ts（14 行）
9 项：照片 4（`ph-lake` 山湖、`ph-sea` 海面、`ph-peak` 群峰、`ph-wave` 海滩）+ 渐变 5（`dde-blue` 深海、`dde-dawn` 晨曦、`dde-night` 星夜、`dde-mint` 青野、`dde-rose` 蔷薇）。照片类在 base.css:490-493（/wallpapers/deepin/*.jpg，文件存在：lake 346KB、peak 107KB、sea 1MB、wave 287KB）；渐变在 deepin.css:362-396。

### 2. DeepinBoot.vue（42 行）
同 MacBoot 结构（getToken 会话恢复、alive 防残留），但多**阶段文案**：'Deepin CloudPan'→'正在启动…'→进度 8~88（260ms/步）→'准备就绪'→100%→500ms→replace('/login')。plymouth 风格（deepin.css:336-352，#101418 底）。

### 3. DeepinLock.vue（74 行）
emits：`unlock`（同 MacLock）。DDE 25 锁屏布局：左 40% `.dde-login-clock`（80px 时钟，**日期带年份**）/ 右 60% `.dde-login-user`（lock 图标+120px 圆角头像+昵称+密码表单，错误 shake）；右下 `.dde-ctrls-br` 两个圆钮（注销/关机，都走 session.logout()）；左下 `.dde-logo-bl`（cloud+「CloudPan 25」）。scoped `.lock-screen { z-index: 9600; }`。

### 4. DeepinLogin.vue（173 行）
无 props/emits。与 MacLogin 同构（DDE 25 左 40/右 60 布局）：账号/游客选项卡（guestLogin 门控、默认 account、watch 强制回落）、游客/账号登录逻辑逐行等价（同样用动态 import authApi.guest / loginWithSecondFactor）、brandLogo、注册链接（registerOpen）、demoShare、announcement（renderMD）、欢迎 stage、右下「关机」→replace('/boot')、左下 logo。scoped：dde-login-tabs（分段控件，激活 var(--theme-1) 蓝底白字）、dde-login-hint、dde-login-demo（胶囊底）。

### 5. DeepinRegister.vue（67 行）
同 MacRegister（字段/门控/流程一致），DDE 布局（左时钟右表单 + 左下 logo）。`doReg()` 同样 `location.hash = '#/desktop'`。

### 6. DeepinDesktop.vue（129 行）
与 MacDesktop 逐段同构，差异：
- 桌面图标：`thispc:'此电脑'(icon:'thispc')` / `recycle:'回收站'`；launch 的 explorer 分支 title:'此电脑'。
- **`<WeatherWidget />` 同样位于 .desktop-icons 之后、TransitionGroup 之前、无内联 z-index** ✓（注释：「Deepin 无顶部面板，top=12px」——因 --shell-top:0px）。
- 无 MacMenuBar（托盘职责在 DeepinDock）；`DeepinDock @launcher="launcher = !launcher"` + `DeepinLauncher v-if="launcher" @close`。
- 其余共享件（ContextMenu/DialogHost/AltTabSwitcher/HotkeysHelp/CommandPalette/DeepinLock/TransferPanel/useShellHotkeys）与 cp-close-window 监听、空 onBeforeUnmount、桌面/图标右键菜单（管理员个性化）均同 Mac。
- 图标右键第二项叫「属性」（mac 叫「显示简介」），都打开 settings。

### 7. DeepinDock.vue（175 行）——特别要求 3 重点
emits：`launcher`。无 props。结构 = 底部全宽任务栏三段：
- 左 `.tb-launcher`（58px，grid 图标，click 发 launcher）。
- 中 `.dde-tb-center`：应用（dockApps 过滤同 Mac：排除 thispc/recycle/settings）+ 回收站；每项 `.dd-app`（30px 图标、运行药丸 `.dot`，多窗 `.dot.multi` 加宽、tooltip、WindowPeek）；注释明确「类名带 dde 前缀，避免与 win.css 的 .tb-center（绝对定位）冲突」。
- 右 `.tb-right` 托盘（顺序）：任务视图（taskview 图标→desksOpen）、**小组件**（grid→openWidgets）、**搜索**（search→openSearch）、网络测速（wifi）、**铃铛**（`v-if="notifyAvail"`，:101 同款 computed useAppState().isAvailable('notify')）、传输（download）、时钟（HH:MM，10s tick）、`.dde-showdesk` 10px 窄条（minAll→store.minimizeAll()）。
- **GlobalSearchPanel / WidgetsPanel 与 win12/mac 用同一 shell 共享组件**（:49、:53；import :89-92）；globalSearchTick watch 同款；openSearch/openWidgets 先 notify.close()。
- 通知中心内联实现（:56-76），样式 deepin.css:246-258 右侧贴边（top:0 bottom:48px width:380 左圆角）；startPolling/stopPolling/document click 同 Mac。
- DesktopStrip 锚点 `dsk-anchor-deepin`（base.css:633 `bottom:78px`）。
- clickApp 语义同 Mac（explorer 特判此电脑形态；激活应用再点→最小化），但**无 bounce 动画**（DDE 无弹跳）。
- ⚠️ `onMounted/onBeforeUnmount` 正常（清 timer/轮询/监听），无 MacDock 那种空钩子。

### 8. DeepinLauncher.vue（108 行）
emits：`close`。无 props。DDE 25 全屏启动器：`.dl-bg`（壁纸模糊 blur(36px) brightness(0.62) 垫底）+ `.dl-veil` + 顶部搜索（autofocus、Escape 关）+ 左 150px 分类栏 + 7 列网格 + 底部（版本「CloudPan 25」/用户信息/锁定·注销·重新启动圆钮）。
- 分类：all/pinned（`a.pinned`）/office/media/system；`catIds` 硬编码：office=[officeeditor,notepad,explorer]、media=[mediacenter,mediaviewer,picasa,**music**]、system=[settings,terminal,calculator,admin,appcenter,shared,recycle]。⚠️ **'music' 不是应用 id**（stores/apps.ts:43 为 'musicplayer'），影音分类永远匹配不到音乐播放器（见疑点）。
- `allApps = [...visibleApps(), TRASH]`，展示时过滤 thispc；kw 名称包含过滤；空结果显示「没有匹配…」；launch 后 emit close。
- z-index 9500（deepin.css:113），高于 GlobalSearchPanel/WidgetsPanel 的 7500。

### 9. DeepinWindowFrame.vue（44 行）——特别要求 5
props：`{ win: WinState }`。同用 useWindowChrome（多解构 `snapFly/flyEnter/flyLeave`）。
- `.dde-titlebar` 40px：标题 `.dde-title` **居中、无应用图标**（max-width calc(100%-160px)）；`.win-tb-actions` Teleport 注入（deepin.css:235 绝对定位 right:138px，贴在 3×46px 控制钮左侧，注释解释标题仍 flex 居中不受影响）；`.dde-ctrls` 绝对定位右侧（min/max/close 用 **AppIcon**（min/max/close 名称），close hover 纯红 var(--danger-close)=#FF0000，deepin.css:232）。
- **有 SnapFlyout**（:20，`v-if="snapFly"` @keep/@leave→flyEnter/flyLeave）——与 Win 一致、与 Mac 不同。
- 8 向 resize、entering 340ms 同款。
- 窗口外观（deepin.css:177-210）：radius 12、白底（暗 #282828）、几何过渡 0.18s、聚焦边框 rgba(31,110,231,0.55)、最小化飞向底部（scale 0.12+46vh）。

### 10. deepin.css（408 行）——特别要求 3、6
- 文件头注释：按 2026-09 对 dde-shell/treeland/dde-launcher 源码调研还原的布局清单。
- `html.theme-deepin` 变量（:13-32）：--shell-top:0px / bottom:48px；--font-ui（思源/Noto CJK/Deepin Sans 栈）；--theme-1/--theme-2 = #1F6EE7（DDE 25 默认活动色）；radius 5 档；--shadow-window/-foc；--danger-close:#FF0000（treeland 关闭 hover 纯红）、--badge-red:#f04438。
- **深色模式**：:33 `.theme-deepin.dark { --theme-1:#3d8bff; --theme-2:#3d8bff }`（暗色提亮 accent，mac.css 无对应）；taskbar/dd-app/tip/window/titlebar/notify 均有 .dark 覆写（窗口 :195-196 两种 dark 位置）。
- **`.dde-tb-center` clip-path 溢出修复：在位** ✓（:55-60）：`flex:1; display:flex; align-items:center; justify-content:center; gap:2px; min-width:0; clip-path: inset(-140px 0 0 0);` 注释说明「应用过多时 flex 居中会让内容溢出盒子、盖住左启动器与右托盘按钮，clip-path 把绘制与命中裁回自身盒子（负上边距保留图标上方的悬浮提示）」——负 top 140px 恰为容纳 tip（bottom:52px 起）。
- 任务栏（:36-110）：48px fixed z-5000，Crystal 磨砂 blur(30px)；tb-launcher 58px；dd-app 40px 白块 hover（图标不缩放，DDE 语言）；运行药丸 8×2px（multi 14px）；tb-right 托盘；showdesk 10px 窄条带左边线。
- 启动器（:113-174）：z-9500；dl-search 380px 胶囊；dl-rail 150px；dl-grid 7 列。
- 窗口/标题栏（:177-235）：如上。
- 桌面图标（:238-243）：仅覆写 bottom（`calc(var(--shell-bottom)+18px)`），布局继承 base.css 左上网格；选中态蓝。
- 通知中心（:246-258）：右侧贴边 380px。
- 登录/锁屏（:261-334）：左 40% 时钟 / 右 60% 用户区（:275 注释：用户区必须 align-items:center，flex-start 会让 120px 头像与 220px 输入框中心错开 50px）；dde-ctrls-br/dde-round-btn/dde-logo-bl。
- 开机（:337-352）、应用内滚动条/side-item 覆写（:355-359）、渐变壁纸 5 个（:362-396）、窄屏（:400-408：≤960 中区左对齐可滚动、launcher 46px；≤640 launcher 40px、dd-app margin 收窄）。

---

## 四、与 win12 主题的结构对照（特别要求 5、6 补充）

### 共享 shell/ 组件复用情况
两套主题都大量复用 shell/ 共享件，与 win12 完全一致的部分：
- **窗口框架三件套**：useWindowChrome（几何/拖拽/缩放/最小化/tbActions teleport）、SnapFlyout（仅 win12/deepin）、appComponent（registry）。
- **桌面挂同一批**：WeatherWidget、ContextMenu、DialogHost、AltTabSwitcher、HotkeysHelp、CommandPalette、TransferPanel、useShellHotkeys。
- **面板**：GlobalSearchPanel（z-7500）、WidgetsPanel（z-7500）、DesktopStrip、WindowPeek——mac/Deepin/win12 三方共用。
- win12 独有：WinStartMenu、WinTaskBar、WinControl、WinDateBox、WinSearchWin、WinWidgets + widgets/（CalendarCard/ClockCard/WxCard）——mac/Deepin 没有对应物（Launchpad/启动器替代开始菜单；Dock/任务栏替代 TaskBar；通知中心各自内联实现，未用 WinWidgets）。

### 对照表（关键差异）
| 维度 | win12 | macos | deepin |
|---|---|---|---|
| geometry | 0/50 | 24/78 | 0/48 |
| 顶部 | 无（0px） | 24px 菜单栏 MacMenuBar | 无 |
| 底部 | 浮动 dock（WinTaskBar，z 高） | Dock 悬浮放大（JS 高斯） | 全宽 48px 任务栏=Dock |
| caption | right | left（红绿灯） | right |
| snapEdges | true | **false** | true |
| WindowFrame SnapFlyout | 有 | **无** | 有 |
| 标题栏 | 38px、左图标+标题、内联 SVG 钮 | 28px、左红绿灯、无图标 | 40px、居中标题无图标、AppIcon 钮 |
| 搜索入口 | WinSearchWin（独立窗口） | 菜单栏→GlobalSearchPanel | 托盘→GlobalSearchPanel |
| 小组件 | WinWidgets 面板+桌面 cards | 菜单栏图标→WidgetsPanel | 托盘图标→WidgetsPanel |
| 通知中心 | （win12 自有实现） | 内联（菜单栏右下） | 内联（右侧贴边） |
| 应用启动器 | WinStartMenu | MacLaunchpad（5 列，含 settings） | DeepinLauncher（全屏 7 列+分类栏） |
| 锁屏/登录 | WinLock/WinLogin | MacLock/MacLogin（无卡片浮层） | DeepinLock/DeepinLogin（40/60 分栏） |
| Boot | WinBoot（9.8KB，复杂） | 36 行简单进度条 | 42 行带阶段文案 |

### mobile.css 对两套主题的覆盖（特别要求 6）
`html[data-mobile]` 由 stores/viewport 维护（窄屏或手动开启），main.ts:8-12 保证 mobile.css 在主题 CSS **之后**加载以覆盖。覆盖到 mac/deepin 的规则：
- `.desktop-icons` bottom = calc(var(--shell-bottom)+14px+safe-area-inset-bottom)（两主题通用，mac.css/deepin.css 的 top/bottom 覆写会被其 bottom 覆盖）
- `.notify-panel` 宽度：通用 360 + `.theme-deepin .notify-panel` 380 + `.theme-macos .notify-panel` 360（显式两条）
- `.wx-widget { display:none }`——天气卡手机布局隐藏
- `.win-ctrl, .mac-ctrl, .dde-ctrl { min-width/min-height:44px }`——dde-ctrl 生效；**`.mac-ctrl` 是死选择器**（全库无任何组件使用该类，Mac 控制钮是 `.tl`）
- `.dock-app { min-width:44px }`（mac Dock 生效）
- `.win-resize { display:none }`（三主题通用，触屏不缩放）
- `.desk-icon { width:88px }`（通用）
- win12 专属（titlebar 48px、w12-dockbox 等）与两主题无关。
mac.css/deepin.css 自带的 @media 960/640 是**视口宽**断点（桌面窄窗也生效），与 data-mobile 机制互补。

---

## 五、组内调用关系图（文字）

```
registry.ts ─静态─> macos/index.ts ──> Mac{Boot,Login,Register,Lock,Desktop,WindowFrame} + mac.css
        │            │                    │ MacDesktop ─> MacMenuBar / MacDock / MacLaunchpad / WeatherWidget
        │            │                    │              └ MacWindowFrame ─> useWindowChrome + appComponent
        │            │                    │ MacMenuBar ──> GlobalSearchPanel / WidgetsPanel / DesktopStrip / notify / appstate
        │            │                    │ MacDock ────> WindowPeek / visibleApps / contextMenu
        │            └──> wallpapers.ts（WALLPAPERS）
        └─静态─> deepin/index.ts ─> Deepin{Boot,Lock,Login,Register,Desktop,WindowFrame} + deepin.css
                     │                │ DeepinDesktop ─> DeepinDock / DeepinLauncher / WeatherWidget
                     │                │              └ DeepinWindowFrame ─> useWindowChrome(+SnapFlyout)
                     │                │ DeepinDock ──> GlobalSearchPanel / WidgetsPanel / DesktopStrip / notify / appstate
                     └──> wallpapers.ts
消费链：router ─> ShellHost(screen) ─> resolveTheme(osTheme)[screen]；
        stores/windows(themeGeometry) + useWindowChrome(几何/贴边) + session(applyTheme/rootClass)
```
两套主题之间**零相互依赖**；与 win12 也无相互依赖，仅共享 shell/、stores/、base.css、registry。

---

## 六、改动痕迹（代码内证据）

1. deepin.css 头注释引用「2026-09 调研 dde-shell/treeland/dde-launcher」——DDE 布局是按上游源码重做的版本。
2. deepin.css:55-60 clip-path 修复带完整因果注释（溢出盖住启动器/托盘→裁回盒子），是后补的 bugfix。
3. mac.css/deepin.css 的 `--danger-close`/`--badge-red` 变量注释「集中管理不散落字面量」——曾有过字面量散落，后重构。
4. MacDesktop/DeepinDesktop 注释「B8 虚拟桌面条」（DesktopStrip 锚点）——功能批次编号痕迹。
5. windows/index.ts:11-24 存在异常缩进（整块多缩进两格）——编辑遗留（win12 文件，仅记录）。
6. mobile.css:63 `.mac-ctrl` 选择器暗示 mac 控制钮类名曾为 .mac-ctrl，后改 .tl（红绿灯），选择器未清理。
7. MacLogin 注释「默认游客登录」与代码默认 'account' 矛盾——登录主次入口曾调整过（注释未同步）。
8. registry.ts 注释提及 imageviewer/birdpaper 下线、v9os 批次 0-3 移植——主题目录外的注册表演进，与两主题无直接耦合。

---

## 七、疑点清单（按严重度）

| # | 位置 | 问题 | 影响 |
|---|---|---|---|
| 1 | MacMenuBar.vue:111 | `w.props?.thispc ? '访达' : '访达'` 三元两分支同值 | 死逻辑；原意可能是区分「访达/此电脑」标签，现 explorer 窗口无论形态都显示「访达」（Deepin 对应处也无此逻辑） |
| 2 | mobile.css:63 | `.mac-ctrl` 死选择器（全库无此类的元素） | mac 红绿灯（.tl 12px）在移动布局下**不会**被提到 44px 触控标准；不过红绿灯本就 hover 才显字形，实际触控目标偏小 |
| 3 | DeepinLauncher.vue:80 | catIds.media 含 `'music'`，实际应用 id 为 `'musicplayer'`（stores/apps.ts:43） | 「影音」分类永远列不出音乐播放器（软失效，不报错） |
| 4 | MacLogin.vue:2-3 vs :67 | 注释「默认游客登录」与代码 `mode=ref('account')` 矛盾 | 仅文档性问题；代码行为（默认账号）与 :66 注释一致 |
| 5 | MacDesktop.vue:77,82 / DeepinDesktop.vue:75,80 | 'cp-close-window' 监听器 onMounted 注册、空 onBeforeUnmount 不移除 | 主题切换/登出重进桌面会累积重复监听（store 为全局 Pinia，行为幂等但属泄漏） |
| 6 | MacLock.vue:42 | 锁屏日期无年份（`M月D日 星期X`），MacLogin/Register/DeepinLock 均带年 | 不一致；跨年时锁屏无法区分年份（低影响） |
| 7 | MacDock.vue:117-118 | 空 onMounted/onBeforeUnmount | 死代码 |
| 8 | MacLaunchpad vs MacDock | Launchpad 列表含 settings（只滤 recycle），Dock 滤掉 settings | 入口策略不一致，疑非有意（settings 仍可从 logo 菜单/时钟进入） |
| 9 | MacRegister.vue:54 / DeepinRegister.vue:62 | 注册成功用 `location.hash = '#/desktop'` 而非 router.replace | hash 路由下可用，但与登录页的 router.replace 不一致；触发整路由栈行为差异 |
| 10 | MacMenuBar.vue:93 / DeepinDock.vue:101 | computed 内调用 `useAppState()` | 每次求值重新取 store；功能正常，写法非常规 |
| 11 | MacLogin.vue:98,117 / DeepinLogin.vue:101,120 | api/modules 与 usePasswordLogin 用动态 import，而同文件其余依赖静态 | 疑为规避循环依赖；无功能问题但风格分裂 |
| 12 | deepin.css | 无 `.dark body` 背景覆写（mac.css:26 有 #0d0d12；base.css:110 全局 .dark body #0a0e1a） | Deepin 暗色机身底色走全局值，与 mac 不同——可能是有意（DDE 暗色近黑）但无注释说明 |

### 核验通过的特别要求项（无问题）
- ✓ 两 index.ts 完整实现 ThemeDef 并登记 registry.THEMES；geometry 与 CSS --shell-* 完全一致（24/78、0/48）。
- ✓ MacMenuBar：Spotlight 接 shell/GlobalSearchPanel（含 Ctrl/⌘+K tick）；小组件接 shell/WidgetsPanel；铃铛 `v-if` notifyAvail = appstate.isAvailable('notify')。
- ✓ DeepinDock：托盘搜索/小组件入口同在（同一批 shell 组件）；deepin.css `.dde-tb-center` clip-path 溢出修复在位（:57-60）。
- ✓ WeatherWidget 在两桌面均挂载于 .desktop-icons 之后、窗口 TransitionGroup 之前，无 z-index（窗口以 w.z 内联 z-index 压在其上；手机布局由 mobile.css 隐藏）。
- ✓ MacWindowFrame/DeepinWindowFrame 与 WinWindowFrame 差异已核（见第四节）。
- ✓ 壁纸清单：mac 4 照片+5 渐变、Deepin 4 照片+5 渐变，照片文件均存在于 web/public/wallpapers/。

（完）