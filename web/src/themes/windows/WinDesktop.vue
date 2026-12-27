<template>
  <div ref="deskEl" class="desktop" :class="[wallpaperClass(session.wallpaper), { 'marquee-active': marqueeActive }]"
    @mousedown="onDeskMouseDown" @contextmenu.prevent="onDeskCtx" @dragover.prevent @drop="onDeskDrop">
    <div class="desktop-icons" :class="'isz-' + appstate.iconSize">
      <div v-for="ic in icons" :key="ic.id" class="desk-icon" :data-icon-id="ic.id" :aria-selected="isSelected(ic.id)"
        :class="{ selected: isSelected(ic.id), 'is-shortcut': ic.shortcut }" draggable="true"
        @mousedown.stop="onIconMouseDown(ic, $event)" @pointerup="onIconUp(ic, $event)" @dblclick="onIconDblClick(ic)" @contextmenu.stop.prevent="onIconCtx(ic, $event)"
        @dragstart="dragStart(ic, $event)" @dragover.prevent @drop.prevent="drop(ic)">
        <div class="ico"><AppIcon :name="ic.icon" :size="iconSz" /><span v-if="ic.shortcut" class="sc-badge"></span></div>
        <div class="lbl">{{ ic.name }}</div>
      </div>
    </div>

    <!-- 桌面天气卡（右上角；DOM 先于窗口层 → 被窗口盖住、盖住图标） -->
    <WeatherWidget />

    <!-- 窗口层 -->
    <!-- 多窗口必须用 TransitionGroup：Transition 只渲染第一个子节点，第二个窗口会被吞掉 -->
    <TransitionGroup name="win-anim">
      <WinWindowFrame v-for="w in store.visibleWins" :key="w.id" :win="w" />
    </TransitionGroup>

    <ContextMenu />
    <DialogHost />
    <AltTabSwitcher v-if="altTab" :wins="tabWins" :idx="altTabIdx" @pick="pickWin" @close="closeAltTab" />
    <HotkeysHelp v-if="helpOpen" @close="closeHelp" />
    <CommandPalette />
    <WinLock v-if="session.locked" @unlock="session.locked = false" />
    <TransferPanel v-if="transfer.visible" />
    <WinTaskBar />

    <div v-if="selRect" class="sel-rect" :style="selRect"></div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useSession } from '../../stores/session'
import { useWindows } from '../../stores/windows'
import { useTransfer } from '../../stores/transfer'
import { useContextMenu } from '../../stores/ui'
import { useToast, useUiDialog } from '../../stores/dialog'
import { useDesktopIcons, visibleApps, type DesktopAppIcon } from '../../stores/apps'
import { useAppState } from '../../stores/appstate'
import { useRecycle } from '../../stores/recycle'
import { blankShortcutMenu, selectionIconMenu } from '../../stores/desktopMenus'
import { useDesktopSelection } from '../../shell/useDesktopSelection'
import { fsApi } from '../../api/modules'
import { wallpaperClass } from '../../assets/wallpapers'
import WinWindowFrame from './WinWindowFrame.vue'
import WinTaskBar from './WinTaskBar.vue'
import WeatherWidget from '../../shell/WeatherWidget.vue'
import AltTabSwitcher from '../../shell/AltTabSwitcher.vue'
import HotkeysHelp from '../../shell/HotkeysHelp.vue'
import CommandPalette from '../../shell/CommandPalette.vue'
import { useShellHotkeys } from '../../shell/useShellHotkeys'
import WinLock from './WinLock.vue'
import ContextMenu from '../../shell/ContextMenu.vue'
import DialogHost from '../../shell/DialogHost.vue'
import TransferPanel from '../../shell/TransferPanel.vue'
import AppIcon from '../../components/AppIcon.vue'
import { isMobileLayout, isTouchLayout } from '../../utils/mobile'

const router = useRouter()
const session = useSession()
const store = useWindows()
const { altTab, altTabIdx, tabWins, pickWin, closeAltTab, helpOpen, closeHelp } = useShellHotkeys() // Alt+Tab 切换器 + 键盘分屏（桌面全局键位）
const transfer = useTransfer()
const ctx = useContextMenu()
const toast = useToast()
const uiDlg = useUiDialog()
const appstate = useAppState()
const recycle = useRecycle()
const iconSz = computed(() => ({ sm: 32, md: 44, lg: 56 })[appstate.iconSize])

const deskEl = ref<HTMLElement | null>(null)
type DeskIcon = DesktopAppIcon
const { icons, dragStart, drop } = useDesktopIcons([
  { id: 'thispc', name: '此电脑', icon: 'thispc', appId: 'explorer' },
  { id: 'recycle', name: '回收站', icon: 'recycle', appId: 'recycle' }
])
const {
  selRect, marqueeActive, isSelected, clearSelection, onIconMouseDown, onDeskMouseDown,
  prepareIconContext, blurDesktop,
} = useDesktopSelection({ icons, rootRef: deskEl, onDeleteShortcuts: deleteShortcuts })
onMounted(async () => {
  window.addEventListener('cp-close-window', (e: any) => store.close(e.detail))
  if (!session.user) {
    try { await session.loadMe() } catch { router.replace('/login'); return }
  }
})

// ---- 桌面图标启动：鼠标保持「双击打开」，手机布局下触屏改为「单击打开」 ----
// 触屏不处理单击会让用户以为点了没反应；同时要防住触屏的双击再启动一次
// （多开应用会被开出两个窗口）。鼠标路径完全不变。
function onIconUp(ic: DeskIcon, e: PointerEvent) {
  if (e.pointerType === 'mouse') return
  if (isMobileLayout()) launch(ic)
}
function onIconDblClick(ic: DeskIcon) {
  // 手机布局 + 触屏：单击已启动过，这里吞掉，避免重复
  if (isMobileLayout() && isTouchLayout()) return
  launch(ic)
}

function launch(ic: DeskIcon) {
  blurDesktop()
  if (ic.appId === 'recycle') { store.open('recycle', null, { title: '回收站', icon: 'recycle' }); return }
  if (ic.appId === 'explorer' || ic.appId === 'thispc') {
    store.open('explorer', { thispc: true }, { title: '此电脑', icon: 'thispc', w: 1000, h: 640 })
    return
  }
  store.open(ic.appId)
}

function onDeskCtx(e: MouseEvent) {
  clearSelection()
  // 演示站桌面右键：刷新 / 切换主题 / 个性化 / 关于（1:1 项目集）
  // 个性化（主题/深色）为管理员全局设置：非管理员（含游客）不显示这些入口
  const isAdmin = session.user?.role === 'admin'
  ctx.show(e.clientX, e.clientY, [
    { label: '刷新', icon: 'refresh', onClick: () => window.dispatchEvent(new CustomEvent('cp-refresh-explorer')) },
    // 像真电脑一样：桌面右键直接给应用快捷方式子菜单（一级 children，ContextMenu 支持）
    blankShortcutMenu(visibleApps().filter(a => a.id !== 'thispc' && a.id !== 'recycle'), appId => {
      appstate.addShortcut(appId)
      toast.success('已创建桌面快捷方式')
    }),
    // Windows 式查看/排序子菜单（偏好存用户 KV；按名称排序覆盖拖拽顺序）
    {
      label: '查看', icon: 'grid', children: [
        { label: '小图标', icon: 'list', checked: appstate.iconSize === 'sm', onClick: () => appstate.setIconSize('sm') },
        { label: '中图标', icon: 'list', checked: appstate.iconSize === 'md', onClick: () => appstate.setIconSize('md') },
        { label: '大图标', icon: 'list', checked: appstate.iconSize === 'lg', onClick: () => appstate.setIconSize('lg') },
      ],
    },
    {
      label: '排序方式', icon: 'list', children: [
        { label: '默认顺序', checked: appstate.iconSort === 'default', onClick: () => appstate.setIconSort('default') },
        { label: '按名称', checked: appstate.iconSort === 'name', onClick: () => appstate.setIconSort('name') },
      ],
    },
    { separator: true },
    ...(isAdmin ? [
      { label: session.dark ? '切换为浅色主题' : '切换为深色主题', icon: 'sun', onClick: () => session.setDark(!session.dark) },
      { label: '个性化', icon: 'settings', onClick: () => store.open('settings', { tab: 'person' }) },
    ] : []),
    { label: '显示桌面', icon: 'grid', onClick: () => store.minimizeAll() },
    { separator: true },
    { label: '关于 CloudPan', icon: 'info', onClick: () => store.open('settings', { tab: 'about' }) }
  ])
}

// 图标右键：Windows 式——回收站菜单带「清空回收站」（一键永久物理删除，空时禁用）
async function onIconCtx(ic: DeskIcon, e: MouseEvent) {
  // 右键未选中图标先单选；右键多选集合中的图标保留多选
  const selected = prepareIconContext(ic)
  const menu = selectionIconMenu(selected, {
    onOpen: (target) => launch(target),
    onRename: (target) => renameShortcut(target),
    onDelete: (ids) => deleteShortcuts(ids),
  })
  if (menu) {
    ctx.show(e.clientX, e.clientY, menu)
    return
  }
  if (ic.appId === 'recycle') {
    if (!recycle.syncedAt) await recycle.refresh()
    ctx.show(e.clientX, e.clientY, [
      { label: '打开', icon: 'fwd', onClick: () => launch(ic) },
      { separator: true },
      { label: '清空回收站', icon: 'trash', onClick: emptyRecycle, disabled: recycle.syncedAt > 0 && !recycle.hasItems }
    ])
    return
  }
  ctx.show(e.clientX, e.clientY, [
    { label: '打开', icon: 'fwd', onClick: () => launch(ic) },
    { label: '刷新', icon: 'refresh', onClick: () => window.dispatchEvent(new CustomEvent('cp-refresh-explorer')) },
    { separator: true },
    { label: '属性', icon: 'info', onClick: () => store.open('settings') }
  ])
}

// 一键永久清空：物理删除回收站内全部文件（含目录整树），配额同步退款；二次确认防误触
async function emptyRecycle() {
  const ok = await uiDlg.confirm('清空回收站', '将永久删除回收站内全部文件，不可恢复。', { danger: true, okText: '清空' })
  if (!ok) return
  try {
    await fsApi.recyclePurge([], true)
    toast.success('回收站已清空')
    await recycle.refresh()
    window.dispatchEvent(new CustomEvent('cp-refresh-recycle'))
  } catch (e: any) {
    toast.error('清空失败：' + (e?.message || e))
  }
}

// 从开始菜单拖应用图标到桌面 = 创建快捷方式（HTML5 DnD；触屏不支持拖拽，走右键菜单）
function onDeskDrop(e: DragEvent) {
  const appId = e.dataTransfer?.getData('application/x-cp-app')
  if (!appId) return
  e.preventDefault()
  appstate.addShortcut(appId)
  toast.success('已创建桌面快捷方式')
}

// 快捷方式重命名/删除（仅用户自建图标；base 图标不可删）
async function renameShortcut(ic: DeskIcon) {
  const name = await uiDlg.prompt('重命名快捷方式', ic.name, '保存')
  if (name === null) return
  appstate.renameShortcut(ic.id, name)
}

async function deleteShortcuts(ids: string[]) {
  const idSet = new Set(ids)
  const targets = icons.value.filter(ic => ic.shortcut && idSet.has(ic.id))
  if (!targets.length) return
  const single = targets.length === 1
  const ok = await uiDlg.confirm(
    single ? '删除快捷方式' : `删除 ${targets.length} 个快捷方式`,
    single
      ? `将删除桌面快捷方式「${targets[0].name}」，应用本体不受影响。`
      : `将删除选中的 ${targets.length} 个桌面快捷方式，应用本体不受影响。`,
    { danger: true, okText: '删除' },
  )
  if (!ok) return
  appstate.removeShortcuts(targets.map(ic => ic.id))
  toast.success(single ? `已删除快捷方式「${targets[0].name}」` : `已删除 ${targets.length} 个快捷方式`)
}

// 会话恢复
session.loadSite()
</script>
