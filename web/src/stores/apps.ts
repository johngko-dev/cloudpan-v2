import { reactive, ref, watch, type Ref } from 'vue'
import { useSession } from './session'
import { useAppState } from './appstate'
import { moveIcon, sortByOrder } from './desktopIcons'
import type { InstalledPackage } from '../api/modules'

export interface AppDef {
  id: string
  name: string
  icon: string
  w: number
  h: number
  desktop?: boolean
  pinned?: boolean
  adminOnly?: boolean
  /** 关联的系统功能 key（应用中心）：功能被停用时该应用从所有入口隐藏 */
  feature?: string
  /** 旧版“我的应用”自装标记（保留字段兼容调用方，新版由实例级应用商店安装态接管） */
  installable?: boolean
  /** 可多开：允许同时打开多个窗口。缺省为 false = 单实例（再次打开聚焦已有窗口） */
  multi?: boolean
  /** 重型应用：并发实例数受上限约束（windows.ts HEAVY_MAX） */
  heavy?: boolean
  /** 最小化时卸载组件（仅只读查看类） */
  unmountOnMinimize?: boolean
  /** 商店包元信息（核心应用无此字段） */
  version?: string
  summary?: string
  package?: boolean
  privileged?: boolean
  /** 商店包支持的设备；缺省 desktop，与后端 normalize 规则一致 */
  devices?: ('desktop' | 'mobile')[]
  mobileEntry?: string
  mobilePortrait?: boolean
}

/** 手机云手机桌面可显示的核心应用（桌面重应用不进入手机端） */
const MOBILE_CORE_IDS = new Set(['explorer', 'thispc', 'recycle', 'tasks', 'appcenter', 'settings'])
const CORE_DEVICES: Partial<Record<string, ('desktop' | 'mobile')[]>> = {
  explorer: ['desktop', 'mobile'],
  thispc: ['desktop', 'mobile'],
  recycle: ['desktop', 'mobile'],
  tasks: ['desktop', 'mobile'],
  appcenter: ['desktop', 'mobile'],
  settings: ['desktop', 'mobile']
}

// GitHub 核心只保留 9 个桌面应用。26 个可选应用全部来自本机已安装的 .cpapp，
// 由 syncPackages() 在登录后根据 /api/appstore/apps 动态并入；不得在此重新硬编码。
const CORE_APPS: AppDef[] = [
  { id: 'explorer', name: '此电脑', icon: 'thispc', w: 1000, h: 640, pinned: true, multi: true },
  { id: 'thispc', name: '此电脑', icon: 'thispc', w: 1000, h: 640, desktop: true, pinned: true },
  { id: 'recycle', name: '回收站', icon: 'recycle', w: 960, h: 600, desktop: true, pinned: true },
  { id: 'tasks', name: '任务中心', icon: 'tasks', w: 780, h: 580, desktop: true, pinned: true, feature: 'tasks' },
  { id: 'myshares', name: '我的共享', icon: 'share', w: 980, h: 620, pinned: true },
  { id: 'shared', name: '来自他人的共享', icon: 'share', w: 900, h: 600, pinned: true, feature: 'usershare' },
  { id: 'appcenter', name: '应用中心', icon: 'appstore', w: 1040, h: 680, pinned: true, feature: 'app_center' },
  { id: 'settings', name: '设置', icon: 'settings', w: 900, h: 620, desktop: true, pinned: true },
  { id: 'admin', name: '管理控制台', icon: 'admin', w: 1060, h: 680, pinned: true, adminOnly: true }
]

/** 响应式注册表：核心应用固定不变，已安装商店包由 syncPackages 动态替换后半段。 */
export const APPS = reactive<AppDef[]>([...CORE_APPS])

function packageToDef(p: InstalledPackage): AppDef {
  const m = p.manifest || ({} as any)
  const w = m.window || ({} as any)
  return {
    id: m.id, name: m.name || m.id, icon: m.iconKey || m.id,
    w: w.width || 900, h: w.height || 600,
    desktop: !!w.desktop, pinned: !!w.pinned,
    feature: undefined, // 应用中心插件授权统一按 appId（allowedApps）判定，不再使用旧 feature 键
    multi: !!w.multi, heavy: !!w.heavy, unmountOnMinimize: !!w.unmountOnMinimize,
    version: p.version || m.version, summary: m.summary, package: true, privileged: !!p.privileged,
    devices: Array.isArray(m.devices) && m.devices.length ? m.devices : ['desktop'],
    mobileEntry: m.mobileEntry || undefined,
    mobilePortrait: m.mobilePortrait === true
  }
}

export function syncPackages(items: InstalledPackage[]) {
  const next = items.map(packageToDef)
  const seen = new Set<string>()
  const ordered = next.filter(a => { if (seen.has(a.id)) return false; seen.add(a.id); return true })
  APPS.splice(0, APPS.length, ...CORE_APPS, ...ordered)
}

export function appDef(id: string): AppDef | undefined {
  return APPS.find(a => a.id === id)
}

/** 该应用当前是否已注册（核心内置，或已从应用商店安装并处于启用/授权状态）。 */
export function hasApp(id: string): boolean {
  return APPS.some(a => a.id === id)
}

export function visibleApps(device: 'desktop' | 'mobile' = 'desktop') {
  const s = useSession()
  const apps = useAppState()
  const isAdmin = s.user?.role === 'admin'
  let list = APPS
  if (!isAdmin) {
    list = list.filter(a =>
      (!a.adminOnly) &&
      (a.package ? apps.canUsePackage(a.id) : (!a.feature || apps.isAvailable(a.feature)))
    )
  }
  if (device === 'mobile') {
    list = list.filter(a => {
      if (a.package) return (a.devices || ['desktop']).includes('mobile') && !!a.mobileEntry && a.mobilePortrait === true
      // 手机端「此电脑」与「文件」共用同一个移动文件应用，只展示一个入口
      if (a.id === 'thispc' || a.id === 'files') return false
      return MOBILE_CORE_IDS.has(a.id)
    })
  } else {
    list = list.filter(a => {
      if (!a.package) return true
      return (a.devices || ['desktop']).includes('desktop')
    })
  }
  return list
}

/** 当前用户能否使用某应用（与 visibleApps 的显隐规则保持一致）。
 *  管理员全通（不受 adminOnly/功能停用/组授权/个人禁用影响）；普通用户按核心功能/插件授权判定。
 *  windows.open 在真正开窗前必须调用，防止隐藏入口后仍被深链或旧窗口绕过。 */
export function canUseApp(id: string): boolean {
  const def = appDef(id)
  if (!def) return false
  const s = useSession()
  const apps = useAppState()
  if (s.user?.role === 'admin') return true
  if (def.adminOnly) return false
  if (def.package) return apps.canUsePackage(id)
  if (def.feature) return apps.isAvailable(def.feature)
  return true
}

/** 兼容旧调用：现在“可安装应用”全部由应用中心商店页展示。 */
export function installableApps() {
  return APPS.filter(a => a.package)
}

/** 核心应用 ID（供运行时/测试确认核心发行边界）。 */
export const CORE_APP_IDS = CORE_APPS.map(a => a.id)

// 当前用户能否使用离线下载（与后端一致：offline_http/bt 任一功能可用 且 用户组启用）
// 无权限时所有入口（设置页签/资源管理器右键/搜索面板）整体隐藏
export function canUseOffline(): boolean {
  const s = useSession()
  const apps = useAppState()
  return (apps.isAvailable('offline_http') || apps.isAvailable('bt')) && !!s.group?.allowOffline
}

export interface DesktopAppIcon { id: string; name: string; icon: string; appId: string; /** 用户自建桌面快捷方式（带角标、可重命名/删除） */ shortcut?: boolean }

/** 桌面图标控制器：图标列表（已按用户顺序排列）+ 拖拽排序回调 */
export interface DesktopIconsApi {
  icons: Ref<DesktopAppIcon[]>
  /** 拖拽开始：记录被拖图标（H5 拖拽必须 setData 才会进入 drop 阶段） */
  dragStart: (ic: DesktopAppIcon, e: DragEvent) => void
  /** 落到目标图标上：把被拖图标移到目标位置并持久化顺序 */
  drop: (ic: DesktopAppIcon) => void
}

/**
 * 桌面图标（三个主题桌面共用）：
 * base = 主题自有的固定图标（此电脑/回收站，名称随主题语言）；
 * 动态部分 = 全部可见应用（visibleApps()：管理员全量，普通用户按权限），
 * 随「可安装应用安装态」与「系统功能开关」响应式增删（安装/卸载立即生效，无需重挂桌面）。
 * 合并后的列表按用户持久化顺序（设置 KV desktop_icon_order）排列，顺序表缺项追加末尾。
 */
export function useDesktopIcons(base: DesktopAppIcon[]): DesktopIconsApi {
  const apps = useAppState()
  const session = useSession()
  const icons = ref<DesktopAppIcon[]>([...base])
  const dragId = ref('')
  const sync = () => {
    const vis = visibleApps()
    const baseIds = new Set(base.map(b => b.id))
    const visIds = new Set(vis.map(a => a.id))
    const dyn = vis
      .filter(a => !baseIds.has(a.id) && a.desktop === true)
      .map(a => ({ id: a.id, name: a.name, icon: a.icon, appId: a.id }))
    // 第三源：用户自建桌面快捷方式——应用被卸载/权限收回时图标隐藏（不删 KV，恢复即回）
    const scs: DesktopAppIcon[] = []
    for (const sc of apps.shortcuts) {
      const d = appDef(sc.appId)
      if (!d || !visIds.has(sc.appId)) continue
      scs.push({ id: sc.id, name: sc.name || d.name, icon: d.icon, appId: sc.appId, shortcut: true })
    }
    const merged: DesktopAppIcon[] = [...base, ...dyn, ...scs]
    // 「按名称」排序优先于自定义顺序（Windows 语义：排序覆盖拖拽顺序）
    icons.value = apps.iconSort === 'name'
      ? merged.slice().sort((a, b) => a.name.localeCompare(b.name, 'zh-Hans-CN'))
      : sortByOrder(merged, apps.iconOrder)
  }
  sync()
  // session.user 异步加载——adminOnly 应用（如管理控制台）必须等角色到位后再补同步；
  // allowed 随 /apps 加载到位后补同步（权限变更导致的应用显隐）；
  // loaded 翻转（未决→已决）保证 /apps 返回的瞬间图标按真实权限收敛；
  // iconOrder 与 installed 同批 KV 到位，翻转后再重排一次即得用户顺序
  watch([() => apps.loaded, () => apps.installed, () => apps.enabled, () => apps.allowed, () => apps.allowedApps.join(","), () => session.user?.role, () => apps.iconOrder, () => apps.shortcuts, () => apps.iconSort], sync)
  return {
    icons,
    dragStart(ic, e) {
      dragId.value = ic.id
      if (e.dataTransfer) {
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('text/plain', ic.id)
      }
    },
    drop(ic) {
      const from = dragId.value
      dragId.value = ''
      if (!from || from === ic.id) return
      // 立即写回顺序：iconOrder 是 sync 的依赖，watch 会在渲染前重排（无需手动改 icons）
      apps.setIconOrder(moveIcon(icons.value.map(x => x.id), from, ic.id))
    }
  }
}
