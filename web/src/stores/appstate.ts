import { defineStore } from 'pinia'
import { accessApi, appsApi, appStoreApi, settingsApi, type InstalledPackage } from '../api/modules'
import { useSession } from './session'
import { normalizeOrder, parseOrder, parseShortcuts } from './desktopIcons'
import { isMobileLayout } from '../utils/mobile'

// 系统功能启用状态（应用中心门控的数据源）
// 未加载完成前一律视为禁用：宁可桌面图标晚 100ms 出现，也不能让访客在
// /apps 返回的瞬间看到无权限的图标（权限竞态，刷新桌面时闪现管理台入口）
export const useAppState = defineStore('appstate', {
  state: () => ({
    enabled: {} as Record<string, boolean>,
    // 当前用户的功能权限（组/个人权限解析后；未加载前视为允许，避免入口闪烁）
    allowed: {} as Record<string, boolean>,
    // 统一权限快照（/api/access/me）：核心功能白名单 + 应用中心插件白名单 + 存储策略白名单
    allowedCore: [] as string[],
    allowedApps: [] as string[],
    allowedPolicies: [] as number[],
    permVersion: '',
    loaded: false,
    packages: [] as InstalledPackage[],
    packagesLoaded: false,
    // 拉取 /apps 失败（网络故障/后端异常）：入口仍按"放行"显示，但标记出来让外壳提示重试。
    // 不把入口隐藏成"待定"的原因：/apps 若持续异常会把桌面（含设置/管理台）全部清空，
    // 用户再没有任何自助恢复入口；而权限本身由后端 AppGate 逐请求兜底，前端只影响显隐。
    loadFailed: false,
    // 用户自装的应用 id 列表（可安装应用；存用户设置 KV）
    installed: [] as string[],
    // 桌面图标顺序（存用户设置 KV：仅 icon id；缺项图标渲染时追加末尾）
    iconOrder: [] as string[],
    // 桌面应用快捷方式（用户自建，存用户设置 KV desktop_shortcuts；
    // guest 对 KV 写 default-deny → 会话内可用、刷新不保留，与 iconOrder 语义一致）
    shortcuts: [] as { id: string; appId: string; name?: string }[],
    // 桌面图标视图偏好：尺寸（小/中/大）与排序（默认顺序/按名称），存用户设置 KV
    iconSize: 'md' as 'sm' | 'md' | 'lg',
    iconSort: 'default' as 'default' | 'name',
    // 自装应用清单是否已拉取（boot.ts 的就绪门据此判断，避免误判"装了但还没拉到"）
    installedLoaded: false
  }),
  actions: {
    // 返回 false = 401（令牌失效且续期失败）：保持"未决"且不回落全允许，
    // 调用方（boot 就绪门）据此踢回登录页，避免登出瞬间闪现全量功能入口
    async load(): Promise<boolean> {
      // 重新拉取前先回落到"未决"：登录/切账号后必须重拉 /apps（allowed 与身份相关），
      // 若不回落，旧的空 allowed 会让访客在两次响应之间再次看到全量图标
      this.loaded = false
      this.loadFailed = false
      try {
        const [list, access] = await Promise.all([appsApi.list(), accessApi.me()])
        const m: Record<string, boolean> = {}
        for (const a of list) m[a.key] = a.enabled
        this.enabled = m
        this.allowedCore = Array.isArray(access.coreFeatures) ? access.coreFeatures : []
        this.allowedApps = Array.isArray(access.allowedApps) ? access.allowedApps : []
        this.allowedPolicies = Array.isArray(access.allowedPolicies) ? access.allowedPolicies : []
        this.permVersion = access.permVersion || ''
        const am: Record<string, boolean> = {}
        const coreSet = new Set(this.allowedCore)
        for (const a of list) am[a.key] = access.isAdmin || coreSet.has(a.key)
        this.allowed = am
        this.loaded = true
        return true
      } catch (e: unknown) {
        // 401 = 权限未决（保持未决、不标记 loadFailed）。此处不引入 axios 依赖，按结构判状态码
        const st = (e as { response?: { status?: number } } | null)?.response?.status
        if (st === 401) return false
        // 网络故障/离线：标记 loadFailed（外壳据此提示重试）并回退默认全允许，
        // 保证离线时桌面入口不空白；后端 AppGate 仍逐请求鉴权，前端仅影响入口显隐
        // 权限接口失败时 fail-closed：不回落“全允许”，普通用户入口不在异常时越权显示
        this.allowedCore = []
        this.allowedApps = []
        this.allowedPolicies = []
        this.allowed = {}
        this.loaded = true
        this.loadFailed = true
        return true
      }
    },
    // 轮询权限版本：管理员改用户组/个人权限/插件启停后，前端无需刷新页面即可收敛桌面与入口。
    async refreshIfChanged(): Promise<boolean> {
      try {
        const a = await accessApi.me()
        if ((a.permVersion || '') === this.permVersion) return false
        await this.load()
        await this.loadPackages()
        const { syncPackages } = await import('./apps')
        syncPackages(this.packages)
        return true
      } catch { return false }
    },
    set(key: string, on: boolean) {
      // 必须整体替换对象：桌面/Dock/开始菜单入口以 watch(() => apps.enabled)
      // 引用比较驱动响应式增删，原地改属性不会触发
      this.enabled = { ...this.enabled, [key]: on }
      this.loaded = true
    },
    async loadPackages() {
      try {
        this.packages = await appStoreApi.installed(isMobileLayout() ? 'mobile' : 'desktop') || []
      } catch {
        this.packages = []
      } finally {
        this.packagesLoaded = true
      }
    },
    async loadInstalled() {
      try {
        // 与安装态同批拉取（共用一次请求，且沿用 installedLoaded 就绪门）
        const m = await settingsApi.get(['installed_apps', 'desktop_icon_order', 'desktop_shortcuts', 'desktop_icon_size', 'desktop_icon_sort'])
        const v = m['installed_apps']
        // 必须无条件覆盖：KV 为空（新用户/未装过）也要清空列表，
        // 否则同页切换账号时会沿用上一账号的安装态（图标越权显示）
        const arr = v ? JSON.parse(v) : []
        this.installed = Array.isArray(arr) ? arr.filter(x => typeof x === 'string') : []
        // 同理无条件覆盖：切账号时清掉上一账号的图标顺序与桌面快捷方式
        this.iconOrder = parseOrder(m['desktop_icon_order'])
        this.shortcuts = parseShortcuts(m['desktop_shortcuts'])
        // 视图偏好：坏值回落默认（与 KV 容错同语义）
        this.iconSize = m['desktop_icon_size'] === 'sm' || m['desktop_icon_size'] === 'lg' ? m['desktop_icon_size'] : 'md'
        this.iconSort = m['desktop_icon_sort'] === 'name' ? 'name' : 'default'
      } catch { /* 忽略 */ } finally { this.installedLoaded = true }
    },
    setInstalled(id: string, on: boolean) {
      const s = new Set(this.installed)
      if (on) s.add(id); else s.delete(id)
      this.installed = [...s]
      // 持久化（fire-and-forget；失败时 UI 状态仍有效，下次加载回退服务端值）
      settingsApi.set('installed_apps', JSON.stringify(this.installed)).catch(() => {})
    },
    /** 保存桌面图标顺序（拖拽排序后调用；同样 fire-and-forget） */
    setIconOrder(ids: string[]) {
      this.iconOrder = normalizeOrder(ids)
      settingsApi.set('desktop_icon_order', JSON.stringify(this.iconOrder)).catch(() => {})
    },
    /** 为应用创建桌面快捷方式；同应用已有快捷方式时返回既有 id（不重复创建） */
    addShortcut(appId: string): string {
      const exist = this.shortcuts.find(s => s.appId === appId)
      if (exist) return exist.id
      const id = 'sc_' + Date.now().toString(36) + Math.random().toString(36).slice(2, 7)
      this.shortcuts = [...this.shortcuts, { id, appId }]
      this.persistShortcuts()
      return id
    },
    /** 重命名快捷方式（展示名；空串回落应用本名） */
    renameShortcut(id: string, name: string) {
      const n = name.trim()
      this.shortcuts = this.shortcuts.map(s => (s.id === id ? { ...s, name: n || undefined } : s))
      this.persistShortcuts()
    },
    removeShortcut(id: string) {
      this.removeShortcuts([id])
    },
    /** 批量删除快捷方式：一次过滤并只写一次 KV（多选删除/确认后调用） */
    removeShortcuts(ids: string[]) {
      if (!ids.length) return
      const doomed = new Set(ids)
      const next = this.shortcuts.filter(s => !doomed.has(s.id))
      if (next.length === this.shortcuts.length) return
      this.shortcuts = next
      this.persistShortcuts()
    },
    hasShortcut(appId: string) {
      return this.shortcuts.some(s => s.appId === appId)
    },
    /** 快捷方式持久化（fire-and-forget；失败时 UI 仍有效，guest 403 静默） */
    persistShortcuts() {
      settingsApi.set('desktop_shortcuts', JSON.stringify(this.shortcuts)).catch(() => {})
    },
    setIconSize(v: 'sm' | 'md' | 'lg') {
      this.iconSize = v
      settingsApi.set('desktop_icon_size', v).catch(() => {})
    },
    setIconSort(v: 'default' | 'name') {
      this.iconSort = v
      settingsApi.set('desktop_icon_sort', v).catch(() => {})
    },
    isInstalled(id: string) {
      return this.installed.includes(id)
    }
  },
  getters: {
    // 未加载完成前一律 false（不渲染），加载失败时 loaded=true + 空表 → 全允许（离线兜底）
    isOn: (s) => (key: string) => (s.loaded ? s.enabled[key] !== false : false),
    // 当前用户是否有权使用该核心/旧功能 key（默认拒绝：必须在允许列表中；管理员全通）
    isAllowed: (s) => (key: string) => {
      if (!s.loaded) return false
      if (useSession().user?.role === 'admin') return true
      return s.allowedCore.includes(key)
    },
    // 入口可见性/可用性 = 全局启用 且 当前用户被显式授权（管理员不受普通授权限制）
    isAvailable() {
      return (key: string) => {
        if (!this.loaded) return false
        if (useSession().user?.role === 'admin') return true
        return this.isOn(key) && this.isAllowed(key)
      }
    },
    // 应用中心插件是否授权给当前用户（可由手机/桌面桌面图标、文件关联、应用中心共用）
    canUsePackage: (s) => (appId: string) => {
      if (!s.loaded) return false
      if (useSession().user?.role === 'admin') return true
      return s.allowedApps.includes(appId)
    },
    canUsePolicy: (s) => (policyId: number) => {
      if (!s.loaded) return false
      if (useSession().user?.role === 'admin') return true
      return s.allowedPolicies.includes(policyId)
    }
  }
})
