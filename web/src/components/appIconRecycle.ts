// 回收站双状态图标的纯映射（AppIcon 与单测共用）
export const RECYCLE_ICON_NAME = 'recycle'
export const RECYCLE_FULL_ICON_NAME = 'recycleFull'

export const WIN12_RECYCLE_ICONS = {
  empty: 'apps/explorer/rb.svg',
  full: 'apps/explorer/rb-full.svg',
} as const

/** 图标名解析：空桶继续用 recycle，有文件切到 recycleFull（其它图标原样返回） */
export function resolveIconName(name: string, recycleFull: boolean): string {
  return name === RECYCLE_ICON_NAME && recycleFull ? RECYCLE_FULL_ICON_NAME : name
}

/** 回收站无障碍标签；非回收站图标不返回标签 */
export function recycleA11yLabel(name: string, recycleFull: boolean): string | undefined {
  if (name !== RECYCLE_ICON_NAME) return undefined
  return recycleFull ? '回收站（有文件）' : '回收站（空）'
}