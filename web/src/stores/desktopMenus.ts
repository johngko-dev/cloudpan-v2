// 桌面/开始菜单右键菜单的纯逻辑 builder（三主题桌面共用，避免 win12/macos/deepin
// 三份漂移；纯函数便于单测，见 desktopMenus.spec.ts）。
// 菜单渲染器 ContextMenu.vue 只支持一级 children 子菜单——结构保持两层封顶。
import type { MenuItem } from './ui'
import type { AppDef, DesktopAppIcon } from './apps'

/** 桌面空白右键菜单的「创建应用快捷方式」项：children = 可启动应用（一级子菜单） */
export function blankShortcutMenu(apps: AppDef[], onPick: (appId: string) => void): MenuItem {
  return {
    label: '创建应用快捷方式',
    icon: 'link',
    children: apps.map(a => ({ label: a.name, icon: a.icon, onClick: () => onPick(a.id) })),
  }
}

/** 开始菜单应用图块右键菜单：打开 / 创建桌面快捷方式（已存在则禁用） */
export function appTileMenu(
  app: AppDef,
  opts: { hasShortcut: boolean; onOpen: () => void; onCreate: () => void },
): MenuItem[] {
  return [
    { label: '打开', icon: 'fwd', onClick: opts.onOpen },
    { separator: true },
    {
      label: opts.hasShortcut ? `${app.name}（已在桌面）` : '创建桌面快捷方式',
      icon: 'link',
      disabled: opts.hasShortcut,
      // 禁用项不挂回调（双保险：渲染器 disabled 不触发 + 纯函数层即不接）
      onClick: opts.hasShortcut ? undefined : opts.onCreate,
    },
  ]
}

/**
 * 桌面图标右键菜单：仅快捷方式图标返回定制菜单（打开/重命名/删除快捷方式）；
 * 主题自有图标与系统桌面图标返回 null，调用方保持原有菜单不变。
 */
export function shortcutIconMenu(
  ic: DesktopAppIcon,
  opts: { onOpen: () => void; onRename: () => void; onDelete: () => void },
): MenuItem[] | null {
  if (!ic.shortcut) return null
  return [
    { label: '打开', icon: 'fwd', onClick: opts.onOpen },
    { label: '重命名', icon: 'rename', onClick: opts.onRename },
    { separator: true },
    { label: '删除快捷方式', icon: 'trash', danger: true, onClick: opts.onDelete },
  ]
}