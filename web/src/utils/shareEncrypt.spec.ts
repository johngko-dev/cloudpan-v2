// 加密分享属主侧流水线行为固化（2026-12-22 修复）：
// ① 收集/校验在创建分享之前——超 MAX_FILES 或空目录直接抛错，零分享残留；
// ② walk 触顶不再静默截断（旧版先建分享后收集、达 500 静默 return，
//    用户无感少分享 100+ 文件，且 `files.length > MAX_FILES` 是永假死代码）。
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { get, post } from '../api/http'

vi.mock('../api/http', () => ({
  get: vi.fn(),
  post: vi.fn(),
  getToken: vi.fn(() => 'tok')
}))
vi.mock('./crypto', () => ({
  genEncSalt: vi.fn(() => 'salt'),
  encEncryptBytes: vi.fn((_p: string, _s: string, b: Uint8Array) => b)
}))

import { createEncryptedShare } from './shareEncrypt'

const mockedGet = vi.mocked(get)
const mockedPost = vi.mocked(post)

function flatDir(n: number) {
  return { items: Array.from({ length: n }, (_, i) => ({ name: `f${i}.txt`, isDir: false, path: `/f${i}.txt`, modTime: 1 })) }
}

const plan = { policyId: 1, path: '/', isDir: true, password: 'pass' }

describe('createEncryptedShare：先收集后建分享 + 截断抛错', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    globalThis.fetch = vi.fn(async () => new Response('raw', { status: 200 })) as never
  })

  it('超过 MAX_FILES(500) 抛错，且不创建分享记录', async () => {
    mockedGet.mockImplementation((async (url: string) => {
      if (String(url).includes('/fs/list')) return flatDir(501)
      throw new Error('unexpected get: ' + url)
    }) as never)
    await expect(createEncryptedShare(plan, {})).rejects.toThrow(/文件数超过/)
    expect(mockedPost).not.toHaveBeenCalled()
  })

  it('空目录抛错，且不创建分享记录', async () => {
    mockedGet.mockResolvedValue({ items: [] } as never)
    await expect(createEncryptedShare(plan, {})).rejects.toThrow(/没有文件/)
    expect(mockedPost).not.toHaveBeenCalled()
  })

  it('恰好 500 个文件不算截断，正常走创建+加密上传', async () => {
    mockedGet.mockResolvedValue(flatDir(500) as never)
    mockedPost.mockImplementation((async (url: string) => {
      if (url === '/shares') return { id: 7, token: 'tk' }
      return {}
    }) as never)
    const r = await createEncryptedShare(plan, {})
    expect(r.count).toBe(500)
    expect(r.token).toBe('tk')
  })

  it('正常路径：先建分享、逐文件加密上传（2 文件）', async () => {
    mockedGet.mockResolvedValue(flatDir(2) as never)
    const posted: string[] = []
    mockedPost.mockImplementation((async (url: string) => {
      posted.push(String(url))
      if (url === '/shares') return { id: 7, token: 'tk' }
      return {}
    }) as never)
    const r = await createEncryptedShare(plan, {})
    expect(r.count).toBe(2)
    expect(posted[0]).toBe('/shares') // 创建分享必须先于任何 encrypt-file 上传
    expect(posted.length).toBe(3)
  })
})