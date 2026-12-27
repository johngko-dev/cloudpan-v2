import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const h = vi.hoisted(() => ({
  session: { user: null as null | { id: number; role: string } },
  recycleList: vi.fn(),
  token: 'tok'
}))

vi.mock('./session', () => ({ useSession: () => h.session }))
vi.mock('../api/modules', () => ({ fsApi: { recycleList: (...a: any[]) => h.recycleList(...a) } }))
vi.mock('../api/http', () => ({ getToken: () => h.token }))

import { useRecycle } from './recycle'

describe('全局回收站状态 store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    h.session.user = { id: 1, role: 'user' }
    h.token = 'tok'
    h.recycleList.mockReset()
  })

  it('0 → 有文件 → 0 时 hasItems 正确变化', () => {
    const s = useRecycle()
    expect(s.count).toBe(0)
    expect(s.hasItems).toBe(false)
    s.setCount(3)
    expect(s.hasItems).toBe(true)
    s.setCount(0)
    expect(s.hasItems).toBe(false)
  })

  it('refresh 按登录账号拉取条目数；未登录不发请求', async () => {
    h.recycleList.mockResolvedValueOnce([{ id: 1 }, { id: 2 }])
    const s = useRecycle()
    await s.refresh()
    expect(s.count).toBe(2)
    expect(s.hasItems).toBe(true)
    expect(h.recycleList).toHaveBeenCalledTimes(1)

    h.token = ''
    await s.refresh()
    expect(h.recycleList).toHaveBeenCalledTimes(1)
    expect(s.count).toBe(0)
  })

  it('切换账号立即清零，旧账号在途响应不能覆盖新账号', async () => {
    h.recycleList.mockResolvedValueOnce([{ id: 1 }, { id: 2 }, { id: 3 }])
    const s = useRecycle()
    await s.refresh()
    expect(s.count).toBe(3)

    let resolveB!: (v: any[]) => void
    h.recycleList.mockReturnValueOnce(new Promise(resolve => { resolveB = resolve }))
    h.session.user = { id: 2, role: 'user' }
    const pending = s.refresh()
    expect(s.count).toBe(0) // 身份变化立刻清空上一账号的“有文件”图标
    expect(s.owner).toBe('2:user')

    h.session.user = { id: 3, role: 'user' }
    s.syncIdentity()
    resolveB([{ id: 9 }])
    await pending
    expect(s.count).toBe(0)
    expect(s.owner).toBe('3:user')
  })

  it('请求失败保留当前状态，不把已有文件误显示成空', async () => {
    h.recycleList.mockResolvedValueOnce([{ id: 1 }])
    const s = useRecycle()
    await s.refresh()
    expect(s.hasItems).toBe(true)

    h.recycleList.mockRejectedValueOnce(new Error('network'))
    await s.refresh()
    expect(s.hasItems).toBe(true)
    expect(s.count).toBe(1)
  })
})