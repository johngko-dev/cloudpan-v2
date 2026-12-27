<template>
  <div ref="deskEl" class="desktop" :class="[wallpaperClass(session.wallpaper), { 'marquee-active': marqueeActive }]"
    @mousedown="onDeskMouseDown" @contextmenu.prevent="onDeskCtx">
    <div class="desktop-icons">
      <div v-for="ic in icons" :key="ic.id" class="desk-icon" :data-icon-id="ic.id" :aria-selected="isSelected(ic.id)"
        :class="{ selected: isSelected(ic.id), 'is-shortcut': ic.shortcut }" draggable="true"
        @mousedown.stop="onIconMouseDown(ic, $event)" @pointerup="onIconUp(ic, $event)" @dblclick="onIconDblClick(ic)" @contextmenu.stop.prevent="onIconCtx(ic, $event)"
        @dragstart="dragStart(ic, $event)" @dragover.prevent @drop.prevent="drop(ic)">
        <div class="ico"><AppIcon :name="ic.icon" :size="44" /><span v-if="ic.shortcut" class="sc-badge"></span></div>
        <div class="lbl">{{ ic.name }}</div>
      </div>
    </div>

    <!-- 桌面天气卡（右上角；mac.css --shell-top:24px 使其落在菜单栏下方） -->
    <WeatherWidget />

    <!-- 窗口层 -->
    <!-- 多窗口必须用 TransitionGroup：Transition 只渲染第一个子节点，第二个窗口会被吞掉 -->
    <TransitionGroup name="win-anim">
      <MacWindowFrame v-for="w in store.visibleWins" :key="w.id" :win="w" />
    </TransitionGroup>

    <MacMenuBar />
    <MacDock @launchpad="launchpad = true" />
    <MacLaunchpad v-if="launchpad" @close="launchpad = false" />

    <ContextMenu />
    <DialogHost />
    <AltTabSwitcher v-if="altTab" :wins="tabWins" :idx="altTabIdx" @pick="pickWin" @close="closeAltTab" />
    <HotkeysHelp v-if="helpOpen" @close="closeHelp" />
    <CommandPalette />
    <MacLock v-if="session.locked" @unlock="session.locked = false" />
    <TransferPanel v-if="transfer.visible" />
    <div v-if="selRect" class="sel-rect" :style="selRect"></div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { useSession } from '../../stores/session'
import { useWindows } from '../../stores/windows'
import { useTransfer } from '../../stores/transfer'
import { useContextMenu } from '../../stores/ui'
import { useDesktopIcons, visibleApps, type DesktopAppIcon } from '../../stores/apps'
import { useAppState } from '../../stores/appstate'
import { useToast, useUiDialog } from '../../stores/dialog'
import { blankShortcutMenu, selectionIconMenu } from '../../stores/desktopMenus'
import { useDesktopSelection } from '../../shell/useDesktopSelection'
import { wallpaperClass } from '../../assets/wallpapers'
import MacWindowFrame from './MacWindowFrame.vue'
import MacMenuBar from './MacMenuBar.vue'
import WeatherWidget from '../../shell/WeatherWidget.vue'
import AltTabSwitcher from '../../shell/AltTabSwitcher.vue'
import HotkeysHelp from '../../shell/HotkeysHelp.vue'
import CommandPalette from '../../shell/CommandPalette.vue'
import { useShellHotkeys } from '../../shell/useShellHotkeys'
import MacDock from './MacDock.vue'
import MacLaunchpad from './MacLaunchpad.vue'
import MacLock from './MacLock.vue'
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
const appstate = useAppState()
const uiDlg = useUiDialog()
const toast = useToast()

const launchpad = ref(false)
const deskEl = ref<HTMLElement | null>(null)

type DeskIcon = DesktopAppIcon
const { icons, dragStart, drop } = useDesktopIcons([
  { id: 'thispc', name: '访达', icon: 'explorer', appId: 'explorer' },
  { id: 'recycle', name: '废纸篓', icon: 'recycle', appId: 'recycle' }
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
onBeforeUnmount(() => {})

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
  if (ic.appId === 'recycle') { store.open('recycle', null, { title: '废纸篓', icon: 'recycle' }); return }
  if (ic.appId === 'explorer' || ic.appId === 'thispc') {
    store.open('explorer', { thispc: true }, { title: '访达', icon: 'explorer', w: 1000, h: 640 })
    return
  }
  store.open(ic.appId)
}

function onDeskCtx(e: MouseEvent) {
  clearSelection()
  // 个性化（站点主题）为管理员全局设置：非管理员（含游客）不显示入口
  const isAdmin = session.user?.role === 'admin'
  ctx.show(e.clientX, e.clientY, [
    { label: '刷新', icon: 'refresh', onClick: () => window.dispatchEvent(new CustomEvent('cp-refresh-explorer')) },
    // 桌面右键创建应用快捷方式子菜单（三主题共用 builder）
    blankShortcutMenu(visibleApps().filter(a => a.id !== 'thispc' && a.id !== 'recycle'), appId => appstate.addShortcut(appId)),
    ...(isAdmin ? [{ separator: true }, { label: '个性化', icon: 'sun', onClick: () => store.open('settings', { tab: 'person' }) }] : [])
  ])
}

function onIconCtx(ic: DeskIcon, e: MouseEvent) {
  const selected = prepareIconContext(ic)
  // 单选快捷方式：打开/重命名/删除；多选：批量删除其中的快捷方式；系统图标保持原菜单
  const scMenu = selectionIconMenu(selected, {
    onOpen: (target) => launch(target),
    onRename: (target) => renameShortcut(target),
    onDelete: (ids) => deleteShortcuts(ids),
  })
  if (scMenu) {
    ctx.show(e.clientX, e.clientY, scMenu)
    return
  }
  ctx.show(e.clientX, e.clientY, [
    { label: '打开', icon: 'fwd', onClick: () => launch(ic) },
    { separator: true },
    { label: '显示简介', icon: 'info', onClick: () => store.open('settings') }
  ])
}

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
