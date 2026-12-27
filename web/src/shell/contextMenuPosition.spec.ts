import { describe, it, expect } from 'vitest'
import { computeSubmenuLayout } from './contextMenuPosition'

describe('ContextMenu 子菜单自适应定位', () => {
  it('右侧空间足够时在触发项右侧展开', () => {
    const l = computeSubmenuLayout(
      { left: 500, top: 300, right: 710, bottom: 330 },
      { width: 160, height: 420 },
      { width: 1920, height: 1080 },
    )
    expect(l.left).toBe(706)
    expect(l.top).toBe(294)
    expect(l.maxHeight).toBe(778)
  })

  it('右侧空间不足时翻到左侧展开', () => {
    const l = computeSubmenuLayout(
      { left: 1700, top: 300, right: 1910, bottom: 330 },
      { width: 160, height: 420 },
      { width: 1920, height: 1080 },
    )
    expect(l.left).toBe(1544)
    expect(l.top).toBe(294)
  })

  it('底部空间不足时整体上移，仍完整展示全部条目', () => {
    const l = computeSubmenuLayout(
      { left: 500, top: 760, right: 710, bottom: 790 },
      { width: 160, height: 420 },
      { width: 1920, height: 800 },
    )
    expect(l.top).toBe(372)
    expect(l.maxHeight).toBe(420)
  })

  it('子菜单高于视口时限制高度、贴顶并允许滚动', () => {
    const l = computeSubmenuLayout(
      { left: 500, top: 700, right: 710, bottom: 730 },
      { width: 160, height: 900 },
      { width: 1920, height: 600 },
    )
    expect(l.top).toBe(8)
    expect(l.maxHeight).toBe(584)
  })

  it('小屏左右空间都不足时限制在视口内', () => {
    const l = computeSubmenuLayout(
      { left: 80, top: 40, right: 290, bottom: 70 },
      { width: 220, height: 200 },
      { width: 360, height: 640 },
    )
    expect(l.left).toBe(8)
    expect(l.top).toBe(34)
  })
})