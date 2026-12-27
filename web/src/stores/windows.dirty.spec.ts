// 窗口未保存关闭保护（ui.setDirty → PackageHost 确认层）的 store 纯逻辑固化：
// 脏窗口关闭先拦截且不销毁窗口；取消保持打开；不保存/强制关闭才移出并清理脏状态；
// 干净窗口与未上报脏状态的旧插件行为保持不变（直接关闭）。
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'

vi.mock('./session', () => ({ useSession: () => ({ osTheme: 'win12', user: { id: 1, role: 'user' } }) }))
vi.mock('./appstate', () => ({ useAppState: () => ({ isAvailable: () => true, canUsePackage: () => true, loaded: true }) }))
vi.mock('../themes/registry', () => ({
  resolveTheme: () => ({ geometry: { top: 0, bottom: 50, left: 0, right: 0 }, snapEdges: true, wallpapers: [] })
}))

import { useWindows } from './windows'
import { syncPackages } from './apps'

describe('windows store：未保存关闭保护', () => {
  beforeEach(() => {
    ;(globalThis as any).innerWidth = 1440
    ;(globalThis as any).innerHeight = 900
    setActivePinia(createPinia())
    const pkg = (id: string) => ({
      appId: id, version: '1.0.0', enabled: true, privileged: false, allowed: true,
      manifest: { schemaVersion: 1, id, name: id, version: '1.0.0', hostApi: '^1.0', runtime: 'binary', entry: 'index.html', permissions: [], window: { width: 1200, height: 800 } }
    })
    syncPackages([pkg('yunhui'), pkg('notepad')] as any)
  })

  it('脏窗口关闭被拦截：窗口保留、记录 pendingCloseId 并聚焦', () => {
    const s = useWindows()
    const id = s.open('yunhui')
    const other = s.open('notepad')
    s.focus(other)
    s.setDirty(id, true)
    expect(s.close(id)).toBe(false)
    expect(s.wins.some(w => w.id === id)).toBe(true)
    expect(s.pendingCloseId).toBe(id)
    expect(s.activeId).toBe(id)
    expect(s.dirtyWins[id]).toBe(true)
  })

  it('取消关闭只清除待确认状态，脏标记与窗口保留', () => {
    const s = useWindows()
    const id = s.open('yunhui')
    s.setDirty(id, true)
    s.close(id)
    s.cancelClose()
    expect(s.pendingCloseId).toBeNull()
    expect(s.wins.some(w => w.id === id)).toBe(true)
    expect(s.dirtyWins[id]).toBe(true)
  })

  it('不保存（强制关闭）移除窗口并清理脏状态', () => {
    const s = useWindows()
    const id = s.open('yunhui')
    s.setDirty(id, true)
    s.close(id)
    expect(s.close(id, true)).toBe(true)
    expect(s.wins.some(w => w.id === id)).toBe(false)
    expect(s.pendingCloseId).toBeNull()
    expect(s.dirtyWins[id]).toBeUndefined()
  })

  it('保存后 setDirty(false) 再关闭直接通过', () => {
    const s = useWindows()
    const id = s.open('yunhui')
    s.setDirty(id, true)
    s.setDirty(id, false)
    expect(s.dirtyWins[id]).toBeUndefined()
    expect(s.close(id)).toBe(true)
    expect(s.wins.some(w => w.id === id)).toBe(false)
    expect(s.pendingCloseId).toBeNull()
  })

  it('旧插件从未上报脏状态：关闭行为与原先一致', () => {
    const s = useWindows()
    const id = s.open('notepad')
    expect(s.close(id)).toBe(true)
    expect(s.wins.some(w => w.id === id)).toBe(false)
  })

  it('重型查看类替换最旧窗口走强制关闭，不被旧脏状态卡住', () => {
    const s = useWindows()
    const pkg = (id: string, w: any) => ({ appId: id, version: '1.0.0', enabled: true, privileged: false, allowed: true, manifest: { schemaVersion: 1, id, name: id, version: '1.0.0', hostApi: '^1.0', runtime: 'web', entry: 'index.html', permissions: [], window: w } })
    syncPackages([pkg('cadviewer', { width: 1200, height: 800, multi: true, heavy: true, unmountOnMinimize: true })] as any)
    const a = s.open('cadviewer', { path: '/a.dwg' })
    s.open('cadviewer', { path: '/b.dwg' })
    s.setDirty(a, true)
    s.open('cadviewer', { path: '/c.dwg' })
    expect(s.wins.some(w => w.id === a)).toBe(false)
    expect(s.dirtyWins[a]).toBeUndefined()
  })

  it('setDirty 对不存在的窗口调用无副作用', () => {
    const s = useWindows()
    s.setDirty(999, true)
    expect(s.dirtyWins[999]).toBeUndefined()
  })
})