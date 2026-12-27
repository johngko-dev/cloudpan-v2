import { describe, it, expect } from 'vitest'
import { blankShortcutMenu, appTileMenu, shortcutIconMenu, selectionIconMenu } from './desktopMenus'
import type { AppDef, DesktopAppIcon } from './apps'

const app = (id: string): AppDef => ({ id, name: id, icon: 'file', w: 100, h: 100 })

describe('desktopMenus 右键菜单 builder', () => {
  it('blankShortcutMenu：children 映射应用列表，onClick 回传 appId', () => {
    const picked: string[] = []
    const m = blankShortcutMenu([app('notepad'), app('terminal')], id => picked.push(id))
    expect(m.label).toBe('创建应用快捷方式')
    expect(m.children?.length).toBe(2)
    expect(m.children?.[1].label).toBe('terminal')
    m.children?.[1].onClick?.()
    expect(picked).toEqual(['terminal'])
  })

  it('appTileMenu：已在桌面时创建项禁用且文案提示', () => {
    let created = false
    const m = appTileMenu(app('notepad'), { hasShortcut: true, onOpen: () => {}, onCreate: () => { created = true } })
    expect(m[0].label).toBe('打开')
    expect(m[2].disabled).toBe(true)
    expect(m[2].label).toContain('已在桌面')
    // 禁用项在纯函数层就不挂回调（双保险之一）
    expect(m[2].onClick).toBeUndefined()
    expect(created).toBe(false)
  })

  it('appTileMenu：未创建时可创建', () => {
    let created = false
    const m = appTileMenu(app('notepad'), { hasShortcut: false, onOpen: () => {}, onCreate: () => { created = true } })
    expect(m[2].disabled).toBeFalsy()
    expect(m[2].label).toBe('创建桌面快捷方式')
    m[2].onClick?.()
    expect(created).toBe(true)
  })

  it('shortcutIconMenu：非快捷方式返回 null；快捷方式含重命名与 danger 删除', () => {
    const opts = { onOpen: () => {}, onRename: () => {}, onDelete: () => {} }
    const base: DesktopAppIcon = { id: 'thispc', name: '此电脑', icon: 'thispc', appId: 'explorer' }
    expect(shortcutIconMenu(base, opts)).toBeNull()
    const sc: DesktopAppIcon = { ...base, id: 'sc_1', shortcut: true }
    const m = shortcutIconMenu(sc, opts)
    expect(m).not.toBeNull()
    const items = m!.filter(x => !x.separator)
    expect(items.map(x => x.label)).toEqual(['打开', '重命名', '删除快捷方式'])
    expect(items[2].danger).toBe(true)
  })

  it('selectionIconMenu：多选只统计并删除快捷方式，混选不含系统图标；无快捷方式返回 null', () => {
    const deleted: string[][] = []
    const opts = { onOpen: () => {}, onRename: () => {}, onDelete: (ids: string[]) => deleted.push(ids) }
    const thispc: DesktopAppIcon = { id: 'thispc', name: '此电脑', icon: 'thispc', appId: 'explorer' }
    const sc1: DesktopAppIcon = { id: 'sc_1', name: '记事本', icon: 'notepad', appId: 'notepad', shortcut: true }
    const sc2: DesktopAppIcon = { id: 'sc_2', name: '终端', icon: 'terminal', appId: 'terminal', shortcut: true }

    expect(selectionIconMenu([thispc], opts)).toBeNull()
    expect(selectionIconMenu([thispc, sc1, sc2], opts)?.map(x => x.label)).toEqual(['删除 2 个快捷方式'])
    selectionIconMenu([thispc, sc1, sc2], opts)![0].onClick?.()
    expect(deleted).toEqual([['sc_1', 'sc_2']])
    expect(selectionIconMenu([thispc, sc1], opts)?.map(x => x.label)).toEqual(['删除 1 个快捷方式'])

    const single = selectionIconMenu([sc1], opts)
    expect(single?.filter(x => !x.separator).map(x => x.label)).toEqual(['打开', '重命名', '删除快捷方式'])
  })
})