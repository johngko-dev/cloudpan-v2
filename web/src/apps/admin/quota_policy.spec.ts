import { describe, it, expect, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

// state.ts 间接加载 session store（会读取 prefers-color-scheme），Node 测试环境补最小 matchMedia
const w = (globalThis as any).window
if (typeof w.matchMedia !== 'function') {
  w.matchMedia = () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} })
}
// Node 22+ 的 globalThis 可能"存在" localStorage 键但值为 undefined（未提供 --localstorage-file），
// 守卫必须检查可用性而不是键存在性，否则 session store 初始化即崩溃。
if (typeof (globalThis as any).localStorage?.getItem !== 'function') {
  const m = new Map<string, string>()
  ;(globalThis as any).localStorage = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => m.set(k, String(v)), removeItem: (k: string) => m.delete(k), clear: () => m.clear() }
}
setActivePinia(createPinia())
const state = await import('./state')

describe('用户组分盘配额表单', () => {
  beforeEach(() => { state.editGroup.value = { policyQuotas: [] } })
  it('切换到本盘自定义上限时默认给 1GB，避免显示 1 却提交 0', () => {
    state.setGroupPolicyQuotaMode(9, 'limited')
    expect(state.groupPolicyQuotaOf(9)).toEqual({ policyId: 9, mode: 'limited', bytes: 1 << 30 })
  })
  it('设置自定义 GB 后按字节保存，重新切回自定义保留已填值', () => {
    state.setGroupPolicyQuotaMode(9, 'limited')
    state.setGroupPolicyQuotaGB(9, 100)
    expect(state.groupPolicyQuotaOf(9).bytes).toBe(100 * (1 << 30))
    state.setGroupPolicyQuotaMode(9, 'default')
    state.setGroupPolicyQuotaMode(9, 'limited')
    expect(state.groupPolicyQuotaOf(9).bytes).toBe(100 * (1 << 30))
  })
})
