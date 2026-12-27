// 任务中心等核心应用的前端准入判定：普通用户受 feature/包授权控制，管理员全通。
import { beforeEach, describe, expect, it, vi } from 'vitest'

const h = vi.hoisted(() => ({
  role: 'user' as 'user' | 'admin',
  core: new Set<string>(),
  pkgs: new Set<string>()
}))

vi.mock('./session', () => ({ useSession: () => ({ user: { id: 1, role: h.role } }) }))
vi.mock('./appstate', () => ({
  useAppState: () => ({
    loaded: true,
    isAvailable: (k: string) => h.core.has(k),
    canUsePackage: (id: string) => h.pkgs.has(id)
  })
}))

import { canUseApp, visibleApps } from './apps'

describe('canUseApp / visibleApps 任务中心门禁', () => {
  beforeEach(() => {
    h.role = 'user'
    h.core.clear()
    h.pkgs.clear()
  })

  it('普通用户无 tasks 授权：不可使用且桌面列表隐藏任务中心', () => {
    expect(canUseApp('tasks')).toBe(false)
    expect(visibleApps().some(a => a.id === 'tasks')).toBe(false)
  })

  it('普通用户获得 tasks 授权：可使用且桌面列表可见；无 feature 的基础应用仍可用', () => {
    h.core.add('tasks')
    expect(canUseApp('tasks')).toBe(true)
    expect(visibleApps().some(a => a.id === 'tasks')).toBe(true)
    expect(canUseApp('settings')).toBe(true)
    expect(canUseApp('admin')).toBe(false)
  })

  it('管理员全通：即便没有任何核心/包授权也能打开任务中心与管理台', () => {
    h.role = 'admin'
    expect(canUseApp('tasks')).toBe(true)
    expect(canUseApp('admin')).toBe(true)
    expect(visibleApps().some(a => a.id === 'tasks')).toBe(true)
  })
})