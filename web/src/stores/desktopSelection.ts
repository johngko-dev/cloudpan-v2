// 桌面图标多选纯逻辑（三主题桌面共用，便于单测）。
// 与 DOM/拖拽排序解耦：所有函数只处理 id 顺序、选择集合和矩形坐标。

export interface SelectionSnapshot {
  ids: string[]
  anchor: string | null
}

export interface SelectionMods {
  /** Ctrl（macOS 同时兼容 ⌘）：切换单个图标选中态 */
  toggle?: boolean
  /** Shift：按当前桌面顺序从锚点连选到点击图标 */
  range?: boolean
}

export interface RectBox {
  left: number
  top: number
  right: number
  bottom: number
}

export interface SelectableIcon {
  id: string
  shortcut?: boolean
}

const uniq = (ids: string[]) => Array.from(new Set(ids))

/** 普通点击 / Ctrl(⌘) 点选 / Shift 连选（纯函数，不修改入参） */
export function selectIcon(
  current: SelectionSnapshot,
  orderedIds: string[],
  id: string,
  mods: SelectionMods = {},
): SelectionSnapshot {
  if (!orderedIds.includes(id)) return { ids: current.ids.filter(x => orderedIds.includes(x)), anchor: null }
  if (mods.range) {
    const anchorId = current.anchor && orderedIds.includes(current.anchor) ? current.anchor : id
    const a = orderedIds.indexOf(anchorId)
    const b = orderedIds.indexOf(id)
    const from = Math.min(a, b)
    const to = Math.max(a, b)
    const rangeIds = orderedIds.slice(from, to + 1)
    return {
      ids: mods.toggle ? uniq([...current.ids, ...rangeIds]) : rangeIds,
      anchor: anchorId,
    }
  }
  if (mods.toggle) {
    const next = current.ids.includes(id) ? current.ids.filter(x => x !== id) : [...current.ids, id]
    return { ids: next.filter(x => orderedIds.includes(x)), anchor: id }
  }
  return { ids: [id], anchor: id }
}

/** 右键：点在已选中的图标上保留多选集合；点在未选中图标上只选中它 */
export function selectForContext(current: SelectionSnapshot, orderedIds: string[], id: string): SelectionSnapshot {
  const ids = current.ids.filter(x => orderedIds.includes(x))
  if (ids.includes(id)) return { ids, anchor: current.anchor && orderedIds.includes(current.anchor) ? current.anchor : id }
  if (!orderedIds.includes(id)) return { ids, anchor: current.anchor }
  return { ids: [id], anchor: id }
}

/** 图标列表变化（卸载应用/权限收回/删除快捷方式）后剔除不存在的选中项 */
export function reconcileSelection(ids: string[], orderedIds: string[]): string[] {
  const exists = new Set(orderedIds)
  return ids.filter(id => exists.has(id))
}

/** 从选择集合中取出可删除的用户快捷方式 ID（系统图标不可删） */
export function shortcutIdsOf(selectedIds: string[], icons: SelectableIcon[]): string[] {
  const selected = new Set(selectedIds)
  return icons.filter(ic => ic.shortcut && selected.has(ic.id)).map(ic => ic.id)
}

/** 两个客户端坐标点规范化为 left/top 矩形 */
export function normalizeRect(x1: number, y1: number, x2: number, y2: number): RectBox {
  return {
    left: Math.min(x1, x2),
    top: Math.min(y1, y2),
    right: Math.max(x1, x2),
    bottom: Math.max(y1, y2),
  }
}

/** 框选命中：矩形与图标盒子有面积相交即选中 */
export function hitTestRect(rect: RectBox, boxes: { id: string; box: RectBox }[]): string[] {
  const out: string[] = []
  for (const item of boxes) {
    const b = item.box
    if (b.left < rect.right && b.right > rect.left && b.top < rect.bottom && b.bottom > rect.top) {
      out.push(item.id)
    }
  }
  return out
}