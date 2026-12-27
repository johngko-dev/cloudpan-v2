/** 子菜单视口定位与限高计算（纯函数，便于单测）。
 * 返回的是相对视口的矩形位置与最大高度；调用方再换算为相对触发菜单项的偏移。 */
export interface ContextRect {
  left: number
  top: number
  right: number
  bottom: number
}

export interface Size {
  width: number
  height: number
}

export interface SubmenuLayout {
  left: number
  top: number
  maxHeight: number
}

export function computeSubmenuLayout(
  item: ContextRect,
  sub: Size,
  viewport: Size,
  margin = 8,
  gap = 4,
): SubmenuLayout {
  const maxLeft = Math.max(margin, viewport.width - margin - sub.width)
  let left = item.right - gap
  if (left > maxLeft) left = item.left - sub.width + gap
  left = Math.min(Math.max(left, margin), maxLeft)

  const maxViewportHeight = Math.max(0, viewport.height - margin * 2)
  const height = Math.min(sub.height, maxViewportHeight)
  let top = item.top - 6
  if (top + height > viewport.height - margin) top = viewport.height - margin - height
  top = Math.max(margin, top)

  return {
    left,
    top,
    maxHeight: Math.max(0, viewport.height - margin - top),
  }
}