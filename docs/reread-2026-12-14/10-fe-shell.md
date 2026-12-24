# CloudPan 前端重读报告 · shell 层 + 传输 store（10-fe-shell）

- 重读日期：2026-12-14；依据：本地镜像磁盘文件（唯一事实来源，未参考 AGENTS.md 描述推断代码）。
- 范围：`web/src/shell/` 全部 21 个文件 + `web/src/stores/transfer.ts` + `transfer.spec.ts`，共 24 个文件，全部完整读完（含分段补读）。
- 方法：read 全文 + grep 交叉验证调用方/被调用方（router、themes、apps、stores）。

---

## 一、逐文件详解

### 1. web/src/shell/ShellHost.vue（119 行）
- **职责**：外壳宿主。路由四身份页（Boot/Login/Register/Desktop）统一挂本组件，按主题解析具体外壳组件；负责数据门就绪前的 veil 过渡幕、壁纸定时轮换、权限加载失败降级横幅。
- **对外接口**：props `{ screen: 'Boot'|'Login'|'Register'|'Desktop' }`（router/index.ts:9-12 传入）；无 emits。
- **依赖/被依赖**：router/index.ts 四个路由；`resolveTheme(session.osTheme)` 得 `theme[screen]` 组件；`ensureBootData`/`isBootDataReady`（boot 数据门）；`settingsApi`（wallpaper_rotate_min、wallpaper_my）；`usePwaShell.pwaDesktopStart/Stop`；`themes/registry.preloadApps`；`useAppState`；DialogHost（仅非 Desktop 屏挂载，桌面三主题自挂避免双挂）。被依赖：仅 router。
- **关键逻辑**：
  - `watch(screen, immediate)`：Desktop 且有 token → veil=true，`await ensureBootData()`，失败 veil=false + `router.replace('/login')`；成功 veil=false + `startRotate()` + `pwaDesktopStart()` + `preloadApps()`（空闲预热应用 chunk）。非 Desktop → veil=false + stopRotate + pwaDesktopStop。`onBeforeUnmount` 兜底再停一轮（防异常卸载漏停）。
  - `retryAppState()`（:38-44）：权限清单重试**必须直接 `appstate.load()`**——`ensureBootData()` 按身份去重（loadedFor 已置位）会直接返回 true 不重新请求 /apps。这是注释里明写的坑。
  - `startRotate()`（:49-69）：读 `wallpaper_rotate_min`（分钟，0=关）与 `wallpaper_my`；池 = 当前主题内置 wallpapers.key + 管理员目录 `ext:url` + 我的壁纸 `ext:url`；过滤当前 wallpaper 后随机 `session.setWallpaper`；`setInterval(min*60000)`。
  - 模板：veil 过渡幕（防 visibleApps 图标先缺后补闪现）→ `<component :is="theme[screen]"/>`；`appstate.loadFailed` 时降级横幅（「功能权限加载失败…入口显隐可能与实际权限不一致」+ 重试按钮）。样式 z9999（veil）/z9600（横幅）。
- **异常点**：无明显 bug。/office、/s/:token、/app/:app 不走本组件（router 直挂 SharePage/OfficePage/StandaloneApp 懒加载）。

### 2. web/src/shell/useWindowChrome.ts（216 行）
- **职责**：窗口框架共享行为（三主题 WindowFrame 复用）：定位/最大化样式、Pointer Events 拖拽、八向缩放、Aero Snap 贴边分屏 + 幽灵预览、Snap Layouts flyout 计时、方向性最小化 CSS 变量。
- **对外接口**：`export const TITLEBAR_ACTIONS: InjectionKey<Ref<HTMLElement|null>>`（:13，标题栏应用操作区挂载点）；`useWindowChrome(w: WinState)` 返回 `{ style, focusWin, minimize, toggleMax, close, onTitlebarDown, onResizeDown, tbActions, snapFly, flyEnter, flyLeave }`。
- **依赖/被依赖**：`stores/windows`（setRect/focus/toggleMax/minimize/close）、`stores/session`（osTheme）、`themes/registry.resolveTheme`（geometry/snapEdges 是窗口几何唯一事实来源）、`utils/mobile.isMobileLayout`。被依赖：MacWindowFrame.vue:27/32、DeepinWindowFrame.vue:28/35、WinWindowFrame.vue（:style="style" + snapFly/flyEnter/flyLeave）、StandaloneApp.vue:77（只 import TITLEBAR_ACTIONS）；消费方 OfficeEditor.vue:99 等 Teleport 操作按钮。
- **关键逻辑**：
  - `style` computed（:83-96）：maximized → left/top=geometry.left/top、宽高 calc(100vw/100vh−边距)、borderRadius 0；常规 → x/y/w/h。**两种分支都带 `zIndex: w.z`** —— 窗口层叠靠显式 z-index（store 的 topZ 计数器，open/focus 时 `++topZ`，stores/windows.ts:96/143/195）。「无 z-index 靠 DOM 顺序」的说法**不属实**。
  - `minFlyVars()`（:99-102）：A11 方向性最小化，把 store 算好的 `w.minDx/minDy` 挂成 `--min-dx/--min-dy` CSS 变量（win-min-out/in 动画 translate 引用）。
  - **Aero Snap 幽灵预览**（:23-70）：模块级单例 `snapGhost` div（`.win-snap-ghost`，body 挂一次全窗口共用）；`SNAP_M=8` 阈值预览与真实吸附共用；`snapTarget(g,cx,cy)` 判边：顶边→最大化矩形、底边→下半屏、左/右→半屏。`updateSnapGhost` 拖拽中实时画目标区域半透明预览，`hideSnapGhost` 松手/离开隐藏。
  - `onTitlebarDown`（:114-168）：仅左键；手机布局禁拖（窗口铺满防拖丢）；preventDefault 接管触屏滚动；移动阈值 3px；从最大化拖出→`toggleMax` + 以光标居中重定位（clamp 到工作区）；常规拖拽钳制 `KEEP_VISIBLE_X=120`/`KEEP_VISIBLE_Y=40`（横向至少留 120px、标题栏不越工作区底，防拖丢）；snapEdges 开启时每次 move 更新幽灵。onUp：清监听、隐藏幽灵；命中 snapTarget → 顶边先存 `w.prev` 再 `w.maximized=true`，其余 setRect 到目标矩形。
  - `onResizeDown(dir)`（:170-200）：stopPropagation；手机布局禁用；`minW = Math.min(360, innerWidth-24)`（注释：最小宽不能大于视口，否则窄屏/平板分屏拖拽把窗口顶出屏）、最小高 240；dir 含 e/s/w/n 分别改宽高，w/n 同步改 x/y。
  - `snapFly` flyout（:202-213）：悬停最大化按钮 400ms 唤出、离开 350ms 收起（仅 snapEdges 主题且非手机）。
- **异常点**：拖拽/缩放用 document 级 pointermove/up/cancel 监听，组件卸载中途不会自动清理（极端情况下拖拽中卸载窗口会残留监听，onUp 引用已卸载的 store 调用——实际风险低）。`.win-dragging` class 加在 `closest('.window')` 根上，若模板结构变化会静默失效。

### 3. web/src/shell/useGlobalSearch.ts（194 行）
- **职责**：全局搜索逻辑 composable（从 themes/windows/WinSearchWin.vue 原样抽出，三主题共用；只搬逻辑不含外观——win12 用 w12-* 模板+位图图标，mac/deepin 用 GlobalSearchPanel 主题中立外观）。
- **对外接口**：`export type SearchFile = SearchHit`（唯一一份定义，直接用后端命中类型）；`export interface SearchSel { kind:'file'|'app'; item:any; idx:number }`；`export const SETTINGS_AREAS`（设置页深链：person/account/shares/offline/about，各带 kws 关键词）；`useGlobalSearch(handlers: { inputEl?: Ref<HTMLInputElement|undefined>; onClose?: ()=>void })` 返回状态 `{kw,tab,tabs,q,sel,appHits,settingsHits,shownFiles,fileHits,recentHits,searching,recentLoading,isFileTab,canOffline}` + 动作 `{onInput,loadRecent,selFile,openApp,openSettings,openWeb,openSel,copyPath,focusInput}`。
- **依赖/被依赖**：`stores/apps.visibleApps/canUseOffline`、`stores/windows`、`stores/session`、`fsApi.globalSearch`、`utils/clipboard.copyText`（HTTP 环境回退 execCommand）、类型 SearchHit。被依赖：GlobalSearchPanel.vue:98、WinSearchWin.vue（win12）、CommandPalette.vue（借 SETTINGS_AREAS 与 SearchFile 类型）。
- **关键逻辑**：
  - `TABS=['全部','应用','文档','网页','设置','文件夹','照片']`；`FILE_TABS=Set(['全部','文档','文件夹','照片'])`；`DOC_EXTS`（doc/docx/xls/xlsx/ppt/pptx/pdf/txt/md/csv/rtf/wps/epub/mobi/log/json/xml）、`IMG_EXTS`（png/jpg/jpeg/gif/webp/svg/bmp/ico/heic/tif/tiff/avif）。
  - 数据流：无关键词 → `loadRecent()`（`fsApi.globalSearch('','browse')` 一次性，slice(0,60)，recentSeq 防竞态，自动选中首条出详情）；有关键词 → `onInput()` 防抖 **350ms** 后 `fsApi.globalSearch(v)`，slice(0,30)，命中后文件页签自动选中首条；catch→[]。
  - `shownFiles`：按 tab 过滤（文档=DOC_EXTS、照片=IMG_EXTS、文件夹=isDir）。`settingsHits`：非管理员滤掉 person、无离线功能滤掉 offline，按 name/kws 匹配。`appHits`：initial 取 `visibleApps()`（注释：watch(q) 不触发 mount，故初始就要有值），按 name/id 过滤。
  - 动作：`openApp`（explorer 特设标题「文件资源管理器」、settings 特例、其余 `store.open(a.id)`）；`openSettings`（`store.open('settings',{tab:area.id})`）；`openWeb`（**硬编码百度** `https://www.baidu.com/s?wd=`，经内置浏览器 app 打开）；`openSel`（`store.open('explorer',{policyId:f.policyId,path:f.path},{title:name,icon:'explorer',w:1000,h:640})`）；`copyPath`（copyText）。每个动作后 `handlers.onClose?.()` 收面板。
  - `onMounted`：focusInput + loadRecent（预取浏览源，不输词点页签立即可见）。
- **policyId 类型核实（特别要求 6）**：`SearchHit.policyId: number`（api/modules.ts:96-98，extends FileItem）——**是 number**，openSel/openSel 链路全程 number，无字符串化。✓
- **异常点**：`appHits` 在 `visibleApps()` 变化时不自动更新（仅初始化一次）；网页搜索写死百度。

### 4. web/src/shell/useShellHotkeys.ts（159 行）
- **职责**：桌面全局快捷键：Alt+Tab 状态机（按住连续按循环、松开落定、Esc 取消）、Win/⌘+方向键分屏四连、Ctrl/⌘+K 命令面板、Alt+Ctrl+PageUp/Down 虚拟桌面、?/F1 快捷键帮助。
- **对外接口**：`useShellHotkeys()` 返回 `{altTab, altTabIdx, tabWins, pickWin, closeAltTab, helpOpen, closeHelp}`（三主题桌面挂载：WinDesktop.vue:63、MacDesktop.vue:64、DeepinDesktop.vue:62）。
- **依赖/被依赖**：`stores/windows`（wins/activeId/focus/snapTo/toggleMax/minimize/cycleDesktop）、`hotkeys.ts`（registerHotkey/actions/paletteTick）、`utils/mobile.isMobileLayout`。被依赖：三个 Desktop 组件。
- **关键逻辑**：
  - Alt+Tab（:40-53 补读）：`cycle(back)` 在 tabWins（冻结快照）内 `(idx±1+len)%len` 循环并 `store.focus`；`cancelAltTab`（Esc）→ 落定到 `tabWins[0]`（当前窗）；`pickWin(id)` → focus + 关闭。
  - `snapCombo = (e) => (e.metaKey || (e.ctrlKey && e.altKey)) && !e.shiftKey`（:56-57，Win/⌘ 或备用 Ctrl+Alt）；`snap()`（:58-68）：←/→ snapTo L/R；↑ 未最大化→toggleMax；↓ 最大化→toggleMax 否则 minimize。手机布局跳过。
  - 注册表条目与速查表同源（:70-121）：alttab（manual:true，match `Tab && (altKey||metaKey) && !ctrlKey`）、snap-l/r/max/min（run:snap）、search（Ctrl/⌘+K → **`paletteTick.value++`**，:102）、desk-prev/next（Alt+Ctrl+PageUp/Down → cycleDesktop(±1)）、help（?/F1 → toggle helpOpen）。`reg()` 收集 unregisterers 供卸载。
  - 分发（:123-145）：onKey 先处理 Alt+Tab（含 altTab 态内 Esc/←→），再通用分发：首条 match 且 `!manual`、输入框聚焦时跳过 `!allowInField` 的项，preventDefault+run；onKeyUp 松 Alt/Meta/Control → closeAltTab（落定）。
- **异常点**：**:19 注释称 Ctrl/⌘+K 是 `globalSearchTick` 信号，实际代码 :102 递增的是 `paletteTick`——注释陈旧**；且 `globalSearchTick` 全仓无任何写入方（见疑点列表 #1）。Alt+Tab 的 `tabWins` 是打开瞬间的冻结快照，快照后新开的窗口不参与本轮循环（设计如此）。

### 5. web/src/shell/usePasswordLogin.ts（24 行）
- **职责**：带两步验证的登录流程封装。
- **对外接口**：`loginWithSecondFactor(username, password)` → Promise。
- **依赖/被依赖**：`authApi.login`、`useUiDialog().prompt`。被依赖：WinLogin.vue:148、MacLogin.vue:122、DeepinLogin.vue:120（均动态 import）。
- **关键逻辑**：`authApi.login(u,p)` → 若 `res.needTotp` 循环：`useUiDialog().prompt` 要 6 位码/恢复码 → 再 `authApi.login(u,p,code.trim())`；用户取消 → `throw Error('已取消两步验证，未登录')`。注释（:18）：错误码与错误口令返回同形响应，防用户名枚举。
- **异常点**：无。极小极干净。

### 6. web/src/shell/usePwaShell.ts（64 行）
- **职责**：PWA/移动端桌面启动钩子：SW 通知打开面板、 drains 分享收集箱、重订阅推送、恢复 OCR 队列、自动备份循环。
- **对外接口**：`pwaDesktopStart()` / `pwaDesktopStop()`。被依赖：ShellHost.vue（watch screen=Desktop 启/停 + onBeforeUnmount 兜底）。
- **依赖/被依赖**：SW message、`notify.openPanel`、`firstLocalPolicyId()`（fsApi.policies 找 type==='local' 或第一个，id||0）、`drainShareInbox`、`resubscribePush`、`resumeOcrQueue`、`startBackupLoop`、`runBackup`→`transfer.addFiles`。
- **关键逻辑**：模块级 `bootstrapped` 防重入；`swMsgBound` 保证 'cp-notify-open' 监听只绑一次；start 流程全异步：drainShareInbox（回调 transfer.addFiles + toast）→ resubscribePush → resumeOcrQueue → startBackupLoop(条件 `location.hash.startsWith('#/desktop')`，runBackup → addFiles + toast BACKUP_DIR)。stop：clearInterval(backupTimer) + bootstrapped=false。
- **异常点**：`backupTimer`/`bootstrapped`/`swMsgBound` 是模块级变量，多实例挂载共享（与 ShellHost 单实例前提一致）；备份上传**不带 strategy 参数** → 走全局默认（符合 zcode 计划「PWA/相册备份不弹窗直接用全局默认」）。

### 7. web/src/shell/hotkeys.ts（55 行）
- **职责**：快捷键注册表（速查表数据与分发行为同源）。
- **对外接口**：`HotkeyAction {id, group, keys, desc, allowInField?, manual?, match, run?}`；`actions` 数组、`allHotkeys()`、`registerHotkey(a)→注销函数`（按 id splice）、`hotkeyGroups()`（按 group 聚合）、`globalSearchTick=ref(0)`（:53）、`paletteTick=ref(0)`（:55）。
- **依赖/被依赖**：被 useShellHotkeys（注册+paletteTick++）、HotkeysHelp（速查表）、WinTaskBar/MacMenuBar/DeepinDock（watch globalSearchTick/paletteTick）、CommandPalette（watch paletteTick）使用。
- **异常点**：**`globalSearchTick` 是死信号**——三个消费方都在 watch 它（WinTaskBar.vue:140/154 还带 `>0` 守卫、MacMenuBar.vue:84/101、DeepinDock.vue:90/107），但全仓没有任何地方对它 `++`（详见疑点 #1）。

### 8. web/src/shell/GlobalSearchPanel.vue（165 行）
- **职责**：mac/deepin 主题的全局搜索面板（主题中立外观渲染 useGlobalSearch 同一份逻辑）。
- **对外接口**：emits `close`；props 无（状态自持）。被依赖：MacMenuBar.vue:44/83、DeepinDock.vue:49/89（searchOpen 控制显隐）。
- **依赖/被依赖**：`useGlobalSearch`（inputEl/onClose 接线，:98）、AppIcon、stores/session（osTheme→fileIcon）、utils/markdown? 否——右侧预览栏纯图标+操作按钮。
- **关键逻辑**：遮罩 `mousedown.self` → emit close；面板 glass、`padding-top:13vh` 居中偏上（z-index 7500，@keyframes gsp-in 弹入）；input v-model=kw @input=onInput；页签组；分区渲染：应用（appHits→openApp）、文件（shownFiles，`sel` 高亮 kind==='file'&&idx===i，小字：无关键词时 policyName、目录显示「文件夹」，click selFile）、设置（settingsHits→openSettings）、网页（kw 时「在浏览器中搜索"kw"」→openWeb）；空态细分（正在搜索…/正在读取文件…/此类型下暂无文件/未找到相关结果/未找到相关应用/未找到相关设置/输入关键词提示）；右侧预览栏 `.gsp-view`（≤620px 隐藏）：选中文件/应用详情 + 打开（openSel）/复制路径（copyPath）。Esc → emit close（onMounted/onBeforeUnmount 挂卸 window keydown）。
- **异常点**：Esc 监听挂在 window 且面板常驻挂载（v-if 由父级控制）——若父级用 v-show 隐藏而非卸载，Esc 仍会触发 close；从使用方看是 v-if 控制，无实际影响。

### 9. web/src/shell/ContextMenu.vue（122 行）
- **职责**：全局右键菜单（A8 原生 popover 顶层堆叠）。
- **对外接口**：无 props/emits；数据源 `useContextMenu()` + `MenuItem` 类型（**stores/ui**，不是 dialog store）。被依赖：WinDesktop.vue:54、MacDesktop.vue:55、DeepinDesktop.vue:53 挂载；Explorer/menus.ts 等经 `ctx.show(x,y,items)` 调起。
- **依赖/被依赖**：stores/ui（useContextMenu：visible/x/y/items/show/hide）、AppIcon。
- **关键逻辑**：`popover="manual"`（注释：auto 的 light-dismiss 会把右键 pointerup 误判为外部点击）；`v-if store.visible`；坐标钳制 x≤innerWidth−230、y≤innerHeight−items.length*34−20；条目：separator/disabled(aria-disabled)/danger/checked('✓ ' 前缀)/icon/AppIcon 16；children 悬停展开 `.ctx-sub` 子菜单（hovered===i 才渲染）；键盘：↑↓ 循环（selectableIndexes 跳分隔/禁用）、Home/End、Enter=run、Esc=hide（:75-104）；`run(item)`：disabled 或有 children 直接 return（父项仅展开），否则 hide 后 onClick；document mousedown → hide；popover `toggle` newState!=='open' → store.hide()（light-dismiss 同步）；`showPopover()` 因缺 transient activation 被拒（NotAllowedError）时 `fallback=true` 退回普通 fixed 渲染（:43-45 注释），功能不受影响；显示后 focus 进菜单保证键盘可用（:55-56）。
- **异常点**：子菜单（children）**无键盘导航**——↑↓ 只在顶层 items 移动，二级项只能鼠标悬停/点击（a11y 缺口）；`y` 钳制按顶层条目数估算高度，长菜单+子菜单可能溢出视口底部（子菜单自身无钳制逻辑）。

### 10. web/src/shell/DialogHost.vue（99 行）
- **职责**：全局对话框 + Toast 宿主（A8 原生 `<dialog>` showModal：顶层堆叠、原生焦点陷阱/Esc/焦点归还，遮罩 ::backdrop，@starting-style 入场动画）。
- **对外接口**：无 props/emits；数据源 `useUiDialog()`（dlg.d：{title,message,kind:'alert'|'confirm'|'prompt',inputValue,okText,cancelText,danger}）与 `useToast()`（toast.list：{id,kind,text}）。被依赖：ShellHost（screen!=='Desktop' 时）、StandaloneApp.vue:57（独立模式无桌面外壳，自带宿主否则 toast/确认框静默丢失）、桌面三主题各自挂载。
- **依赖/被依赖**：stores/dialog（useUiDialog/useToast）、AppIcon。
- **关键逻辑**：`watch(dlg.d, immediate)`：d 置空 → `dlgEl.close()`；否则 nextTick → `showModal()`（重复 open 抛错忽略）；prompt → input focus+select。`onNativeClose`（Esc/原生 close）→ `dlg.cancel()` 把未决对话框按取消落定；`onBackdrop`（target===dlgEl 即点遮罩）→ cancel。模板：alert 无取消按钮；ok 按钮 danger/primary 样式；prompt 输入框 Enter=ok。Toast 列表按 kind 配图标（error→close、success→check、其余 info）。
- **异常点**：无。设计干净，注释明确解释了为何不用自绘遮罩。

### 11. web/src/shell/DesktopStrip.vue（23 行）
- **职责**：B8 虚拟桌面条（三主题 chrome 共用）。
- **对外接口**：无 props/emits；`useDesktops?`/桌面 store（switchDesktop/removeDesktop/addDesktop/currentDesktop/desktops）。被依赖：WinTaskBar.vue:97（desks 面板）、MacMenuBar.vue:41（desksOpen 锚点）、DeepinDock.vue:46（desksOpen 锚点）。
- **关键逻辑**：chips 点击 switchDesktop、on 态高亮 currentDesktop；>1 个桌面时每项带 ×（removeDesktop，title「合并到其他桌面」）；<6 时尾部 ＋（addDesktop）；提示文案「Alt+Ctrl+PageUp / PageDown 切换」。
- **异常点**：无。

### 12. web/src/shell/AltTabSwitcher.vue（22 行）
- **职责**：Alt+Tab 切换器覆盖层（useShellHotkeys 状态机的 UI）。
- **对外接口**：props `{wins: WinState[]; idx: number}`；emits `pick(id)` / `close`。被依赖：WinDesktop.vue:24、MacDesktop.vue:28、DeepinDesktop（对应位置）。
- **关键逻辑**：遮罩 click.self→close；listbox 行=AppIcon 34+窗口标题+minimized 小圆点，sel（===idx）高亮；底部提示「Tab / ← → 切换 · 松开 Alt 确认 · Esc 取消」。
- **异常点**：无。纯展示组件，状态机在 useShellHotkeys。

### 13. web/src/shell/CommandPalette.vue（236 行）
- **职责**：命令面板（Ctrl/⌘+K；Raycast 语义：`>` 前缀=仅动作模式）。
- **对外接口**：无 props/emits；开关信号 `paletteTick`（hotkeys.ts，watch→open=true，:64）；原生 dialog。被依赖：WinDesktop.vue:26、MacDesktop.vue:30、DeepinDesktop.vue:29/49。
- **依赖/被依赖**：paletteTick、SETTINGS_AREAS+SearchFile（useGlobalSearch）、visibleApps/canUseOffline（stores/apps）、useWindows/useSession/useTransfer/useNotify、fsApi（recentList/globalSearch）、ThemeId。
- **关键逻辑**：
  - 打开（watch open）：清空 raw/selIdx/fileHits → showModal → input focus → `fsApi.recentList().slice(0,8)` 作「最近打开」（catch→[]）。
  - `q`=raw trim lower；`actionOnly`=raw.startsWith('>')；`effQ` 去掉 '>'。
  - `buildActions()`（:82-103，打开时按需构建、标签随状态动态）：深/浅色切换（标签随 session.dark 反向）、三主题切换（排除当前，applyOsTheme「本地预览」）、最小化全部、上/下一个虚拟桌面、新建虚拟桌面、锁定屏幕（session.locked=true）、退出登录、传输面板（transfer.panel()）、通知中心（notify.openPanel()）、打开回收站、设置深链（非管理员滤 person、无离线滤 offline，`windows.open('settings',{tab})`）、visibleApps 全部「打开应用：X」。
  - `matchActs`：空词=全量；有词=按 label 包含过滤。
  - 文件搜索（watch q，:112-122）：防抖 **320ms**；actionOnly 或空词→清空；`fsApi.globalSearch(raw.trim())` slice(0,**6**)；catch→[]。
  - `rows` computed（:132-151）：动作组（header「动作 / 应用」，actionOnly 时「动作」且 slice(0,40) 否则 slice(0,9)）+ 网页搜索行（**硬编码百度** `https://www.baidu.com/s?wd=`，:137）+ 文件组（有词=「文件」fileHits / 无词=「最近打开」recents；`fileRow`→`windows.open('explorer',{policyId,path},{title,icon:'explorer',w:1000,h:640})`）。
  - 键盘（:153-183）：runnableIndexes 排除 header 行；watch rows 保证 selIdx 永远落在可执行行（无行→−1）；↑↓ 循环+scrollSel（`.cpal-row.sel` scrollIntoView nearest）；Enter→runRow。`runRow`：先 open=false 再 run()（run 里可能开窗口/面板）。遮罩点击关闭；onBeforeUnmount clearTimeout。
  - 样式：原生 dialog 撑满视口、place-items: start center、backdrop 0.45+blur(3px)、@starting-style、面板 margin-top 12vh、min(660px,92vw)。
- **异常点**：动作匹配只查 label 不查 sub/desc（搜「深色」能中「切换到深色模式」，但搜「传输」只能中「传输面板」——sub 字段不参与）；网页搜索同样写死百度。

### 14. web/src/shell/SnapFlyout.vue（38 行）
- **职责**：Aero Snap 布局 flyout（悬停最大化按钮唤出的四象限+左右半屏面板）。
- **对外接口**：props `winId: number`；emits `keep` / `leave`（鼠标进出父级 flyEnter/flyLeave 计时区）。被依赖：WinWindowFrame.vue:34/43（`v-if="snapFly"`，@keep/@leave）、DeepinWindowFrame.vue:20/29。**macOS 主题不用**（snapEdges 关闭）。
- **关键逻辑**：L/R 半屏按钮 + TL/TR/BL/BR 四象限（数组 v-for，内联定位样式）；`pick(z)` → `store.snapTo(winId, z)` + emit('leave') 收起。
- **异常点**：无。

### 15. web/src/shell/WindowPeek.vue（22 行）
- **职责**：任务栏/Dock 悬停窗口预览卡。
- **对外接口**：props `wins: WinState[]`；无 emits（直接调 store）。被依赖：WinTaskBar.vue:37（`:wins="[w]"`）、MacDock.vue:14/25、DeepinDock.vue:17/25。
- **关键逻辑**：每窗口一行：click → `store.focus(w.id)`（minimized 行显示 ⌄ 提示将还原）；行尾 × → `store.close(w.id)`（stopPropagation 防触发 focus）。
- **异常点**：无。

### 16. web/src/shell/WeatherWidget.vue（127 行）
- **职责**：桌面右上角天气小组件（与日历天气条/WxCard 共享 weather store，城市同步、30min TTL）。
- **对外接口**：无 props/emits。被依赖：WinDesktop.vue:14、MacDesktop.vue:14、DeepinDesktop.vue:14（三主题都挂）。
- **依赖/被依赖**：`stores/weather`（city/status/current/days/refresh/setCity/load/err）、`utils/weather.CITIES`（硬编码城市表）、AppIcon。
- **关键逻辑**：`picked` ref 与 `store.city` 双向 watch（外部改如 WxCard→同步下拉；本组件改→setCity 落库，:51-54）；`aqiLabel`（<0→''；≤50 优/≤100 良/≤150 轻度/≤200 中度/≤300 重度/严重）与 `aqiColor`（#34c759/#ffd60a/#ff9500/#ff3b30/#af52de/#7d2a2a）阈值一致；`status==='ok'` 才渲染主体（当前图标/温度/最高最低/描述/风/湿度/AQI 徽章 + 5 日预报行：label/icon/降水概率%/lo~hi°），否则 fallback（error 显示 store.err+重试按钮，否则「获取中…」）；onMounted `store.load()`；根元素 mousedown/contextmenu/click `.stop`（防桌面右键菜单/拖拽穿透）。样式：absolute top `calc(var(--shell-top)+12px)` right 12、300px、深色玻璃（win12 浅色覆写在 win.css，:80 注释）。
- **异常点**：CITIES 表硬编码于 utils/weather（无自定义城市入口，属产品取舍）。

### 17. web/src/shell/WidgetsPanel.vue（180 行）
- **职责**：桌面小组件面板（三栏：复用时钟/日历/天气卡 + 存储/配额 + 传输任务/收藏）。
- **对外接口**：emits `close`。被依赖：MacMenuBar+DeepinDock（组件入口按钮，desksOpen/小组件按钮打开）。
- **依赖/被依赖**：**复用 themes/windows/widgets 的 ClockCard/CalendarCard/WxCard（三主题同源，:64-66）**；fsApi（policyList drives、starList 收藏）、useTransfer、useSession、useWindows。
- **关键逻辑**：遮罩 mousedown.self→close、头部「小组件」+✕；三栏 ≤640px 纵排。存储卡：`drives`（policyList 的 usageBytes 相对**最大盘**归一条，`_pct=max(3,round(usage/max*100))`）+ 我的配额 `quotaPct`（group.quotaMB；`!q||q<0`（不限量）→ 4% 装饰细条；否则 usedBytes/(q*1048576)）+ `quotaText`（已用/配额 GB 或「不限量」）+ fmtBytes。传输卡：`activeCount` 徽章「N 进行中」、tasks.slice(0,3) 名称+`taskState(status)`+进度条（error 红）、>3 显示「还有 N 个任务…」、click openTasks → `store.open('tasks',null,{title:'任务中心',icon:'tasks',w:780,h:580})`。收藏卡：`stars.slice(0,5)`（★+名称，title=path），click openStar → 取 `path.slice(0, lastIndexOf('/'))||'/'` 作父目录 `store.open('explorer',{policyId,path:parent},…)` + close；空态提示「暂无收藏（资源管理器右键「收藏到快速访问」）」。onMounted 拉数据全部 catch 静默（离线忽略）；Esc→close。样式：亮卡片深底（.wg-card 同时作用复用卡与自建卡，:154-156 注释解释 scope 机制）。
- **异常点**：**`taskState` 映射表（:110-113 附近）没有 `'skipped'` 分支**——zcode WIP 给 transfer store 加了 skipped 状态，TransferPanel 已适配，本文件漏了：skipped 任务在小组件面板会落入 `|| s` 兜底、直接显示英文原文 "skipped"（见疑点 #2）。

### 18. web/src/shell/OfficePage.vue（348 行）
- **职责**：/office 与 /s/:token/office 整页 ONLYOFFICE DocsAPI 在线编辑器（Cloudreve 分享模式同款），含协作状态轮询、文档更新横幅、本地盘文件分享对话框。
- **对外接口**：无 props/emits（路由页组件）；query 参数：`policyId&path` 或 `shareId&rel`（登录态），或 `path&st`（分享态）+ `mode=edit|view`；router/index.ts:15-16 挂载。
- **依赖/被依赖**：SharePage（openOfficeEditor 跳 `#/s/{token}/office?path&st`）、route、axios/get、shareApi.create（分享）、copyText、utils/crypto? 否。被依赖：router；SharePage 模板 Office 按钮。
- **关键逻辑**：
  - 顶栏：isPdf?file:office 图标 + title（默认「在线 Office」，init 后取 config.document.title）+ `mode==='view'` 只读徽标 + others.length 绿点协作者徽标（「正在编辑：…」）+ canShare 分享按钮 + 关闭按钮。
  - **路由切换整页重载**（watch route.fullPath → location.reload()，:92-93 注释：编辑器会话绑定 token+path，SPA 内切换必须整页重载避免陈旧会话——与 SharePage 的 token watch 同一手法）。
  - 协作轮询 `pollStatus`（20s，:118-147）：分享态→公开 axios `/s/{token}/office/status`；登录态→`/office/status?qs&sess&mode`；`sessID`=random36 10 位（模块级）；editors 过滤 !me → others；**首帧记 firstMod，之后 modTime 变化 → docUpdated=true（陈旧横幅「文档已被他人更新…刷新以加载最新版本」+ reloadDoc）并 dispatch `cp-refresh-explorer`**（让文件列表 mtime 缓存过期）。心跳失败静默（功能停用/文件被删）。
  - **B13 协作硬锁**：`releaseLock()`（:151-167）——关闭编辑器时主动放锁（fetch keepalive `release=1`；分享态走 /s/{token}/office/status，登录态带 Bearer 走 /office/status），否则要等 90s 心跳 TTL 别人删不掉/改不动；`window.addEventListener('beforeunload', releaseLock)`（:168）+ onBeforeUnmount 移除监听再调一次。
  - 编辑器初始化：`loadScript(documentServer+'/web-apps/apps/api/documents/api.js')`（DocsAPI 已存在则跳过，onerror reject「无法加载 ONLYOFFICE api.js」）→ `loadConfig()`（分享态匿名端点 `/s/{token}/office`，throw r.msg；登录态 `/office/config?qs&mode`）→ `new DocsAPI.DocEditor('cp-office-page', {...config, width/height 100%, events.onError → destroyEditor+errorMsg「编辑器加载失败，请检查 Document Server 状态后重试，或下载文件查看。」})`。
  - `close()`（:237 附近）：destroyEditor → `history.length>2 ? history.back() : location.hash = isShare ? '#/s/'+token : '#/desktop'`。
  - `download()`：分享态 `/api/s/{token}/download?st&path`；shareId → `userShareApi.dlUrl`；否则 `downloadUrl(Number(policyId),[path])`。
  - 分享对话框（本地盘文件，canShare=isLocalAuth&&getToken）：提取码（留空公开，4-6 位）+ 有效期（永久/1/7/30 天）+ 提示「打开分享链接即可在线预览与编辑…编辑保存自动归档版本」；`doShare` → `shareApi.create({policyId:Number(q.policyId),path,password||undefined,expireDays,remainDownloads:0,allowDownload:true,previewEnabled:true,allowEdit:true})` → shareLink=`origin+pathname+#/s/{token}`；`copyLink` → copyText，成功关对话框、失败提示手动 Ctrl+C。
  - `reloadDoc` 包装（:256-259 注释：模板内联裸 location 会被 SFC 编译器当 setup 绑定→undefined，故走脚本函数——与 StandaloneApp goHash 同坑）。
- **异常点**：`pollStatus` 的 docUpdated 依赖 modTime 字符串比较，服务端若返回格式不一致会误报/漏报（低风险）；`firstMod` 是闭包局部变量，整页重载策略下无跨会话污染。

### 19. web/src/shell/SharePage.vue（606 行）
- **职责**：/s/:token 分享落地页：info 展示、提取码门、目录浏览、下载/在线读/Office 编辑/图片预览、加密分享 E2E 客户端解密、转存到网盘、收集模式（匿名回收站式上传）、站点主题化、有效期倒计时、协作「正在编辑」轮询。
- **对外接口**：无 props/emits（路由页）；route.params.token；router/index.ts:13 懒加载。
- **依赖/被依赖**：router、utils/crypto（**encDecryptText/encDecryptBlob**）、utils/markdown renderMD、themes/registry resolveTheme/availableThemes、assets/wallpapers wallpaperClass、api/http getToken、siteApi.publicInfo、AppIcon。被依赖：router；OfficePage（分享态回跳）；被 drainShareInbox/收集箱对端使用（服务端）。
- **关键逻辑（E2E 流程，特别要求 4）**：
  - 加载：onMounted `loadSiteTheme()`（`/site/public` → officeConfigured + theme；theme 合法时切 documentElement rootClass、注入 --accent/--accent-weak，与 session.applyTheme 一致）+ `GET /s/{token}/info`（code!==0 → errMsg「分享不存在或已过期」）；**无提取码（!hasPassword）→ verified=true + loadList + startEditPoll**；有码 → 密码门 UI，`verify()` → `POST /s/{token}/verify {password:pwd}` → stoken + verified + loadList + startEditPoll。
  - 品牌化/倒计时（A10）：brandLogo（siteApi.publicInfo）；expireTimer 每秒 nowTick；expireText：已到期 / 剩余 X 天 Y 小时 / X 小时 Y 分 / Y 分 Z 秒。
  - 列表/浏览：`loadList()`（目录分享 `GET /s/{token}/list?st=`；非目录 items=[]）；目录项 click/dblclick → `openItem`：目录 → currentRel+`loadInto(rel)`（list?st&path 下钻）；文件 → 分派：`!encrypted && OFFICE_DS_EXTS.includes(ext)` → `openOfficeEditor(rel)`（跳 `#/s/{token}/office?path&st`）；`isTextFile`（txt/md）→ `openTextViewer`；`previewEnabled && canPreview`（png/jpg/jpeg/gif/webp/svg/bmp/mp4/webm/mp3/wav/ogg/flac/pdf）→ 加密：`encDecryptBlob(await fetchCipher(rel), pwd, info.encSalt, mimeOf(ext))` → blob URL window.open + **60s 延迟 revoke**（注释：新标签页需要时间接管 blob URL）；明文：window.open raw。
  - **E2E 解密客户端流程**：`fetchCipher(rel)` = `GET /api/s/{token}/raw?st&path` 取**密文文本**；`openTextViewer`：`info.encrypted` → `encDecryptText(cipher, pwd.value, info.encSalt)`（PBKDF2-SHA256 10 万轮派生 + AES-256-CBC 本地解密，utils/crypto.ts:8 ITERATIONS=100000；密钥/提取码不过服务端，服务端只存 encSalt 与密文）；.md → renderMD 进 md-view，.txt → pre 原文；失败显示「读取失败：…」。下载同理：`downloadItem` 加密 → fetchCipher+encDecryptBlob+triggerDownload（a.download 原名，30s revoke）；`downloadCurrent`：加密目录 → 拒绝并提示「加密分享不支持目录打包下载，请逐个文件下载（下载时自动解密）」。**服务端无解密捷径**，符合 AGENTS 红线。
  - 转存（仅登录用户，authed=!!getToken 且 !encrypted 且 !collectOnly）：保存对话框（save axios 实例带 Bearer 拦截器）：/policies 选盘 → /fs/list 目录浏览（面包屑 pickCrumb/pickDir）→ `POST /s/{token}/save?st= {policyId,path,srcPath?}`（srcPath=目录分享下从阅读器发起时当前文件相对路径，防御 typeof string 校验）；成功「已保存到 X」6s 清除。文本文件阅读器另给「存到我的记事本」入口（openSaveDlg(rel)）。
  - 收集模式（collectOnly）：多选 input → `onCollectPick` **依次** `uploadCollected(file)`：匿名 `POST /s/{token}/upload/init {name,size,chunkSize:4<<20}?st=` → 逐片 `PUT /s/{token}/upload/chunk/{sessionId}/{i}`（octet-stream，onUploadProgress→row.pct min 99）→ `POST /s/{token}/upload/complete {sessionId}` → row.done「✓ 已提交」；失败 row.err「✗ msg」。每文件独立进度条，提示「单文件最大 2 GB；多个文件依次上传」。
  - 协作轮询（:463-491）：officeReady&&verified 才跑；目录分享最多前 10 个 Office 文件、单文件分享查 relPath=''；`Promise.all` 并发 `GET /s/{token}/office/status {path,st,sess}`（sessID random36 10 位）→ editors !me → `editing[relPath]='访客、访客'` 绿点徽标；25s 间隔（startEditPoll 先清旧 timer）。
  - 站点主题回落：siteTheme ref 'win12'；wpClass 用 localStorage cp_wallpaper，壁纸不在主题池则回落主题默认（:164-166）。
  - token 切换整页重载（watch route.params.token → location.reload()，:192-196 注释：stoken/verified/轮询是页面级状态，SPA 内切 token 不重挂载会显示旧内容）。
- **异常点**：收集模式上传**不走 transfer 泵**（无重试/退避/断点续传，分片失败即 row.err；匿名端点也无法复用登录态会话——设计取舍但与 AGENTS「上传走 transfer.ts 泵、新上传入口不要自己造轮子」的约定存在张力，值得 lead 关注）；chunkSize 硬编码 4MB 不读 prefs；网页/搜索无关但 openWeb 百度硬编码不在此文件。

### 20. web/src/shell/StandaloneApp.vue（219 行）
- **职责**：#/app/:app 独立应用模式：不经过桌面外壳直接全屏打开单个应用（站点设置 standalone_apps 开关，默认开）。
- **对外接口**：无 props/emits（路由页，router/index.ts:18 懒加载）。
- **依赖/被依赖**：route、appDef（stores/apps）、appComponent（themes/registry）、useAppState、useSession、authApi/appsApi、getToken/setToken/clearToken、TITLEBAR_ACTIONS（useWindowChrome）、DialogHost（自带宿主）、wallpaperClass、AppIcon。被依赖：router；应用组件经 TITLEBAR_ACTIONS Teleport 无感适配两种外壳。
- **关键逻辑**：
  - 拦截页（blockReason/blockHint）四种：独立应用模式已停用（loadPublic 后 site.standaloneApps===false）、应用不存在（!appDef）、未安装（installable 且未装）、功能未开启（feature 门控）。
  - `init()`：loadPublic（/api/site/public，离线静默）→ 停用检查 → `!app` 拦截 → **installable 时先 `appstate.loadInstalled()` 再判断**（:157-159 注释：不先拉 installed=[] 会误判未安装）→ checkAuth()。
  - `checkAuth()`：无 token → 登录卡（极简账号密码 + guestLogin 时游客按钮）；有 token → session.loadMe（失败 clearToken）→ feature 门控：app.feature 且 appsApi.list 中 `!f.allowed` → 拦截「功能未开启」（查询失败不拦截）→ 清 blockReason。
  - `doLogin`/`doGuest` → setToken + loadMe + checkAuth；`logout` → clearToken + 回登录卡；`goHash`（:202-204 注释：**模板内联裸 location 被 SFC 编译器当 setup 绑定→undefined，故走脚本函数**——与 OfficePage reloadDoc 同坑同解法）。
  - 主体：顶栏（app 图标+名称+「独立模式」灰字+ **`.win-tb-actions` 挂载点 ref=tbActions + `provide(TITLEBAR_ACTIONS, tbActions)`（:99-101，与窗口标题栏同一注入键，应用组件无需感知跑在哪种外壳）** + 返回桌面 + 退出）；`<component :is="appComp" :winId="'standalone'" :props="{}"/>`；**DialogHost 自挂（:55-57 注释：独立模式没有桌面外壳挂载，不自挂则应用内所有 toast/确认框静默丢失）**。
  - `watch(appId)` → init（SPA 内切换 app 参数）；onMounted：session.initTheme + loadSite + init。
- **异常点**：appComp 用 `appComponent()`（未知 id 回落 notepad）——但 `!app`（appDef 未注册）已先拦截，回落分支实际不可达（防御性）。winId 恒为 'standalone' 单实例，多开无意义（设计如此）。

### 21. web/src/shell/TransferPanel.vue（103 行）
- **职责**：传输任务面板（glass 浮层）：批量工具条 + 任务列表（进度/速度/状态/单任务操作）。
- **对外接口**：无 props/emits（`transfer.visible` 由 store 控制显隐）。被依赖：WinDesktop.vue:28/56、MacDesktop.vue:32/57、DeepinDesktop.vue:31/55。
- **依赖/被依赖**：useTransfer（tasks/visible/activeCount/totalSpeed/pausedCount/errorCount/finishedCount/pauseAll/resumeAll/retryFailed/clearFinished/pause/resume/retry/cancel/panel）、AppIcon、computed hasPausable。
- **关键逻辑**：
  - 头部：「传输任务 (N)」+ activeCount「进行中」+ totalSpeed「↑ x MB/s」（activeCount>0 且 speed>0 才显示）+ 关闭。
  - **批量工具条（zcode WIP 新增，tasks.length 才显示）**：[全部开始·pausedCount]（disabled=!pausedCount→resumeAll）、[全部暂停]（disabled=!hasPausable→pauseAll；title「合并中的任务不可中断，会自然完成」）、[重试失败·errorCount]（disabled=!errorCount→retryFailed；title「断点续传，不从头」）、[清理完成·finishedCount]（disabled=!finishedCount→clearFinished；title「从列表移除已完成/秒传/跳过的任务」）。`hasPausable`=computed(tasks.some(status queued|hashing|uploading))。
  - 任务行：名称 + 按钮组（暂停 pause：queued|hashing|uploading|merging；继续 resume：paused；重试 retry：error（注释：复用已算哈希与会话断点，续传不从头）；取消 cancel 恒显）+ 进度条 + 状态行。
  - `progressPct`：done|instant|**skipped**→100；progress>0→min(100,round)；无 size→0；否则 uploaded/size。`progressColor`：error→var(--danger)；done|instant→#3fbf6f；**skipped→#8a8f98（注释：跳过=未传输灰色）**；其余蓝渐变。
  - `statusText`：queued「排队中（等待并发槽位）」/hashing「计算校验中...」/uploading「上传中」/merging「服务端合并中...」/paused「已暂停」/done「上传完成」/instant「秒传完成」/**skipped「已跳过（服务器已有相同文件）」**/error→errMsg||「失败」。
  - `fmtSpeed`（MB/KB/B）、`fmt`（GB/MB/KB/B）；uploading|hashing 显示百分比+已传/总量，uploading 且 speed>0 追加速度。
- **异常点**：无逻辑问题；「已跳过」展示完整落实计划 2.4（文案比计划「已跳过（服务器已有）」更细）。

### 22. web/src/shell/UploadOptionsDialog.vue（74 行，zcode WIP 新增）
- **职责**：上传同名策略选择对话框（「上传 N 个文件到 /path」+ 策略下拉 + 开始/取消）。
- **对外接口**：props `{count:number; path:string; shared?:boolean; defaultStrategy?:ConflictStrategy}`；emits `confirm:[ConflictStrategy]` / `cancel:[]`。被依赖：Explorer.vue:287-288、SharedBrowser.vue:41-42。
- **依赖/被依赖**：stores/transfer（ConflictStrategy/CONFLICT_OPTIONS）、原生 dialog（DialogHost 同款 A8 惯例）。
- **关键逻辑**：`strategy` ref 初值 `defaultStrategy||'skip'`；HINTS 三策略说明（skip「大小一致视为已传完整，直接跳过不重复传输；大小不同仍会覆盖」/overwrite「替换旧文件（旧版自动归档到版本历史，可找回）」/rename「自动加 (1) 后缀另存，不动旧文件」）；`picked` 标记区分「确定」与「取消/Esc/遮罩」（onNativeClose）；onBackdrop target===dlgEl→cancel；onMounted showModal（重复 open 抛错忽略）。
- **异常点**：无。注意其 skip 提示「大小不同仍会覆盖」与后端语义一致性依赖服务端实现（计划 2.1：skip 仅当 size 相等才 skipped，同名不同大小走覆盖——文案与计划一致）。

### 23. web/src/stores/transfer.ts（628 行，上传泵核心）
- **职责**：上传泵 store：任务队列、并发调度、哈希（Worker）、秒传、分片循环、断点续传、complete 退避重试、合并轮询、速度统计、用户级上传偏好（含 zcode WIP 的同名策略/批量操作/skipped）。
- **对外接口**：`useTransfer`（defineStore 'transfer'）；导出 `TransferTask`、`UploadInitResult`、`ConflictStrategy`、`CONFLICT_OPTIONS`、`UploadPrefs`、`uploadEndpoints(t)`（供单测）、`openFileByType(app,props,title,w=900,h=600)`、常量 CHUNK_MB_OPTIONS=[4,8,16,32]、CONCURRENCY_MIN=1/MAX=8。
- **依赖/被依赖**：api/modules（uploadApi 六方法、userShareApi.uploadInit、settingsApi get/set、fsApi 等）、stores/windows、stores/dialog（toast）、utils/sha256（EMPTY_SHA256、sha256、Sha256）、workers/hash.worker、stores/session（? 无）、被依赖：Explorer/SharedBrowser/usePwaShell/WidgetsPanel/TransferPanel/TaskCenter（tasks app）等。
- **关键逻辑与数据流**：
  - **状态模型**（TransferTask :9-39）：status ∈ queued|hashing|uploading|merging|paused|done|instant|**skipped**|error；`speedMark` 采样锚点；`claimed` 防重复调度；`shareId` 共享盘任务；`strategy` **入队定格**（:36-38 注释：缺省取 prefs.conflict，中途改全局设置不影响已入队任务）。`UploadInitResult`（:44-55）：instant/path?/**skipped?**/name?（rename 实际保存名）/sessionId?/chunkSize?/totalChunks?/received?。
  - **同名策略常量**（:96-104）：`CONFLICT_OPTIONS` = skip「跳过（服务器已有相同文件）」/overwrite「覆盖」/rename「重命名保存」；`DEFAULT_PREFS={concurrency:3, chunkMB:8, conflict:'skip'}`——**默认 skip ✓**。
  - **B14 哈希缓存**（:106-132）：`HASH_CACHE_KEY='cp_uphash1'`（localStorage）；指纹=`shareId|policyId|parent|name|size|lastModified`；只存指纹与哈希摘要不存内容；**200 条封顶、超限砍最旧一半到 100**（插入序近似时间序）；配额满静默放弃。注释明确：会话续传由服务端兜底（InitUpload 按(用户,属主,策略,目录,名,大小,哈希)命中活跃会话返回 received[]），客户端唯一多付成本是重算哈希，缓存指纹命中即跳过。
  - **哈希 Worker**（:134-152）：`hashWorkerBroken` 模块级降级开关；hashInWorker：`new Worker(new URL('../workers/hash.worker.ts', import.meta.url), {type:'module'})`，onmessage hash→resolve{hash,buf}（≤16MB 整块 buffer transfer 回主线程供分片循环直接切片复用），error/onerror→reject。
  - **偏好**（loadPrefs :187-200 / savePrefs :201-207）：三键 `upload_concurrency/upload_chunk_size_mb/upload_conflict` 全量读写服务端（跟随账号）；并发 parseInt 1..8 才采纳、分片必须在 options、conflict ∈ skip|overwrite|rename；prefsLoaded 防重复；**loadPrefs 完成后 pump() 补槽位**（用户并发可能高于默认 3）；savePrefs 失败保持默认值（SettingsApp 侧 toast 报错）。
  - **入队**（addFiles :208-235）：ensureSpeedTimer → await loadPrefs（:211-213 注释：防首批任务按默认 3 跑）→ 逐文件：`__cpRel`（webkitRelativePath）→ parts>1 时 `joinVP(parent, 目录)`（后端完成时自动建父目录）；task.strategy=`strategy||prefs.conflict`；push+pump。**不自己造轮子的统一入口**。
  - **并发泵**（pump :239-249）：while running<concurrency：找 `queued|hashing && !pausedFlag && !claimed` → claimed=true、queued→hashing、running++、`run(next).finally(() => {running--; pump(); allSettled()})`（:236-238 注释：槽位端到端占满 校验→上传→等合并，不提前哈希，防 17 路 SHA-256 并发抢 CPU）。
  - **pause/resume**（:250-273）：pause 对 queued|hashing|uploading|merging 置 pausedFlag+speed=0，**非 merging 才改 status=paused**（merging 保持：服务端合并不可中断，waitMerge 检测 pausedFlag 自行挂起）；resume：pausedFlag=false；status=paused 且有 sessionId→uploading+`cont(t)` 续传；无 sessionId 且未 claimed→queued+pump；**claimed（校验进行中）不动**——run 链路仍在跑，清标记后自然继续（:269 注释）；status=merging 且有 sessionId→重新 `waitMerge(t)`（暂停期间已退出，重入轮询）。
  - **retry**（:274-286）：error 任务：清 errMsg/pausedFlag/claimed/speed，`status = t.hash ? 'hashing' : 'queued'`（**复用已算哈希**），ensureSpeedTimer+pump。
  - **cancel**（:287-294）：有 sessionId → `uploadEndpoints(t).abort(sessionId)`（catch 吞）+ 清 progressTimer；pausedFlag=true 后从列表移除（run 链路引用仍在，pausedFlag 使循环尽快退出）。
  - **批量（zcode WIP）**：`clearFinished`（:295-298）移除 done|instant|**skipped**（计划 2.2 第 3 条 ✓）；`resumeAll`（:299-302）逐个 resume 已暂停；`pauseAll`（:303-309）只暂停 queued|hashing|uploading，**merging 不碰**（:303-304 注释：服务端合并已在进行、不可中断，置暂停标记只会干扰恢复语义）；`retryFailed`（:310-313）逐个 retry。getters（:171-181）：activeCount（uploading|hashing|merging）、totalSpeed、**errorCount、pausedCount（按 pausedFlag 而非 status）**、finishedCount（done|instant|skipped）。
  - **hashFile**（:314-369）：`t.hash` 已有直接返回（重试复用，防 6GB 重算）→ 指纹缓存命中复用 → **0 字节不读文件本体**（:319-325 注释：文件夹拖拽退化出的 0 字节占位 File 在部分内核 arrayBuffer() 直接抛错）→ EMPTY_SHA256 → Worker 优先（buf ≤16MB 带回）→ Worker 报错含 'Worker' 字样才置 hashWorkerBroken 降级主线程（:336-339 注释：文件读取错误以主线程路径为准更贴近任务展示）→ 主线程：≤SMALL_FILE(16MB) 整块 `sha256(arrayBuffer)`（:352-353 注释：crypto.subtle 仅安全上下文，http://IP 部署回退纯 JS）；大文件 `Sha256` 增量 4MB slice（:358-360 注释：旧实现整文件驻留被 OOM-killer 杀）。
  - **速度**：pollProgress（:370-383）进度以服务端为准 Math.max，**速度只由本地分片循环 speedTick 提供**（防双源重复计数抖动）；speedTick（:385-397）≥1s 窗口折算瞬时速度、EMA 0.5/0.5；ensureSpeedTimer（:398-414）全局 1s 衰减器：uploading&&speed&&speedMark 且静默 ≥1500ms → speed=0（:410 注释：半衰渐降永不为 0，面板 ↑速度停不掉）；activeCount===0 → stopSpeedTimer（:410-411 注释：原实现永不清理空转）。
  - **run**（:430-449）：hashFile → upload；catch → status=error、errMsg、speed=0（:440 注释：失败残留 speed 会被 totalSpeed 累加）、stopPolling、`console.warn('[CloudPan 上传失败]', {parent,name,policyId,size,hash,error})`、toast.error。
  - **allSettled**（:452-463）：无活动任务且有任务时汇总 toast：成功数（done+instant）+「，N 个已跳过」（skip>0）；有失败 → toast.error「上传结束：N 个成功，M 个已跳过，K 个失败（失败项可点重试）」。
  - **upload**（:464-503）：`ep.init({policyId,parent,name,size,chunkSize:prefs.chunkMB<<20,hash,strategy:t.strategy||prefs.conflict})`（**strategy 随 init 上行 ✓**）；`instant` → done 态 + refreshExplorer + scheduleMediaSidecar/scheduleOcr（:477 注释：秒传副本边车键含 mtime 同样回填）；**`skipped` → status=skipped + uploaded=size + progress=100 + refreshExplorer，不排边车/OCR（:482-490 注释：服务器既有文件首次上传时已排过）✓**；`init.name` 存在 → `t.name=init.name`（:491-492 rename 真实保存名 ✓）；sessionId/chunkSize/totalChunks/**received**（断点续传起点）/uploaded=received.length*chunkSize/progress 按 received 比例回填（:493-498）；pausedFlag → paused 返回；startPolling + `cont(t)`。
  - **cont 分片循环**（:504-524）：while uploading：pausedFlag 退出；`pending = totalChunks 中 !received.includes(i)`（**只补缺失分片=断点续传**）；逐片：`t.buffer ? t.buffer.slice : file.slice(start,end).arrayBuffer()`（:515-516 注释：发完即释放，不再整文件 ArrayBuffer 驻留）→ putChunk → speedTick → received.push → uploaded/progress 更新；每片前再查 status/pausedFlag（取消/暂停即时生效）。
  - **complete 退避重试（zcode WIP 核心）**（:526-542）：注释明确设计——服务端异步合并、complete 立即返回、关页面/断网不影响服务端合并；mergeSem 池满回 503「合并繁忙」且会话安全回滚为 uploading → **指数退避自动重发（最多 5 次）不直接抛给用户变失败任务；配额不足等业务错误（文案不同）不重试照旧抛出**。`BACKOFF=[2000,4000,8000,16000,30000]`；循环：complete 成功 break；catch → `transient = /合并繁忙|启动合并失败/.test(errMsg(e))`；`!transient || attempt>=BACKOFF.length || status!=='uploading' || pausedFlag` → throw；否则 sleep BACKOFF[attempt] 后重查状态再重试。**与计划 1.4 一致（2/4/8/16/30s×5）✓；判定用错误文案正则而非 HTTP 状态码（服务端 503 带该文案），与计划「503/『合并繁忙』类错误」语义吻合**。
  - **putChunk**（:546-558）：单分片 3 次重试（间隔 1s/3s）。
  - **waitMerge（zcode WIP 熔断）**（:560-613）：stopPolling+status=merging+progress=100+speed=0；**statusFails 熔断：status 接口连续 ≥5 次失败（约 10s）→ error「上传会话已失效或网络持续中断，请重试该文件（已传分片可续传）」并停止**（:566-584 注释：旧版一律 continue 空轮询最长 60min 误导用户；偶发失败仍 continue 容忍网络抖动）；循环 1800×2s（~60min，注释：大文件慢盘合并久）；前后各查 pausedFlag（暂停挂起、resume 重入）；completed → done + refreshExplorer + 边车/OCR；aborted → error「已取消」；uploading&&d.error → 合并失败服务端已回滚可续传，errMsg=d.error（展示后端人性化文案，计划 1.4 第 3 条 ✓）；超时 → 「合并超时，请在任务中心查看」。
  - **refreshExplorer**（:614-622）：shareId 任务 → CustomEvent `cp-refresh-shared {shareId}`（:615 注释：不刷自己文件浏览器）；否则 `cp-refresh-explorer {policyId,path}`。
- **异常点**：见疑点列表（spec 覆盖缺口、cancel 与 run 竞态、进度 includes 线性查找等，均为低危）。

### 24. web/src/stores/transfer.spec.ts（123 行）
- **职责**：transfer store 单测（vitest + pinia）。
- **结构**：mock `api/modules`（uploadApi 六方法、userShareApi.uploadInit、settingsApi get/set）、mock `./windows`、`./dialog`；`task(patch)` 工厂构造任务。
- **用例**：
  1. **速度定时器生命周期**（P1.3/P0.1 注释）：无在途任务 → 一拍后 speedTimer=0（不空转）；有 uploading 任务 → 3.1s 后仍在运行；任务清空 → 停止。
  2. **uploadEndpoints 分流**：自己的盘 → `uploadApi.init` 带 `{policyId:1,parent,name,size,chunkSize:2048,hash}`，userShareApi.uploadInit 不调用；共享任务（shareId:42, parent:'/sub/dir'）→ `userShareApi.uploadInit(42,{rel:'/sub/dir',…})`，uploadApi.init 不调用；chunk/complete/status/abort 与 uploadApi 同引用（会话归属上传者鉴权，泵逻辑全复用）。
  3. **refreshExplorer 事件分流**：shareId 任务派发 `cp-refresh-shared {shareId:42}`；普通任务派发 `cp-refresh-explorer {policyId:3,path:'/x'}`（FakeEvent 补 Node 事件系统）。
- **异常点**：**测试缺口**——未覆盖 zcode WIP 新逻辑：skipped 分支、BACKOFF 退避重试、waitMerge ≥5 熔断、pauseAll/resumeAll/retryFailed/errorCount/pausedCount/finishedCount、hash 指纹缓存、loadPrefs/savePrefs。建议后续补测（见疑点 #3）。

---

## 二、组内调用关系

```
router/index.ts
 ├─ ShellHost.vue ──(screen)──> theme[Boot|Login|Register|Desktop]（resolveTheme）
 │    ├─ Desktop 三主题：WinDesktop / MacDesktop / DeepinDesktop
 │    │    ├─ *WindowFrame ── useWindowChrome（style/拖拽/缩放/snapFly/SnapFlyout/TITLEBAR_ACTIONS provide）
 │    │    │        └─ WinWindowFrame:34、DeepinWindowFrame:20 挂 SnapFlyout（macOS 不挂）
 │    │    ├─ *TaskBar/Dock/MenuBar ── WindowPeek（悬停预览）、DesktopStrip（虚拟桌面条）
 │    │    ├─ ContextMenu（stores/ui.useContextMenu；WinDesktop:54/MacDesktop:55/DeepinDesktop:53）
 │    │    ├─ TransferPanel ── useTransfer
 │    │    ├─ CommandPalette ── hotkeys.paletteTick + useGlobalSearch 的 SETTINGS_AREAS/SearchFile
 │    │    ├─ AltTabSwitcher + useShellHotkeys（hotkeys 注册表）
 │    │    ├─ WeatherWidget ── stores/weather + utils/weather.CITIES
 │    │    └─ WidgetsPanel ── themes/windows/widgets/{ClockCard,CalendarCard,WxCard} + fsApi + transfer + windows
 │    ├─ DialogHost（screen!=='Desktop'；桌面主题自挂）── stores/dialog
 │    └─ watch(Desktop)：ensureBootData / startRotate(settingsApi) / pwaDesktopStart(usePwaShell) / preloadApps(registry)
 ├─ /s/:token ── SharePage ── utils/crypto(encDecryptText/Blob) + utils/markdown + themes/registry + OfficePage(跳转)
 ├─ /office、/s/:token/office ── OfficePage ── DocsAPI + shareApi + route
 └─ /app/:app ── StandaloneApp ── registry.appComponent + TITLEBAR_ACTIONS(provide) + DialogHost(自挂)

上传链路：Explorer.vue / SharedBrowser.vue / usePwaShell / (SharedBrowser 收集) ──> transfer.addFiles
  显式入口 ──> UploadOptionsDialog（策略选择）──> addFiles(strategy)
  拖拽 drop / PWA 备份 / 共享盘拖拽 ──> addFiles（无 strategy → prefs.conflict 默认）
  transfer 内部：pump→run→hashFile(worker/缓存)→upload(init 秒传|skipped|会话)→cont(分片+putChunk 重试)→complete(BACKOFF)→waitMerge(熔断)→allSettled(toast)
  refreshExplorer ──> Explorer/SharedBrowser 监听刷新
```

## 三、zcode WIP 逐项核对（计划：.zcode/plans/plan-sess_7a0bb79b….md）

| # | 计划项 | 磁盘实现状态 | 证据 |
|---|--------|--------------|------|
| 1 | 1.1 sweepUploads 不误杀 merging（后端） | 后端文件不在本次范围，未核 | — |
| 2 | 1.2 Complete 配额 fail-fast（后端） | 同上，未核 | — |
| 3 | 1.3 mergeSem 2→4（后端） | 同上，未核 | — |
| 4 | 1.4a complete 退避重试 503「合并繁忙」2/4/8/16/30s×5 | **已落实** | transfer.ts:526-542（BACKOFF 数组、正则 /合并繁忙\|启动合并失败/、attempt>=5 抛出、非 transient 不重试） |
| 5 | 1.4b waitMerge 连续失败≥5 → error 停止、偶发失败仍 continue | **已落实（文案与计划不同）** | transfer.ts:560-584；计划文案「上传会话已被服务端清理，请重试该文件」，实现「上传会话已失效或网络持续中断，请重试该文件（已传分片可续传）」——实现文案更准（区分清理/断网），非问题 |
| 6 | 1.4c 合并失败展示后端 msg | **已落实** | transfer.ts:600 附近（uploading&&d.error → errMsg=d.error） |
| 7 | 2.1 后端 init strategy 参数（空=overwrite 兼容） | 后端未核；前端已按新契约对接 | api/modules.ts:474 `strategy?: string` 已在 init 签名 |
| 8 | 2.2 status 增加 'skipped' | **已落实** | transfer.ts:17 |
| 9 | 2.2 UploadPrefs.conflict（skip\|overwrite\|rename，默认 skip）+ upload_conflict 同步服务端 | **已落实** | transfer.ts:96-104（DEFAULT_PREFS.conflict='skip'）、:187-207（loadPrefs/savePrefs 三键含 upload_conflict，值校验） |
| 10 | 2.2 addFiles 记录 strategy（缺省取 prefs）、init 带 strategy | **已落实** | transfer.ts:208-235（入队定格+注释）、:470（init 请求 strategy） |
| 11 | 2.2 init.skipped → status=skipped、progress=100、refreshExplorer、**不排边车/OCR** | **已落实** | transfer.ts:482-490（含注释「文件没有真正传输」） |
| 12 | 2.2 init.name → t.name 更新（rename 真实保存名） | **已落实** | transfer.ts:491-492 |
| 13 | 2.2 clearFinished 一并清 skipped | **已落实** | transfer.ts:296-298 |
| 14 | 2.3 全局设置「同名文件」下拉随 savePrefs 落服务端 | **已落实** | SettingsApp.vue:288-293（select v-model=upConflict @change=saveUploadSettings+说明文案）、:904/911/931 |
| 15 | 2.3 UploadOptionsDialog 接显式上传入口（Explorer 工具栏+右键菜单、共享盘、SharedBrowser） | **已落实** | Explorer.vue:287-288 挂载、:1754-1771 askUpload/onUploadOpts、onFilePicked:1805-1811→askUpload、onSharedFilePicked:1853-1859→askUpload(…,true)、menus.ts:104/116-117 上传项、SharedBrowser.vue:41-42/133/136-141 |
| 16 | 2.3 **拖拽 drop 与 PWA/相册备份不弹窗**，直接用全局默认 | **已落实** | Explorer.vue onDrop:1877-1895（droppedFiles→startUpload 直调 :1889；共享盘拖拽→sharedUploadFiles:1841-1847 无 strategy）、usePwaShell.ts runBackup→addFiles 无 strategy |
| 17 | 批量 pauseAll/resumeAll/retryFailed + errorCount/pausedCount | **已落实** | transfer.ts:176-178（getters）、:299-313（三 action，pauseAll 跳过 merging 有注释）、finishedCount:180 |
| 18 | 2.4 TransferPanel 展示 skipped（文案/灰色/视同 100%）+ 工具条计数禁用 | **已落实** | TransferPanel.vue:14-25（四按钮+计数+disabled）、:84-101（progressPct/progressColor/statusText 全适配） |
| 19 | 计划「验证」节（build.sh、dist grep upload_conflict/已跳过/全部开始） | 构建验证不在本次静态重读范围 | — |

**与计划不一致处（均无害）**：① waitMerge 熔断文案与计划措辞不同（实现更准确）；② TransferPanel skipped 文案「已跳过（服务器已有相同文件）」比计划「已跳过（服务器已有）」更细；③ 计划 2.3 提到入口清单里的 `Explorer.vue:1739-1747 startUpload` 行号已漂移（现 askUpload 在 :1754、onUploadOpts :1758），属计划写作时的旧行号。

## 四、特别要求核实结论

1. **ShellHost 窗口宿主机制**：应用组件**不在 ShellHost 内实例化**——ShellHost 只按主题解析外壳组件（`theme[screen]`）。应用组件实例化发生在 `themes/registry.ts`：`APP_LOADERS`（动态 import 表）→ `asyncApp(loader)`=`defineAsyncComponent`（:29）→ `APP_COMPONENTS`（:107-108）→ `appComponent(id)` 未知回落 notepad（:110-112）；窗口打开时 WindowFrame 内 `<component :is>` 渲染（懒加载 chunk 首次打开才下载）。**预加载确实存在且用 requestIdleCallback**：`preloadApps()`（:137-151，ShellHost watch Desktop 时调用）——幂等标志、`requestIdleCallback(start,{timeout:4000})`（无则 setTimeout 1200）、PRELOAD_FIRST 16 个高频应用（explorer/thispc/recycle/notepad/settings/tasks/appcenter/photos/wallpapers/browser/calculator/speedtest/shared/myshares/picasa/pdfreader）以 200+i*150ms 错峰、其余 700+n*150+i*200ms、PRELOAD_SKIP 15 个大体量低频应用（photopea/cadviewer/excalidraw 全家桶/ace/admin 等）不预热按需加载；预热失败静默（首开仍会重试）。
2. **窗口层叠「无 z-index 靠 DOM 顺序」不属实**：`useWindowChrome` 的 `style` computed 两个分支都显式输出 `zIndex: w.z`（useWindowChrome.ts:91/95），z 由 stores/windows 的 topZ 计数器在 open/focus/restore 时 `++topZ` 递增（windows.ts:96/143/195）。DOM 顺序不参与层叠决策。
3. **Aero Snap 幽灵预览**：属实且完整——useWindowChrome.ts:23-70 模块级单例 `.win-snap-ghost` div，拖拽贴近屏幕边缘（SNAP_M=8，阈值预览与吸附共用）实时画目标区域半透明预览，松手才真正 snapTo/最大化（顶边先存 w.prev）；`snapEdges` 是主题契约开关（macOS 关、win12/deepin 开；SnapFlyout 也仅这两主题挂）。另有键盘分屏（Win/⌘+方向键，useShellHotkeys snap()）与悬停最大化按钮的 Snap Layouts flyout（snapFly 400/350ms 计时）。
4. **SharePage E2E**：流程完整如第 19 节——服务端只存密文与 encSalt；提取码经 PBKDF2-SHA256 **100000 轮**（utils/crypto.ts:8 ITERATIONS）派生 256bit 密钥，AES-256-CBC+PKCS7、随机 16B IV、密文格式 `base64(iv):base64(ct)`（crypto.ts:3-4 注释）；文本/图片/pdf 预览与下载全部客户端 `encDecryptText/encDecryptBlob` 后本地渲染；加密目录拒绝打包下载（提示逐个下载）；**无任何服务端解密路径**，符合安全红线。crypto.spec.ts:9 有对应测试锚点。
5. **OfficePage 与 StandaloneApp 职责**：OfficePage=整页 ONLYOFFICE 编辑器（登录态/分享态双端点、20s 协作轮询+others 徽标、modTime 变化陈旧横幅+cp-refresh-explorer、B13 关页主动放锁 keepalive、分享对话框建链接、DocsAPI onError 降级下载）；StandaloneApp=#/app/:app 独立模式（standalone_apps 站点开关、极简登录/游客、feature 门控、未安装检查前必须先 loadInstalled、TITLEBAR_ACTIONS 同键 provide 让应用无感、DialogHost 自挂、goHash/reloadDoc 规避 SFC 模板裸 location 编译坑）。
6. **useGlobalSearch policyId**：`SearchHit.policyId: number`（api/modules.ts:96-98）✓，全链路 number（openSel→windows.open('explorer',{policyId:number,path})）。

## 五、疑点 / 可疑问题列表（按严重度排序）

1. **【中】`globalSearchTick` 死信号 + 陈旧注释**：hotkeys.ts:53 定义、三个消费方 watch（WinTaskBar.vue:140/154——154 还带 `globalSearchTick.value>0` 守卫、MacMenuBar.vue:84/101、DeepinDock.vue:90/107），但**全仓无任何写入方**（useShellHotkeys.ts:4 import 了却从未 ++；:102 的 Ctrl/⌘+K 递增的是 paletteTick）。useShellHotkeys.ts:19 注释「Ctrl/⌘+K 是 globalSearchTick 信号」与代码矛盾——疑似「Ctrl+K 打开全局搜索面板」功能被命令面板取代后遗留的死代码+误导注释。消费方的 watch 永远不触发（守卫也永假），属可安全清理的残留。
2. **【中】WidgetsPanel.vue `taskState` 缺 'skipped' 分支**：zcode WIP 给 transfer store 加了 skipped 状态并适配了 TransferPanel，但小组件面板的传输卡状态映射（:110 附近 queued/hashing/uploading/merging/paused/done/error/instant）漏了 skipped → 落入 `|| s` 兜底直接显示英文原文 "skipped"。同一 WIP 的展示层适配漏了一处（WIP 未完成痕迹）。
3. **【中】transfer.spec.ts 覆盖缺口**：WIP 新逻辑（skipped、BACKOFF 退避、waitMerge 熔断、批量三 action 与新 getters、哈希指纹缓存、prefs 读写）零测试；现有 3 组用例只覆盖速度定时器/uploadEndpoints 分流/refreshExplorer。
4. **【低】SharePage 收集模式上传绕过 transfer 泵**：自实现 init/chunk/complete（:305-337），无重试/退避/断点续传、chunkSize 硬编码 4MB。匿名端点确实无法复用登录态会话，但与 AGENTS「上传走 transfer.ts 泵」约定存在张力；单片失败即整文件 row.err，用户需重选文件。
5. **【低】ContextMenu 子菜单无键盘导航**：↑↓ 只移动顶层项，children 仅鼠标可达（a1a1y 缺口）；y 坐标钳制不含子菜单高度，深层菜单可能溢出视口底。
6. **【低】百度搜索引擎硬编码 3 处**：useGlobalSearch.ts:168 openWeb、CommandPalette.vue:137 网页搜索行（同一 URL 模板），无设置项可换引擎。
7. **【低】useWindowChrome 拖拽/缩放监听器清理依赖 onUp**：极端情况（拖拽中窗口被外部 close）document 级 pointermove 残留直到下一次 pointerup；风险低但存在。
8. **【低】cancel 与 run 竞态**：cancel 从 tasks 移除任务但 run/cont 闭包仍持有对象引用，靠 pausedFlag 在下一检查点退出——正在飞行中的 putChunk 无法中止（abort 只通知服务端），服务端可能继续收完该分片；语义上可接受（abort 后会话作废）但值得知晓。
9. **【低】cont 的 `!t.received.includes(i)` 是 O(n²)**：received 数组线性查找，超大分片数（如 8MB×10GB≈1300 片）时无碍，极端大文件+小分片会拖慢循环；Set 化可解。
10. **【信息】OfficePage pollStatus 派发 `cp-refresh-explorer` 不带 payload**：与 transfer.refreshExplorer 的 `{policyId,path}` 载荷形状不同，接收方需兼容空参（全量刷新语义）。
11. **【信息】transfer.ts:129 哈希缓存超限砍半逻辑**：`ks.slice(0, ks.length-100)` 按插入序砍最旧——若 localStorage 键序被浏览器打乱（不保证），"最旧"近似失效；注释已自认"近似时间序"。
12. **【信息】ShellHost DialogHost 双挂规避**：Desktop 屏由三主题桌面自挂 DialogHost，ShellHost 仅在非 Desktop 挂——新增主题时若忘挂 DialogHost，桌面内 toast/确认框会静默丢失（StandaloneApp:55-57 注释同款教训）。

## 六、改动痕迹（WIP / 近期演进）

- **zcode WIP（传输批量操作+百度式上传策略+合并失败修复）前端部分已全部落地**（见第三节表格 16 个前端项）；唯二未完成痕迹：WidgetsPanel taskState 漏 skipped（疑点 #2）、spec 未补测（疑点 #3）。后端三项（sweepUploads/配额 fail-fast/mergeSem）不在本组文件范围。
- **B 系列工作包注释**密集标记演进史：B8（DesktopStrip 虚拟桌面条）、B13（OfficePage 协作硬锁）、B14（哈希 Worker + localStorage 指纹缓存 + 速度衰减器）、A8（原生 dialog/popover 顶层堆叠惯例，DialogHost/ContextMenu/CommandPalette/UploadOptionsDialog 四处同惯例）、A10（分享页品牌化+倒计时）、A11（方向性最小化 minFlyVars）、C2（OCR 开关）。
- **陈旧注释**：useShellHotkeys.ts:19（globalSearchTick，见疑点 #1）；计划文档引用的 transfer.ts 行号（:448-474、:472、:490-528、:501）与磁盘现状（cont :504、BACKOFF :531、waitMerge :560）已漂移——计划写于 WIP 落地前。
- **SFC 编译坑双处同解**：OfficePage `reloadDoc()`（:256-259）与 StandaloneApp `goHash()`（:202-204）都是"模板内联裸 location 被编译器当 setup 绑定→undefined"的绕行函数，注释互证。
- **整页重载策略三处一致**：OfficePage（route.fullPath watch）、SharePage（route.params.token watch）、均注明"编辑器会话/分享状态是页面级，SPA 内切换必须 reload"。
- **PRELOAD_SKIP/PRELOAD_FIRST 分级预热**（registry.ts:114-132）是近期性能优化痕迹（注释解释"进桌面后空闲预热全部 chunk 会把重 chunk 一并拉下"）。

—— 报告完（fe-shell 子代理，2026-12-14）