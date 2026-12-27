import { describe, it, expect } from 'vitest'
import {
  hitTestRect,
  normalizeRect,
  reconcileSelection,
  selectForContext,
  selectIcon,
  shortcutIdsOf,
} from './desktopSelection'
import type { DesktopAppIcon } from './apps'

const ids = ['thispc', 'recycle', 'notepad', 'terminal', 'settings']
const empty = { ids: [], anchor: null }

describe('桌面图标多选纯逻辑', () => {
  it('普通点击单选，并更新锚点', () => {
    expect(selectIcon(empty, ids, 'notepad')).toEqual({ ids: ['notepad'], anchor: 'notepad' })
    const prev = { ids: ['notepad'], anchor: 'notepad' }
    expect(selectIcon(prev, ids, 'terminal')).toEqual({ ids: ['terminal'], anchor: 'terminal' })
  })

  it('Ctrl/⌘ 切换单个图标，支持连续多选和取消', () => {
    let s = selectIcon(empty, ids, 'notepad')
    s = selectIcon(s, ids, 'terminal', { toggle: true })
    expect(s.ids).toEqual(['notepad', 'terminal'])
    s = selectIcon(s, ids, 'settings', { toggle: true })
    expect(s.ids).toEqual(['notepad', 'terminal', 'settings'])
    s = selectIcon(s, ids, 'terminal', { toggle: true })
    expect(s.ids).toEqual(['notepad', 'settings'])
    expect(s.anchor).toBe('terminal')
  })

  it('Shift 按桌面顺序从锚点连选；Ctrl+Shift 在原选区上追加范围', () => {
    let s = { ids: ['notepad'], anchor: 'notepad' }
    s = selectIcon(s, ids, 'settings', { range: true })
    expect(s.ids).toEqual(['notepad', 'terminal', 'settings'])
    expect(s.anchor).toBe('notepad')
    s = selectIcon({ ids: ['thispc'], anchor: 'thispc' }, ids, 'notepad', { range: true, toggle: true })
    expect(s.ids).toEqual(['thispc', 'recycle', 'notepad'])
  })

  it('右键已选中项保留多选，右键未选中项收拢为单选', () => {
    const cur = { ids: ['notepad', 'terminal'], anchor: 'notepad' }
    expect(selectForContext(cur, ids, 'terminal')).toEqual(cur)
    expect(selectForContext(cur, ids, 'settings')).toEqual({ ids: ['settings'], anchor: 'settings' })
  })

  it('图标列表变化后剔除不存在的选中项', () => {
    expect(reconcileSelection(['thispc', 'gone', 'notepad'], ids)).toEqual(['thispc', 'notepad'])
  })

  it('只提取选中项里的用户快捷方式，系统图标被排除', () => {
    const icons: DesktopAppIcon[] = [
      { id: 'thispc', name: '此电脑', icon: 'thispc', appId: 'explorer' },
      { id: 'recycle', name: '回收站', icon: 'recycle', appId: 'recycle' },
      { id: 'sc_1', name: '记事本', icon: 'notepad', appId: 'notepad', shortcut: true },
      { id: 'terminal', name: '终端', icon: 'terminal', appId: 'terminal' },
      { id: 'sc_2', name: '设置', icon: 'settings', appId: 'settings', shortcut: true },
    ]
    expect(shortcutIdsOf(['thispc', 'sc_1', 'terminal', 'sc_2'], icons)).toEqual(['sc_1', 'sc_2'])
    expect(shortcutIdsOf(['thispc', 'recycle'], icons)).toEqual([])
  })

  it('框选矩形规范化并命中相交图标', () => {
    const rect = normalizeRect(150, 120, 10, 20)
    expect(rect).toEqual({ left: 10, top: 20, right: 150, bottom: 120 })
    const boxes = [
      { id: 'a', box: { left: 0, top: 0, right: 80, bottom: 80 } },
      { id: 'b', box: { left: 60, top: 60, right: 140, bottom: 140 } },
      { id: 'c', box: { left: 200, top: 0, right: 260, bottom: 80 } },
    ]
    expect(hitTestRect(rect, boxes)).toEqual(['a', 'b'])
    expect(hitTestRect({ left: 300, top: 300, right: 320, bottom: 320 }, boxes)).toEqual([])
  })
})