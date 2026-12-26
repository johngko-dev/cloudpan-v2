<template>
  <div class="ms-root" :class="{ 'has-app': !!activeWin && !home }" @pointerdown="onEdgeStart" @pointerup="onEdgeEnd">
    <div class="ms-wallpaper" :style="wallpaperStyle"></div>
    <MobileStatusBar @control="ccOpen = true" />

    <main class="ms-main">
      <MobileAppFrame
        v-if="activeWin && !home"
        ref="frameRef"
        :win="activeWin"
        @back="back"
        @home="goHome"
        @changed="onAppsChanged"
      />
      <MobileHome
        v-else
        :apps="homeApps"
        :order="iconOrder"
        :updates="updates"
        @open="openApp"
        @drawer="drawerOpen = true"
        @control="ccOpen = true"
        @pin="pinApp"
        @manage="openCenter"
      />
    </main>

    <MobileDock v-if="!activeWin || home" :items="dockApps" @launch="openApp" @more="drawerOpen = true" />
    <div v-if="!activeWin || home" class="ms-gesture-hint" @click="drawerOpen = true"></div>

    <MobileDrawer
      v-if="drawerOpen"
      :apps="mobileApps"
      :updates="updates"
      :initial-query="drawerQuery"
      @close="drawerOpen = false; drawerQuery = ''"
      @open="drawerOpen = false; openApp($event)"
      @openAppCenter="drawerOpen = false; openCenter()"
    />
    <MobileRecents
      v-if="recentsOpen"
      :wins="windows.wins"
      @close="recentsOpen = false"
      @focus="id => { recentsOpen = false; home = false; windows.focus(id) }"
      @closeWin="id => windows.close(id, true)"
      @clearAll="clearRecents"
      @home="recentsOpen = false; goHome()"
    />
    <MobileControlCenter v-if="ccOpen" @close="ccOpen = false" />
    <div v-if="guardMsg" class="mf-toast" style="position:absolute;z-index:95">{{ guardMsg }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import MobileStatusBar from './MobileStatusBar.vue'
import MobileHome from './MobileHome.vue'
import MobileDock from './MobileDock.vue'
import MobileDrawer from './MobileDrawer.vue'
import MobileRecents from './MobileRecents.vue'
import MobileControlCenter from './MobileControlCenter.vue'
import MobileAppFrame from './MobileAppFrame.vue'
import { canOpenMobileApp } from './registry'
import { visibleApps, appDef, type AppDef } from '../stores/apps'
import { useAppState } from '../stores/appstate'
import { useWindows } from '../stores/windows'
import { useSession } from '../stores/session'
import { settingsApi, type StoreCatalogRow } from '../api/modules'

const session = useSession()
const appstate = useAppState()
const windows = useWindows()
const home = ref(true)
const drawerOpen = ref(false)
const drawerQuery = ref('')
const recentsOpen = ref(false)
const ccOpen = ref(false)
const iconOrder = ref<string[]>([])
const updates = ref<string[]>([])
const frameRef = ref<InstanceType<typeof MobileAppFrame> | null>(null)
const guardMsg = ref('')
let guardTimer = 0
let edgeX = 0
let edgeY = 0
let edgeAt = 0

const mobileApps = computed<AppDef[]>(() => visibleApps('mobile'))
const homeApps = computed(() => mobileApps.value.filter(a => a.id !== 'appcenter'))
const appCenterDef = computed(() => mobileApps.value.find(a => a.id === 'appcenter') || appDef('appcenter'))
const activeWin = computed(() => {
  if (!windows.activeId) return null
  return windows.wins.find(w => w.id === windows.activeId) || windows.wins[windows.wins.length - 1] || null
})
const dockApps = computed(() => {
  const ids = ['explorer', 'tasks', 'settings']
  const items = ids.map(id => mobileApps.value.find(a => a.id === id)).filter(Boolean) as AppDef[]
  const gallery = mobileApps.value.find(a => a.package && /photo|gallery|album|picasa|相册/i.test(a.id + ' ' + a.name))
  if (gallery && !items.includes(gallery)) items.splice(2, 0, gallery)
  return items.map(a => ({ ...a, name: a.id === 'explorer' || a.id === 'thispc' ? '文件' : a.id === 'tasks' ? '传输' : a.name }))
})
const wallpaperStyle = computed(() => {
  const wp = session.wallpaper || ''
  if (wp.startsWith('ext:')) return { backgroundImage: `linear-gradient(180deg, rgba(8,12,28,.25), rgba(8,12,28,.55)), url("${wp.slice(4)}")` }
  return {}
})

function openCenter() { const a = appCenterDef.value; if (a) openApp(a) }
function showGuard(msg: string) {
  guardMsg.value = msg
  if (guardTimer) window.clearTimeout(guardTimer)
  guardTimer = window.setTimeout(() => { guardMsg.value = '' }, 2400)
}
function openApp(a: AppDef | undefined) {
  if (!a) return
  recentsOpen.value = false
  ccOpen.value = false
  if (a.id === 'thispc') a = appDef('explorer') || a
  if (!canOpenMobileApp(a.id, !!a.package)) {
    showGuard(a.id === 'admin' ? '管理后台请在电脑端操作' : '该应用未适配手机端，请在电脑端使用')
    return
  }
  const title = a.id === 'explorer' || a.id === 'thispc' ? '文件' : a.id === 'tasks' ? '传输' : a.name
  windows.open(a.id, {}, { title })
  home.value = false
}
function goHome() { home.value = true; recentsOpen.value = false }
async function back() {
  const w = activeWin.value
  if (!w) { goHome(); return }
  if (w.app !== 'admin' && !home.value) {
    const handled = await frameRef.value?.handleBack?.()
    if (handled) return
  }
  windows.close(w.id, true)
  if (!windows.wins.length) goHome()
  else home.value = false
}
function clearRecents() {
  for (const w of [...windows.wins]) windows.close(w.id, true)
  recentsOpen.value = false
  goHome()
}
function pinApp(a: AppDef) {
  iconOrder.value = [a.id, ...iconOrder.value.filter(x => x !== a.id)]
  settingsApi.set('mobile_icon_order', JSON.stringify(iconOrder.value)).catch(() => {})
}
function onAppsChanged() {
  // 应用安装/卸载后立即刷新桌面与图标顺序
  if (home.value) iconOrder.value = iconOrder.value.filter(id => mobileApps.value.some(a => a.id === id))
  void refreshUpdates()
}
async function refreshUpdates() {
  try {
    const c = await appStoreApiCatalog()
    updates.value = c.filter(r => r.updateAvailable && (r.entry.devices || []).includes('mobile') && !!r.entry.mobileEntry && r.entry.mobilePortrait === true).map(r => r.entry.id)
  } catch { /* 忽略：角标非关键路径 */ }
}
async function appStoreApiCatalog(): Promise<StoreCatalogRow[]> {
  const { appStoreApi } = await import('../api/modules')
  return (await appStoreApi.mobileCatalog(false)).apps || []
}
function onEdgeStart(e: PointerEvent) {
  edgeX = e.clientX; edgeY = e.clientY; edgeAt = Date.now()
}
function onEdgeEnd(e: PointerEvent) {
  if (Date.now() - edgeAt > 600) return
  if (e.clientX - edgeX > 70 && edgeX < 36) { if (activeWin.value && !home.value) back(); else if (drawerOpen.value) drawerOpen.value = false }
  // 底部中间上滑：回桌面 / 打开抽屉
  if (edgeY > window.innerHeight - 78 && edgeY - e.clientY > 70) { goHome(); drawerOpen.value = true }
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (ccOpen.value) ccOpen.value = false
    else if (drawerOpen.value) drawerOpen.value = false
    else if (recentsOpen.value) recentsOpen.value = false
    else if (activeWin.value && !home.value) back()
  }
}
async function loadPrefs() {
  try {
    const m = await settingsApi.get(['mobile_icon_order'])
    try { const arr = JSON.parse(m.mobile_icon_order || '[]'); if (Array.isArray(arr)) iconOrder.value = arr.filter((x: any) => typeof x === 'string') } catch { /* 忽略 */ }
  } catch { /* 忽略 */ }
}
// 让「最近任务」手势：手机实体返回键（popstate）先回桌面
function onPop() { if (activeWin.value && !home.value) { history.pushState(null, '', location.hash); back() } }
watch(() => windows.wins.length, n => { if (!n) home.value = true })
onMounted(() => {
  void loadPrefs(); void refreshUpdates()
  window.addEventListener('keydown', onKey)
  history.pushState({ ms: 1 }, '')
  window.addEventListener('popstate', onPop)
})
onBeforeUnmount(() => { window.removeEventListener('keydown', onKey); window.removeEventListener('popstate', onPop) })
</script>

<style src="./mobileShell.css"></style>
