<template>
  <div class="mapp-root">
    <header class="mapp-top">
      <button class="mf-iconbtn" title="返回" @click="$emit('back')">‹</button>
      <h1>应用中心</h1>
      <button class="mf-iconbtn text" :disabled="loading" @click="load(true)">{{ loading ? '刷新中' : '刷新' }}</button>
    </header>
    <div class="mapp-sub">只显示已适配竖屏手机、可安全使用的云应用 · {{ visibleRows.length }} 个</div>

    <div class="mf-scroll" style="padding:0">
      <div v-if="error" class="mf-error" style="margin:0 16px 10px">{{ error }} <button @click="load(true)">重试</button></div>
      <div v-if="loading && !catalog" class="mapp-empty"><b>正在获取可用应用…</b>请稍候</div>
      <div v-else-if="!visibleRows.length && !error" class="mapp-empty">
        <b>暂无可用的手机应用</b>
        已适配竖屏的应用会显示在这里。
      </div>
      <div v-else class="mapp-list">
        <article v-for="row in visibleRows" :key="row.entry.id" class="mapp-card">
          <div class="mapp-card-top">
            <span class="mapp-icon"><AppIcon :name="row.entry.iconKey || row.entry.id" :size="26" /></span>
            <div class="mapp-info">
              <b>{{ row.entry.name || row.entry.id }}</b>
              <span>v{{ row.installedVersion || row.entry.version }} · {{ formatSize(row.entry.size) }}</span>
            </div>
            <span class="mapp-pill" :class="{ on: row.installed && row.enabled }">{{ row.installed ? (row.enabled ? '已安装' : '已停用') : '未安装' }}</span>
          </div>
          <p class="mapp-summary">{{ row.entry.summary || 'CloudPan 手机应用' }}</p>
          <div v-if="row.status === 'error' && row.statusMessage && canInstall" class="mapp-warn">{{ row.statusMessage }}</div>
          <div class="mapp-actions">
            <template v-if="row.installed">
              <button class="primary" :disabled="!row.enabled" @click="$emit('open', row.entry.id)">打开</button>
              <template v-if="canInstall">
                <button v-if="row.updateAvailable" class="primary" :disabled="busyId === row.entry.id" @click="install(row)">更新</button>
                <button :disabled="busyId === row.entry.id" @click="toggle(row)">{{ row.enabled ? '停用' : '启用' }}</button>
                <button class="danger" :disabled="busyId === row.entry.id" @click="askUninstall(row)">卸载</button>
              </template>
            </template>
            <template v-else-if="canInstall">
              <button class="primary" :disabled="busyId === row.entry.id" @click="install(row)">{{ busyId === row.entry.id ? '正在安装…' : '安装到手机' }}</button>
            </template>
          </div>
        </article>
      </div>
    </div>

    <div v-if="uninstallRow" class="mf-mask" @click.self="uninstallRow = null">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">卸载「{{ uninstallRow.entry.name || uninstallRow.entry.id }}」？</div>
        <div class="mf-sheet-sub">卸载后应用将从手机端移除，应用内的配置会一并清理，云盘文件不受影响。</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="uninstallRow = null">取消</button>
          <button class="mf-sheet-btn danger" :disabled="busyId === uninstallRow.entry.id" @click="doUninstall">卸载</button>
        </div>
      </section>
    </div>

    <div v-if="toastMsg" class="mf-toast">{{ toastMsg }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import { appStoreApi, type StoreCatalogRow, type StoreCatalogResult } from '../api/modules'
import { useAppState } from '../stores/appstate'
import { syncPackages } from '../stores/apps'

const emit = defineEmits<{ (e: 'open', id: string): void; (e: 'changed'): void; (e: 'back'): void }>()
const appstate = useAppState()
const catalog = ref<StoreCatalogResult | null>(null)
const loading = ref(false)
const error = ref('')
const busyId = ref('')
const uninstallRow = ref<StoreCatalogRow | null>(null)
const toastMsg = ref('')
let toastTimer = 0

const canInstall = computed(() => catalog.value?.canInstall === true)
/** 服务端已做 mobilePortrait 门禁；前端再兜底只放行声明 mobileEntry + mobilePortrait 的条目 */
const visibleRows = computed<StoreCatalogRow[]>(() => {
  const all = catalog.value?.apps || []
  const portrait = all.filter(r => {
    const e = r.entry as any
    return (e.devices || []).includes('mobile') && !!e.mobileEntry && e.mobilePortrait === true
  })
  if (canInstall.value) return portrait
  // 普通成员只能看到已启用、已安装的竖屏应用，不显示可安装库与更新管理
  return portrait.filter(r => r.installed && r.enabled)
})

function flash(msg: string) {
  toastMsg.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 2800)
}
function formatSize(n?: number) {
  if (!n) return '按需下载'
  if (n < 1024) return n + ' B'
  if (n < 1024 * 1024) return (n / 1024).toFixed(0) + ' KB'
  return (n / 1024 / 1024).toFixed(1) + ' MB'
}
async function load(refresh = false) {
  if (loading.value) return
  loading.value = true; error.value = ''
  try { catalog.value = await appStoreApi.mobileCatalog(refresh) }
  catch (e: any) { error.value = e?.message || '无法连接应用中心' }
  finally { loading.value = false }
}
async function reloadPackages() {
  await appstate.loadPackages()
  syncPackages(appstate.packages)
  emit('changed')
}
async function install(row: StoreCatalogRow) {
  if (!canInstall.value) return
  busyId.value = row.entry.id
  try {
    await appStoreApi.install(row.entry.id, row.updateAvailable ? row.entry.version : '')
    flash(row.updateAvailable ? `「${row.entry.name}」已更新` : `「${row.entry.name}」已安装`)
    await load(true); await reloadPackages()
  } catch (e: any) { flash('安装失败：' + (e?.message || '未知错误')) }
  finally { busyId.value = '' }
}
async function toggle(row: StoreCatalogRow) {
  if (!canInstall.value) return
  busyId.value = row.entry.id
  try {
    await appStoreApi.toggle(row.entry.id, !row.enabled)
    flash(row.enabled ? '已停用' : '已启用')
    await load(true); await reloadPackages()
  } catch (e: any) { flash('操作失败：' + (e?.message || '未知错误')) }
  finally { busyId.value = '' }
}
function askUninstall(row: StoreCatalogRow) { uninstallRow.value = row }
async function doUninstall() {
  const row = uninstallRow.value
  if (!row || !canInstall.value) return
  busyId.value = row.entry.id
  try {
    await appStoreApi.uninstall(row.entry.id)
    uninstallRow.value = null
    flash('已卸载')
    await load(true); await reloadPackages()
  } catch (e: any) { flash('卸载失败：' + (e?.message || '未知错误')) }
  finally { busyId.value = '' }
}
onMounted(() => { void load(false) })
</script>