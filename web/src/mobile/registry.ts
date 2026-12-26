import { defineAsyncComponent, defineComponent, h, type Component } from 'vue'
import PackageHost from '../apps/PackageHost.vue'

const STALE_KEY = 'cp_chunk_stale'

function asyncMobile(loader: () => Promise<any>): Component {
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

// 移动端独立核心应用：不引用桌面端 Explorer / Settings / Recycle / TaskCenter。
const LOADERS: Record<string, () => Promise<any>> = {
  explorer: () => import('./files/MobileFiles.vue'),
  thispc: () => import('./files/MobileFiles.vue'),
  files: () => import('./files/MobileFiles.vue'),
  recycle: () => import('./files/MobileRecycle.vue'),
  tasks: () => import('./files/MobileTransfers.vue'),
  settings: () => import('./files/MobileSettings.vue'),
  appcenter: () => import('./MobileAppCenter.vue')
}

const COMPONENTS: Record<string, Component> = {}
for (const [id, loader] of Object.entries(LOADERS)) COMPONENTS[id] = asyncMobile(loader)

const packageComponents = new Map<string, Component>()
function packageComponent(id: string): Component {
  let c = packageComponents.get(id)
  if (!c) {
    c = defineComponent({
      name: `MobileStorePackage_${id}`,
      props: ['winId', 'props'],
      setup(p: any) {
        return () => h(PackageHost, { winId: p.winId, props: p.props, appId: id })
      }
    })
    packageComponents.set(id, c)
  }
  return c
}

export const MOBILE_CORE_IDS = new Set(Object.keys(LOADERS))

/** 移动端是否为自带页头的独立核心应用（隐藏 MobileAppFrame 默认标题栏） */
export function isStandaloneMobileApp(id: string): boolean {
  return MOBILE_CORE_IDS.has(id)
}

export function mobileAppComponent(id: string): Component | null {
  if (Object.prototype.hasOwnProperty.call(COMPONENTS, id)) return COMPONENTS[id]!
  return null
}

export function mobilePackageComponent(id: string): Component {
  return packageComponent(id)
}

/** 手机端只能打开移动核心应用（白名单）或已安装的商店包；管理台与桌面核心应用一律拒绝 */
export function canOpenMobileApp(id: string, isPackage: boolean): boolean {
  if (id === 'admin') return false
  if (MOBILE_CORE_IDS.has(id)) return true
  return isPackage
}

/** 移动端入口友好名称（不改桌面端 CORE_APPS） */
export function mobileAppLabel(id: string, fallback = ''): string {
  if (id === 'explorer' || id === 'thispc' || id === 'files') return fallback === '文件' ? '文件' : '文件'
  if (id === 'tasks') return '传输'
  if (id === 'recycle') return '回收站'
  return fallback || id
}
