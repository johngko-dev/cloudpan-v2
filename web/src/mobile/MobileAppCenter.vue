<template>
  <div class="mac-root">
    <div class="mac-head">
      <div>
        <h2>云应用中心</h2>
        <p>只展示适配云手机的应用插件 · {{ catalog?.apps.length || 0 }} 个可用</p>
      </div>
      <button class="mac-refresh" :disabled="loading" @click="load(true)">{{ loading ? '刷新中…' : '刷新' }}</button>
    </div>

    <div v-if="!canInstall" class="mac-notice">当前账号不是管理员：可以浏览移动应用，安装/更新/卸载需由管理员在电脑端或管理员账号下完成。</div>
    <div v-if="error" class="mac-error">{{ error }} <button @click="load(true)">重试</button></div>
    <div v-if="loading && !catalog" class="mac-empty">正在获取官方移动应用目录…</div>
    <div v-else-if="catalog && !catalog.apps.length" class="mac-empty">官方应用中心暂未上架声明支持手机端的应用。<br/>管理员给插件清单加上 <code>"devices": ["mobile"]</code> 后即可在手机端安装。</div>

    <div class="mac-list">
      <article v-for="row in rows" :key="row.entry.id" class="mac-card">
        <div class="mac-card-top">
          <span class="mac-icon"><AppIcon :name="row.entry.id" :size="28" /></span>
          <div class="mac-info">
            <b>{{ row.entry.name || row.entry.id }}</b>
            <span>v{{ row.installedVersion || row.entry.version }} · {{ formatSize(row.entry.size) }}</span>
          </div>
          <span v-if="row.installed" class="mac-pill" :class="{ on: row.enabled }">{{ row.enabled ? '已安装' : '已停用' }}</span>
          <span v-else class="mac-pill">未安装</span>
        </div>
        <p class="mac-summary">{{ row.entry.summary || 'CloudPan 移动应用插件' }}</p>
        <div class="mac-meta">
          <span v-if="row.updateAvailable" class="mac-update">可更新到 v{{ row.entry.version }}</span>
          <span v-if="row.status === 'error' && row.statusMessage" class="mac-warn">{{ row.statusMessage }}</span>
          <span v-if="row.entry.privileged" class="mac-priv">高权限插件</span>
        </div>
        <div class="mac-actions">
          <template v-if="!row.installed">
            <button class="primary" :disabled="!canInstall || busyId === row.entry.id" @click="install(row)">
              {{ busyId === row.entry.id ? '正在安装…' : '安装到云手机' }}
            </button>
          </template>
          <template v-else>
            <button class="primary" @click="$emit('open', row.entry.id)">打开</button>
            <button v-if="row.updateAvailable" :disabled="!canInstall || busyId === row.entry.id" @click="install(row)">更新</button>
            <button :disabled="!canInstall || busyId === row.entry.id" @click="toggle(row)">{{ row.enabled ? '停用' : '启用' }}</button>
            <button class="danger" :disabled="!canInstall || busyId === row.entry.id" @click="uninstall(row)">卸载</button>
          </template>
        </div>
      </article>
    </div>
    <div v-if="toastMsg" class="mac-toast">{{ toastMsg }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import { appStoreApi, type StoreCatalogRow, type StoreCatalogResult } from '../api/modules'
import { useAppState } from '../stores/appstate'
import { syncPackages } from '../stores/apps'

const emit = defineEmits<{ (e: 'open', id: string): void; (e: 'changed'): void }>()
const appstate = useAppState()
const catalog = ref<StoreCatalogResult | null>(null)
const loading = ref(false)
const error = ref('')
const busyId = ref('')
const toastMsg = ref('')
let toastTimer = 0

const rows = computed<StoreCatalogRow[]>(() => (catalog.value?.apps || []).filter(r => (r.entry.devices || ['desktop']).includes('mobile')))
const canInstall = computed(() => catalog.value?.canInstall !== false)

function flash(msg: string) {
  toastMsg.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 2800)
}
function formatSize(n?: number) {
  if (!n) return '按需下载'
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
  if (!canInstall.value) { flash('需要管理员账号'); return }
  busyId.value = row.entry.id
  try {
    await appStoreApi.install(row.entry.id, row.updateAvailable ? row.entry.version : '')
    flash(`「${row.entry.name}」已安装到你的云手机`)
    await load(true); await reloadPackages()
  } catch (e: any) { flash('安装失败：' + (e?.message || '未知错误')) }
  finally { busyId.value = '' }
}
async function toggle(row: StoreCatalogRow) {
  busyId.value = row.entry.id
  try {
    await appStoreApi.toggle(row.entry.id, !row.enabled)
    flash(row.enabled ? '已停用' : '已启用')
    await load(true); await reloadPackages()
  } catch (e: any) { flash('操作失败：' + (e?.message || '未知错误')) }
  finally { busyId.value = '' }
}
async function uninstall(row: StoreCatalogRow) {
  if (!window.confirm(`确定卸载「${row.entry.name}」？插件配置与会话会被清理。`)) return
  busyId.value = row.entry.id
  try {
    await appStoreApi.uninstall(row.entry.id)
    flash('已卸载')
    await load(true); await reloadPackages()
  } catch (e: any) { flash('卸载失败：' + (e?.message || '未知错误')) }
  finally { busyId.value = '' }
}
onMounted(() => { void load(false) })
</script>
