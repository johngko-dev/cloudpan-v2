import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'

const h = vi.hoisted(() => ({
  list: vi.fn(),
  me: vi.fn(),
  // rest 形参：mock 包装层透传调用参数（断言 KV key/value 用）
  get: vi.fn(async (..._a: any[]) => ({} as Record<string, string>)),
  set: vi.fn(async (..._a: any[]) => ({} as Record<string, string>))
}))

vi.mock('../api/modules', () => ({
  appsApi: { list: (...a: any[]) => h.list(...a) },
  accessApi: { me: (...a: any[]) => h.me(...a) },
  // 透传参数：断言 KV 写入的 key/value 需要（原 mock 丢参，故旧 spec 从未断言过 set 参数）
  settingsApi: { get: (...a: any[]) => h.get(...a), set: (...a: any[]) => h.set(...a) }
}))
vi.mock('./session', () => ({ useSession: () => ({ user: { id: 1, role: 'user' } }) }))

import { useAppState } from './appstate'

// /apps 拉取失败的语义：401 = 身份失效（未决，调用方踢登录）；
// 其他失败 = loadFailed（入口仍放行，但外壳提示可重试）
describe('appstate 功能权限加载语义', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    h.list.mockReset()
    h.me.mockReset()
    h.me.mockResolvedValue({ coreFeatures: [], allowedApps: [], allowedPolicies: [], permVersion: '1.0', isAdmin: false })
  })

  it('成功：loaded=true 且 loadFailed=false，权限按响应生效', async () => {
    h.list.mockResolvedValueOnce([
      { key: 'explorer', enabled: true, allowed: true },
      { key: 'terminal', enabled: false, allowed: true }
    ])
    h.me.mockResolvedValueOnce({ coreFeatures: ['explorer', 'terminal'], allowedApps: ['cadviewer'], allowedPolicies: [1], permVersion: '1.0', isAdmin: false })
    const s = useAppState()
    await expect(s.load()).resolves.toBe(true)
    expect(s.loaded).toBe(true)
    expect(s.loadFailed).toBe(false)
    expect(s.isOn('explorer')).toBe(true)
    expect(s.isOn('terminal')).toBe(false)
    expect(s.isAllowed('terminal')).toBe(true)
  })

  it('网络失败：loaded=true + loadFailed=true，权限 fail-closed 不回落全允许', async () => {
    h.list.mockRejectedValueOnce(new Error('Network Error'))
    const s = useAppState()
    await expect(s.load()).resolves.toBe(true)
    expect(s.loaded).toBe(true)
    expect(s.loadFailed).toBe(true)
    expect(s.isAvailable('explorer')).toBe(false)
    expect(s.isAvailable('terminal')).toBe(false)
    expect(s.canUsePackage('cadviewer')).toBe(false)
  })

  it('401：返回 false 且保持未决（不标记 loadFailed）', async () => {
    h.list.mockRejectedValueOnce({ response: { status: 401 } })
    const s = useAppState()
    await expect(s.load()).resolves.toBe(false)
    expect(s.loaded).toBe(false)
    expect(s.loadFailed).toBe(false)
    expect(s.isOn('explorer')).toBe(false)
  })

  it('重试成功后 loadFailed 归位', async () => {
    h.list.mockRejectedValueOnce(new Error('boom'))
    const s = useAppState()
    await s.load()
    expect(s.loadFailed).toBe(true)

    h.list.mockResolvedValueOnce([{ key: 'explorer', enabled: true, allowed: false }])
    h.me.mockResolvedValueOnce({ coreFeatures: [], allowedApps: [], allowedPolicies: [], permVersion: '1.1', isAdmin: false })
    await s.load()
    expect(s.loadFailed).toBe(false)
    expect(s.loaded).toBe(true)
    expect(s.isAllowed('explorer')).toBe(false)
  })
})
// 桌面快捷方式持久化（desktop_shortcuts KV）：解析容错 + CRUD 乐观更新 + fire-and-forget 写
describe('appstate 桌面快捷方式', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    h.list.mockReset()
    h.me.mockReset()
    h.me.mockResolvedValue({ coreFeatures: [], allowedApps: [], allowedPolicies: [], permVersion: '1.0', isAdmin: false })
    h.get.mockClear()
    h.set.mockClear()
  })

  it('loadInstalled：同批解析 shortcuts 键（坏条目丢弃、name 缺省 undefined）', async () => {
    h.get.mockResolvedValueOnce({
      installed_apps: '["mediacenter"]',
      desktop_icon_order: '["thispc"]',
      desktop_shortcuts: '[{"id":"sc_1","appId":"notepad","name":"备忘"},{"appId":"broken"},{"id":"sc_2","appId":"terminal"}]',
    })
    const s = useAppState()
    await s.loadInstalled()
    expect(s.installed).toEqual(['mediacenter'])
    expect(s.iconOrder).toEqual(['thispc'])
    expect(s.shortcuts).toEqual([
      { id: 'sc_1', appId: 'notepad', name: '备忘' },
      { id: 'sc_2', appId: 'terminal', name: undefined },
    ])
  })

  it('loadInstalled：坏 JSON 回退空数组（不抛）', async () => {
    h.get.mockResolvedValueOnce({ desktop_shortcuts: '{broken' })
    const s = useAppState()
    await s.loadInstalled()
    expect(s.shortcuts).toEqual([])
  })

  it('addShortcut：同应用只创建一次并返回同 id；fire-and-forget 写 KV', async () => {
    const s = useAppState()
    const id1 = s.addShortcut('notepad')
    const id2 = s.addShortcut('notepad')
    expect(id1).toBe(id2)
    expect(s.shortcuts.length).toBe(1)
    expect(h.set).toHaveBeenCalledWith('desktop_shortcuts', expect.stringContaining('notepad'))
  })

  it('renameShortcut trim/空串回落；removeShortcut 删除并写 KV', async () => {
    const s = useAppState()
    const id = s.addShortcut('terminal')
    s.renameShortcut(id, '  终端副本  ')
    expect(s.shortcuts[0].name).toBe('终端副本')
    s.renameShortcut(id, '   ')
    expect(s.shortcuts[0].name).toBeUndefined()
    s.removeShortcut(id)
    expect(s.shortcuts.length).toBe(0)
    expect(s.hasShortcut('terminal')).toBe(false)
    expect(h.set).toHaveBeenCalledWith('desktop_shortcuts', '[]')
  })

  it('removeShortcuts：一次批量删除多个快捷方式并只持久化一次，未命中不写入', () => {
    const s = useAppState()
    const a = s.addShortcut('notepad')
    const b = s.addShortcut('terminal')
    s.addShortcut('calculator')
    h.set.mockClear()

    s.removeShortcuts([a, b, 'not-exist'])
    expect(s.shortcuts.map(x => x.appId)).toEqual(['calculator'])
    expect(h.set).toHaveBeenCalledTimes(1)
    expect(h.set).toHaveBeenCalledWith('desktop_shortcuts', JSON.stringify([{ id: s.shortcuts[0].id, appId: 'calculator' }]))

    h.set.mockClear()
    s.removeShortcuts(['not-exist'])
    expect(h.set).not.toHaveBeenCalled()
  })
})
