import { defineAsyncComponent, defineComponent, h, type Component } from 'vue'
import type { ThemeDef, ThemeId } from './types'
import win12 from './windows'
import macos from './macos'
import deepin from './deepin'
import PackageHost from '../apps/PackageHost.vue'

// 主题包注册表：新增主题 = 新建 themes/<id>/ 目录 + 在此登记
export const THEMES: Partial<Record<ThemeId, ThemeDef>> = {
  win12,
  macos,
  deepin
}

export function availableThemes(): ThemeDef[] {
  return Object.values(THEMES)
}

/** 按 id 解析主题；未知 id 回落 win12（默认主题永远存在） */
export function resolveTheme(id?: string | null): ThemeDef {
  return (id && THEMES[id as ThemeId]) || THEMES.win12!
}

// ---- 应用组件注册表（统一入口，各主题窗口框架共用）----

// 懒加载应用组件；构建升级后旧页面的缓存 chunk 会 404，此时自动刷新一次以加载新资源，
// 避免用户看到空白窗口 / 旧功能（如升级前的伪终端）
const STALE_KEY = 'cp_chunk_stale'
function asyncApp(loader: () => Promise<any>): Component {
  return defineAsyncComponent({
    loader,
    onError(_err, retry, fail, attempts) {
      if (attempts <= 1 && !sessionStorage.getItem(STALE_KEY)) {
        sessionStorage.setItem(STALE_KEY, '1')
        setTimeout(() => location.reload(), 300)
        return
      }
      if (attempts <= 2) { retry(); return }
      fail()
    }
  })
}

// 核心桌面应用（随 GitHub 核心仓库发布，仅 9 个）。
// 其余应用一律由应用商店安装的 .cpapp 提供：组件不进入核心 bundle，
// 全部经 PackageHost 向宿主申请短时会话后，在 opaque origin 沙箱 iframe 中运行。
const APP_LOADERS: Record<string, () => Promise<any>> = {
  explorer: () => import('../apps/Explorer.vue'),
  thispc: () => import('../apps/Explorer.vue'),
  recycle: () => import('../apps/RecycleBin.vue'),
  tasks: () => import('../apps/TaskCenter.vue'),
  myshares: () => import('../apps/ShareCenter.vue'),
  shared: () => import('../apps/SharedBrowser.vue'),
  appcenter: () => import('../apps/AppCenter.vue'),
  settings: () => import('../apps/SettingsApp.vue'),
  admin: () => import('../apps/AdminConsole.vue')
}

const APP_COMPONENTS: Record<string, Component> = {}
for (const [k, loader] of Object.entries(APP_LOADERS)) APP_COMPONENTS[k] = asyncApp(loader)

const packageComponents = new Map<string, Component>()
function packageComponent(id: string): Component {
  let c = packageComponents.get(id)
  if (!c) {
    c = defineComponent({
      name: `StorePackage_${id}`,
      props: ['winId', 'props'],
      setup(p: any) {
        return () => h(PackageHost, { winId: p.winId, props: p.props, appId: id })
      }
    })
    packageComponents.set(id, c)
  }
  return c
}

export function appComponent(id: string): Component {
  if (Object.prototype.hasOwnProperty.call(APP_COMPONENTS, id)) return APP_COMPONENTS[id]
  return packageComponent(id)
}

let preloading = false
export function preloadApps() {
  if (preloading) return
  preloading = true
  const ids = ['explorer', 'recycle', 'settings', 'tasks', 'appcenter', 'myshares', 'shared']
  const start = () => ids.forEach((id, i) => {
    window.setTimeout(() => { APP_LOADERS[id]?.().catch(() => {}) }, 200 + i * 120)
  })
  if (typeof (window as any).requestIdleCallback === 'function') (window as any).requestIdleCallback(start, { timeout: 4000 })
  else window.setTimeout(start, 1200)
}
