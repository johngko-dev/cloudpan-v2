// 重型应用并发上限（HEAVY_MAX=2，2026-12-20 性能优化引入）的行为固化：
// 编辑器类超限聚焦已有实例（绝不替用户关闭，防丢未保存内容）；
// 查看类超限关最旧实例让位新窗（无未保存态，新 props 必须生效）；
// 非重型应用多开行为不受影响。
// 重依赖（session/registry/appstate）全部 mock，只测 store 纯逻辑——node 环境无 DOM，
// isMobileLayout 自带 typeof document 守卫（false），minimize 的 DOM 探测有 try/catch。
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'

vi.mock('./session', () => ({ useSession: () => ({ osTheme: 'win12', user: { id: 1, role: 'user' } }) }))
vi.mock('./appstate', () => ({ useAppState: () => ({ isAvailable: () => true, canUsePackage: () => true, loaded: true }) }))
vi.mock('../themes/registry', () => ({
  resolveTheme: () => ({ geometry: { top: 0, bottom: 50, left: 0, right: 0 }, snapEdges: true, wallpapers: [] })
}))

import { useWindows } from './windows'
import { syncPackages } from './apps'

describe('windows store：重型应用并发上限', () => {
  beforeEach(() => {
    // setup.ts 已把 window 兜底为 globalThis；open() 读视口尺寸算窗口几何
    ;(globalThis as any).innerWidth = 1440
    ;(globalThis as any).innerHeight = 900
    setActivePinia(createPinia())
    // 核心不再内置重型应用；用已安装包清单模拟商店包，验证同一并发上限纯逻辑
    const pkg = (id: string, w: any) => ({ appId: id, version: '1.0.0', enabled: true, privileged: false, allowed: true, manifest: { schemaVersion: 1, id, name: id, version: '1.0.0', hostApi: '^1.0', runtime: 'web', entry: 'index.html', permissions: [], window: w } })
    syncPackages([pkg('yunhui', { width: 1200, height: 800, multi: true, heavy: true }), pkg('cadviewer', { width: 1200, height: 800, multi: true, heavy: true, unmountOnMinimize: true })] as any)
  })

  it('编辑器类（yunhui）：连开 3 次仍是 2 个窗口，第 3 次聚焦已有实例', () => {
    const s = useWindows()
    const a = s.open('yunhui')
    s.open('yunhui')
    const third = s.open('yunhui')
    const wins = s.wins.filter(w => w.app === 'yunhui')
    expect(wins.length).toBe(2)
    expect(wins.map(w => w.id)).toContain(third) // 第 3 次返回的是已有实例 id
    expect(s.activeId).toBe(third)
    expect(a).not.toBe(third)
  })

  it('查看类（cadviewer）：超限时关最旧实例，新实例带新 props 打开', () => {
    const s = useWindows()
    s.open('cadviewer', { path: '/a.dwg' })
    s.open('cadviewer', { path: '/b.dwg' })
    const third = s.open('cadviewer', { path: '/c.dwg' })
    const wins = s.wins.filter(w => w.app === 'cadviewer')
    expect(wins.length).toBe(2)
    // 最旧（/a）被关：剩下 /b 与新开的 /c
    expect(wins.map(w => w.props.path).sort()).toEqual(['/b.dwg', '/c.dwg'])
    expect(wins.some(w => w.id === third)).toBe(true)
  })

  it('非重型应用不受上限影响（explorer 可多开）', () => {
    const s = useWindows()
    for (let i = 0; i < 4; i++) s.open('explorer')
    expect(s.wins.filter(w => w.app === 'explorer').length).toBe(4)
  })

  it('单实例应用仍优先聚焦（thispc 非 multi 非 heavy）', () => {
    const s = useWindows()
    const a = s.open('thispc')
    const b = s.open('thispc')
    expect(a).toBe(b)
    expect(s.wins.length).toBe(1)
  })
})