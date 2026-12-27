import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import type { DesktopAppIcon } from '../stores/apps'
import {
  hitTestRect,
  normalizeRect,
  reconcileSelection,
  selectForContext,
  selectIcon,
  shortcutIdsOf,
} from '../stores/desktopSelection'
import { isTouchLayout } from '../utils/mobile'

export interface RectStyle {
  left: string
  top: string
  width: string
  height: string
}

export interface DesktopSelectionOptions {
  icons: Ref<DesktopAppIcon[]>
  rootRef: Ref<HTMLElement | null>
  /** Delete 键 / 右键菜单统一走调用方的确认弹窗与批量删除 */
  onDeleteShortcuts: (ids: string[]) => void | Promise<void>
}

const sameSet = (a: Set<string>, b: string[]) => a.size === b.length && b.every(id => a.has(id))

/**
 * 三主题桌面共用的鼠标多选控制器：
 * - 单击单选；Ctrl/⌘ 点选切换；Shift 按图标顺序连选；
 * - 空白区域按下拖动框选（Ctrl/⌘/Shift 可追加），空白单击清空；
 * - 右键保留/收拢选区；Delete（macOS Cmd+Backspace）批量删除选中的快捷方式。
 */
export function useDesktopSelection(opts: DesktopSelectionOptions) {
  const selectedIds = ref<Set<string>>(new Set())
  const anchorId = ref<string | null>(null)
  const selRect = ref<RectStyle | null>(null)
  const marqueeActive = ref(false)
  const desktopFocused = ref(false)
  /** 框选开始前的选区（Ctrl/⌘/Shift 追加框选时用） */
  let marqueeBase = new Set<string>()
  let stopMarquee: (() => void) | null = null

  const orderedIds = () => opts.icons.value.map(ic => ic.id)
  const snapshot = () => ({ ids: Array.from(selectedIds.value), anchor: anchorId.value })
  const apply = (ids: string[], anchor: string | null) => {
    selectedIds.value = new Set(ids)
    anchorId.value = anchor
  }
  const clearSelection = () => apply([], null)
  const isSelected = (id: string) => selectedIds.value.has(id)
  const selectedIcons = computed(() => opts.icons.value.filter(ic => selectedIds.value.has(ic.id)))
  const selectedShortcutIds = computed(() => shortcutIdsOf(Array.from(selectedIds.value), opts.icons.value))

  watch(
    () => opts.icons.value.map(ic => ic.id).join('\u0000'),
    () => {
      const ids = orderedIds()
      const next = reconcileSelection(Array.from(selectedIds.value), ids)
      if (!sameSet(selectedIds.value, next)) selectedIds.value = new Set(next)
      if (anchorId.value && !ids.includes(anchorId.value)) anchorId.value = null
    },
  )

  function onDeskCaptureDown(e: MouseEvent) {
    const root = opts.rootRef.value
    const target = e.target as HTMLElement | null
    if (!root || !target) return
    // 只有点在桌面空白或桌面图标上才算桌面获得焦点；点进窗口/菜单/停靠栏后不再响应 Delete
    desktopFocused.value = target === root || !!target.closest('.desktop-icons')
  }

  function blurDesktop() { desktopFocused.value = false }

  function onIconMouseDown(ic: DesktopAppIcon, e: MouseEvent) {
    if (e.button !== 0) return
    const next = selectIcon(snapshot(), orderedIds(), ic.id, {
      toggle: e.ctrlKey || e.metaKey,
      range: e.shiftKey,
    })
    apply(next.ids, next.anchor)
  }

  function prepareIconContext(ic: DesktopAppIcon): DesktopAppIcon[] {
    const next = selectForContext(snapshot(), orderedIds(), ic.id)
    apply(next.ids, next.anchor)
    return opts.icons.value.filter(x => next.ids.includes(x.id))
  }

  function iconBoxes() {
    const root = opts.rootRef.value
    if (!root) return []
    const rootRect = root.getBoundingClientRect()
    const byId = new Map<string, { id: string; box: { left: number; top: number; right: number; bottom: number } }>()
    root.querySelectorAll<HTMLElement>('.desk-icon[data-icon-id]').forEach((el) => {
      const id = el.dataset.iconId || ''
      const r = el.getBoundingClientRect()
      if (!id || !r.width || !r.height) return
      byId.set(id, {
        id,
        box: {
          left: r.left - rootRect.left,
          top: r.top - rootRect.top,
          right: r.right - rootRect.left,
          bottom: r.bottom - rootRect.top,
        },
      })
    })
    // 按当前桌面图标顺序输出，保证与 Shift 连选/渲染顺序一致
    return orderedIds().map(id => byId.get(id)).filter((x): x is NonNullable<typeof x> => !!x)
  }

  function onDeskMouseDown(e: MouseEvent) {
    if (e.button !== 0) return
    if (isTouchLayout()) return
    const root = opts.rootRef.value
    const target = e.target as HTMLElement | null
    if (!root || !target) return
    // 仅桌面空白（根节点或图标容器空隙）启动框选；窗口/菜单/Dock/图标自身不触发
    const isBlank = target === root || target.classList.contains('desktop-icons')
    if (!isBlank) return

    stopMarquee?.()
    e.preventDefault()
    const rootRect = root.getBoundingClientRect()
    const startX = e.clientX - rootRect.left
    const startY = e.clientY - rootRect.top
    const additive = e.ctrlKey || e.metaKey || e.shiftKey
    marqueeBase = additive ? new Set(selectedIds.value) : new Set()
    if (!additive) clearSelection()

    let moved = false
    marqueeActive.value = true

    const onMove = (ev: MouseEvent) => {
      if (ev.buttons === 0) { finish(); return }
      const x = ev.clientX - rootRect.left
      const y = ev.clientY - rootRect.top
      if (!moved && Math.hypot(x - startX, y - startY) < 3) return
      moved = true
      const rect = normalizeRect(startX, startY, x, y)
      selRect.value = {
        left: rect.left + 'px',
        top: rect.top + 'px',
        width: (rect.right - rect.left) + 'px',
        height: (rect.bottom - rect.top) + 'px',
      }
      const hit = hitTestRect(rect, iconBoxes())
      const next = additive ? Array.from(new Set([...marqueeBase, ...hit])) : hit
      apply(next, null)
    }
    const finish = () => {
      window.removeEventListener('mousemove', onMove)
      window.removeEventListener('mouseup', finish)
      window.removeEventListener('blur', finish)
      stopMarquee = null
      marqueeActive.value = false
      selRect.value = null
    }
    stopMarquee = finish
    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', finish)
    window.addEventListener('blur', finish)
  }

  function onKeydown(e: KeyboardEvent) {
    if (!desktopFocused.value || e.defaultPrevented || e.isComposing) return
    const t = e.target as HTMLElement | null
    if (t && (
      t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable ||
      t.closest('.window, .dialog-mask, .ctx-menu, .ctx-sub, .w12-dockbox, .w12-taskbar, .mac-dock, .mac-menubar, .dde-dock, .dde-launcher')
    )) return
    // Delete（Windows/Linux）或 Cmd+Backspace（macOS）删除选中的快捷方式
    const del = e.key === 'Delete' || (e.key === 'Backspace' && e.metaKey)
    if (del) {
      const ids = selectedShortcutIds.value
      if (!ids.length) return
      e.preventDefault()
      void opts.onDeleteShortcuts(ids)
      return
    }
    if (e.key === 'Escape' && selectedIds.value.size) {
      e.preventDefault()
      clearSelection()
    }
  }

  onMounted(() => {
    opts.rootRef.value?.addEventListener('mousedown', onDeskCaptureDown, true)
    window.addEventListener('keydown', onKeydown)
  })
  onBeforeUnmount(() => {
    opts.rootRef.value?.removeEventListener('mousedown', onDeskCaptureDown, true)
    stopMarquee?.()
    window.removeEventListener('keydown', onKeydown)
  })

  return {
    selectedIds,
    selectedIcons,
    selectedShortcutIds,
    selRect,
    marqueeActive,
    desktopFocused,
    isSelected,
    clearSelection,
    onDeskCaptureDown,
    onIconMouseDown,
    onDeskMouseDown,
    prepareIconContext,
    blurDesktop,
    focusDesktop: () => { desktopFocused.value = true },
  }
}