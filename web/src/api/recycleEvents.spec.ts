import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

const h = vi.hoisted(() => ({
  post: vi.fn(),
  events: [] as string[]
}))

vi.mock('./http', () => ({
  api: {},
  get: vi.fn(),
  post: (...a: any[]) => h.post(...a),
  put: vi.fn(),
  del: vi.fn(),
  getToken: vi.fn(() => ''),
  clearToken: vi.fn(),
}))

class FakeCustomEvent {
  type: string
  constructor(type: string) { this.type = type }
}

import { fsApi } from './modules'

describe('fsApi 回收站变更事件', () => {
  beforeEach(() => {
    h.post.mockReset()
    h.events.length = 0
    vi.stubGlobal('window', { dispatchEvent: (e: { type: string }) => { h.events.push(e.type) } })
    vi.stubGlobal('CustomEvent', FakeCustomEvent)
  })
  afterEach(() => { vi.unstubAllGlobals() })

  it('删除文件、重复清理、恢复、彻底删除/清空成功后派发 cp-recycle-changed', async () => {
    h.post.mockResolvedValue({})
    await fsApi.remove(1, ['/a.txt'])
    await fsApi.dupPurge(1, ['/b.txt'])
    await fsApi.recycleRestore([1])
    await fsApi.recyclePurge([1], false)
    await fsApi.recyclePurge([], true)
    expect(h.events).toEqual(Array(5).fill('cp-recycle-changed'))
  })

  it('请求失败不派发事件', async () => {
    h.post.mockRejectedValueOnce(new Error('denied'))
    await expect(fsApi.remove(1, ['/a.txt'])).rejects.toThrow('denied')
    expect(h.events).toEqual([])
  })
})