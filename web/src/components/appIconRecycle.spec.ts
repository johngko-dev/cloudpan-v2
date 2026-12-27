import { describe, it, expect } from 'vitest'
// @ts-expect-error vitest 运行在 Node 环境；前端浏览器 tsconfig 未引入 @types/node
import { existsSync } from 'node:fs'
import {
  RECYCLE_FULL_ICON_NAME,
  WIN12_RECYCLE_ICONS,
  recycleA11yLabel,
  resolveIconName,
} from './appIconRecycle'

describe('回收站双状态图标映射', () => {
  it('空状态保持 recycle，有文件切到 recycleFull；其它图标不受影响', () => {
    expect(resolveIconName('recycle', false)).toBe('recycle')
    expect(resolveIconName('recycle', true)).toBe(RECYCLE_FULL_ICON_NAME)
    expect(resolveIconName('folder', true)).toBe('folder')
  })

  it('Win12 空/满使用两套不同资产，且文件都真实存在', () => {
    expect(WIN12_RECYCLE_ICONS.empty).toBe('apps/explorer/rb.svg')
    expect(WIN12_RECYCLE_ICONS.full).toBe('apps/explorer/rb-full.svg')
    expect(WIN12_RECYCLE_ICONS.full).not.toBe(WIN12_RECYCLE_ICONS.empty)
    const publicDir = new URL('../../public/icons/win12/', import.meta.url)
    expect(existsSync(new URL(WIN12_RECYCLE_ICONS.empty, publicDir))).toBe(true)
    expect(existsSync(new URL(WIN12_RECYCLE_ICONS.full, publicDir))).toBe(true)
  })

  it('无障碍标签区分有文件/空，非回收站不附加标签', () => {
    expect(recycleA11yLabel('recycle', true)).toContain('有文件')
    expect(recycleA11yLabel('recycle', false)).toContain('空')
    expect(recycleA11yLabel('folder', true)).toBeUndefined()
  })
})