// dialog store 行为固化（2026-12-22 修复）：confirm/prompt/alert 覆写未关闭的旧对话框时，
// 旧 Promise 必须以取消语义 settle——否则旧调用方的 await 永远挂起
// （触发场景：双击菜单项/循环内重复调用）。
import { describe, it, expect, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useUiDialog } from './dialog'

describe('uiDialog store：旧对话框覆写', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('confirm 覆盖未关闭的 confirm：旧 Promise resolve false，新对话框接管', async () => {
    const s = useUiDialog()
    let oldSettled: boolean | undefined
    const p1 = s.confirm('A').then(v => { oldSettled = v })
    const p2 = s.confirm('B')
    await p1
    expect(oldSettled).toBe(false)
    expect(s.d?.title).toBe('B')
    s.ok()
    await expect(p2).resolves.toBe(true)
  })

  it('prompt 覆盖：旧 Promise resolve null（与 cancel 语义一致）', async () => {
    const s = useUiDialog()
    let old: string | null | undefined
    const p1 = s.prompt('A').then(v => { old = v })
    s.prompt('B')
    await p1
    expect(old).toBe(null)
  })

  it('alert 覆盖不挂起：旧 Promise 被 settle', async () => {
    const s = useUiDialog()
    let settled = false
    const p1 = s.alert('A').then(() => { settled = true })
    s.alert('B')
    await p1
    expect(settled).toBe(true)
  })

  it('常规 ok/cancel 语义不受影响', async () => {
    const s = useUiDialog()
    const p1 = s.confirm('A')
    s.cancel()
    await expect(p1).resolves.toBe(false)
    const p2 = s.prompt('A', 'x')
    s.ok()
    await expect(p2).resolves.toBe('x')
  })
})