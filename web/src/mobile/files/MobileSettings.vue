<template>
  <div class="mset-root">
    <header class="mset-top">
      <button class="mf-iconbtn" title="返回" @click="$emit('back')">‹</button>
      <h1>设置</h1>
    </header>

    <div class="mf-scroll">
      <section class="mset-card">
        <div class="mset-profile">
          <div class="mset-avatar">{{ avatarText }}</div>
          <div style="flex:1;min-width:0">
            <b>{{ session.user?.nickname || session.user?.username || '未登录' }}</b>
            <span>{{ session.user?.username ? '@' + session.user.username : '本地账号' }}<template v-if="session.group?.name"> · {{ session.group.name }}</template></span>
          </div>
          <span class="mapp-pill on">{{ session.isGuest ? '访客' : '已登录' }}</span>
        </div>
      </section>

      <div class="mf-section-title">外观</div>
      <section class="mset-card">
        <div class="mset-row">
          <span class="ico"><AppIcon name="settings" :size="18" /></span>
          <span class="label">深浅模式<small>跟随系统时随手机昼夜设置自动切换</small></span>
          <select :value="session.darkMode" @change="onDarkMode">
            <option value="auto">跟随系统</option>
            <option value="light">浅色</option>
            <option value="dark">深色</option>
          </select>
        </div>
        <div class="mset-row" style="align-items:flex-start;flex-wrap:wrap;gap:8px">
          <span class="ico"><AppIcon name="image" :size="18" /></span>
          <span class="label" style="flex:1;min-width:120px">壁纸<small>只影响本机此浏览器，不改变电脑端设置</small></span>
        </div>
        <div style="display:flex;flex-wrap:wrap;gap:8px;padding:2px 16px 14px">
          <button v-for="w in wallpaperChoices" :key="w.key" class="mf-option" :class="{ on: session.wallpaper === w.key }" @click="chooseWallpaper(w.key)">{{ w.name }}</button>
        </div>
      </section>

      <div class="mf-section-title">传输</div>
      <section class="mset-card">
        <div class="mset-row">
          <span class="ico"><AppIcon name="upload" :size="18" /></span>
          <span class="label">同时上传数<small>手机网络较弱时建议 1–2 路</small></span>
          <select :value="transfer.prefs.concurrency" @change="onConcurrency">
            <option v-for="n in [1, 2, 3, 4, 5, 6, 7, 8]" :key="n" :value="n">{{ n }} 路</option>
          </select>
        </div>
        <div class="mset-row">
          <span class="ico"><AppIcon name="explorer" :size="18" /></span>
          <span class="label">分片大小<small>大文件按此大小切片上传</small></span>
          <select :value="transfer.prefs.chunkMB" @change="onChunk">
            <option v-for="mb in CHUNK_MB_OPTIONS" :key="mb" :value="mb">{{ mb }} MB</option>
          </select>
        </div>
        <div class="mset-row">
          <span class="ico"><AppIcon name="copy" :size="18" /></span>
          <span class="label">同名文件<small>云端已存在同名文件时的处理方式</small></span>
          <select :value="transfer.prefs.conflict" @change="onConflict">
            <option v-for="c in CONFLICT_OPTIONS" :key="c.value" :value="c.value">{{ c.label }}</option>
          </select>
        </div>
        <div v-if="tasksAllowed" class="mset-row">
          <span class="ico"><AppIcon name="tasks" :size="18" /></span>
          <span class="label">传输中心<small>{{ transfer.activeCount ? `${transfer.activeCount} 个进行中` : '查看上传任务与失败重试' }}</small></span>
          <button class="link" @click="openTransfers">打开</button>
        </div>
      </section>

      <div class="mf-section-title">缓存与关于</div>
      <section class="mset-card">
        <div class="mset-row">
          <span class="ico"><AppIcon name="refresh" :size="18" /></span>
          <span class="label">离线缓存<small>已缓存数据约 {{ cacheText }}</small></span>
          <button class="link" @click="clearCache">清理</button>
        </div>
        <div class="mset-row">
          <span class="ico"><AppIcon name="recycle" :size="18" /></span>
          <span class="label">恢复更新<small>清除缓存后重新检查和加载最新版</small></span>
          <button class="link" @click="reloadApp">刷新</button>
        </div>
        <div class="mset-row">
          <span class="ico"><AppIcon name="info" :size="18" /></span>
          <span class="label">关于<small>{{ session.site.siteName || 'CloudPan' }} · 手机 WebOS</small></span>
          <span class="val">v{{ coreVersion || '—' }}</span>
        </div>
        <div class="mset-row">
          <span class="ico"><AppIcon name="folder" :size="18" /></span>
          <span class="label">站点</span>
          <span class="val">{{ apiHost }}</span>
        </div>
      </section>

      <div class="mf-section-title">账号</div>
      <section class="mset-card">
        <div class="mset-row">
          <span class="ico"><AppIcon name="trash" :size="18" /></span>
          <span class="label">回收站<small>恢复误删文件</small></span>
          <button class="link" @click="openRecycle">打开</button>
        </div>
      </section>

      <button class="mset-logout" @click="confirmLogout = true">退出登录</button>
      <p style="margin:14px 0 0;text-align:center;font-size:11px;color:var(--mf-muted);line-height:1.6">账号、存储与插件管理统一在电脑端完成<br />手机端只保留文件、传输与个人设置</p>
    </div>

    <div v-if="confirmLogout" class="mf-mask" @click.self="confirmLogout = false">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">退出登录？</div>
        <div class="mf-sheet-sub">未完成的上传任务会停止；已上传的文件不受影响。</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="confirmLogout = false">取消</button>
          <button class="mf-sheet-btn danger" @click="doLogout">退出登录</button>
        </div>
      </section>
    </div>

    <div v-if="toastMsg" class="mf-toast">{{ toastMsg }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import { appStoreApi, type Policy } from '../../api/modules'
import { useSession } from '../../stores/session'
import { useAppState } from '../../stores/appstate'
import { useTransfer, CHUNK_MB_OPTIONS, CONFLICT_OPTIONS, type ConflictStrategy } from '../../stores/transfer'
import { useWindows } from '../../stores/windows'
import { resolveTheme } from '../../themes/registry'
import { fsApi } from '../../api/modules'

defineEmits<{ (e: 'back'): void }>()
const session = useSession()
const appstate = useAppState()
const tasksAllowed = computed(() => appstate.isAvailable('tasks'))
const transfer = useTransfer()
const windows = useWindows()

const confirmLogout = ref(false)
const coreVersion = ref('')
const cacheBytes = ref<number | null>(null)
const toastMsg = ref('')
let toastTimer = 0
function toast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 2400)
}
const avatarText = computed(() => {
  const n = session.user?.nickname || session.user?.username || 'C'
  return n.trim().slice(0, 1).toUpperCase()
})
const apiHost = computed(() => { try { return location.host } catch { return '' } })
const wallpaperChoices = computed(() => {
  const out: { key: string; name: string }[] = []
  try {
    for (const w of resolveTheme(session.osTheme).wallpapers || []) out.push({ key: w.key, name: w.name })
  } catch { /* ignore */ }
  for (const w of session.site.wallpaperCatalog || []) {
    if (w?.url) out.push({ key: w.url, name: w.name || '自定义壁纸' })
  }
  return out
})
const cacheText = computed(() => {
  if (cacheBytes.value == null) return '计算中…'
  const b = cacheBytes.value
  if (b < 1024) return `${b} B`
  if (b < 1048576) return `${(b / 1024).toFixed(0)} KB`
  return `${(b / 1048576).toFixed(1)} MB`
})

function onDarkMode(e: Event) {
  const v = (e.target as HTMLSelectElement).value as 'auto' | 'light' | 'dark'
  session.setDarkMode(v)
  toast(v === 'auto' ? '已切换为跟随系统' : v === 'dark' ? '已切换为深色' : '已切换为浅色')
}
function chooseWallpaper(key: string) {
  session.setWallpaper(key)
  toast('壁纸已更新')
}
async function savePrefs(patch: Partial<{ concurrency: number; chunkMB: number; conflict: ConflictStrategy }>, okMsg: string) {
  try {
    await transfer.savePrefs({ ...transfer.prefs, ...patch })
    toast(okMsg)
  } catch (e: any) { toast(e?.message || '保存失败，稍后重试') }
}
function onConcurrency(e: Event) { void savePrefs({ concurrency: Number((e.target as HTMLSelectElement).value) }, '并发上传数已保存') }
function onChunk(e: Event) { void savePrefs({ chunkMB: Number((e.target as HTMLSelectElement).value) }, '分片大小已保存') }
function onConflict(e: Event) { void savePrefs({ conflict: (e.target as HTMLSelectElement).value as ConflictStrategy }, '同名策略已保存') }

async function refreshCacheSize() {
  try {
    if (navigator.storage?.estimate) {
      const est = await navigator.storage.estimate()
      cacheBytes.value = est.usage || 0
      return
    }
  } catch { /* ignore */ }
  cacheBytes.value = 0
}
async function clearCache() {
  try {
    if ('caches' in window) {
      const keys = await caches.keys()
      await Promise.all(keys.map(k => caches.delete(k)))
    }
    try { sessionStorage.clear() } catch { /* ignore */ }
    await refreshCacheSize()
    toast('离线缓存已清理')
  } catch (e: any) { toast(e?.message || '清理缓存失败') }
}
function reloadApp() {
  try { location.reload() } catch { /* ignore */ }
}
function openTransfers() { windows.open('tasks', {}, { title: '传输' }) }
function openRecycle() { windows.open('recycle', {}, { title: '回收站' }) }
function doLogout() {
  confirmLogout.value = false
  try { transfer.pauseAll() } catch { /* ignore */ }
  session.logout()
}

onMounted(async () => {
  try { await transfer.loadPrefs() } catch { /* ignore */ }
  appStoreApi.meta().then(m => { coreVersion.value = m.coreVersion || '' }).catch(() => {})
  void refreshCacheSize()
  fsApi.policies().catch(() => { /* 预热连接，不展示管理信息 */ })
})
</script>