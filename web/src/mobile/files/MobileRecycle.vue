<template>
  <div class="mr-root">
    <header class="mr-top">
      <button class="mf-iconbtn" title="返回" @click="$emit('back')">‹</button>
      <h1>回收站</h1>
      <button class="mf-iconbtn text" :disabled="!list.length" @click="askPurge([], true)">清空</button>
    </header>
    <div class="mf-scroll">
      <div class="mf-dir-meta" style="padding-left:2px;padding-right:2px">
        <span>{{ loading ? '正在加载…' : `${list.length} 项 · 共 ${formatBytes(totalSize)}` }}</span>
        <button @click="load">刷新</button>
      </div>
      <div v-if="error" class="mf-error">{{ error }} <button @click="load">重试</button></div>

      <div v-if="loading && !list.length" class="mf-list">
        <div v-for="i in 4" :key="i" class="mf-skeleton"><div class="mf-skel-box"></div><div class="mf-skel-lines"><div class="mf-skel-line"></div><div class="mf-skel-line short"></div></div></div>
      </div>
      <div v-else-if="!loading && !list.length && !error" class="mf-empty">
        <div class="mf-empty-ico"><AppIcon name="trash" :size="30" /></div>
        <b>回收站是空的</b>删除的文件会先来到这里，可以恢复，也可以彻底删除。
      </div>
      <div v-else class="mset-card" style="padding:0 14px;margin-top:4px">
        <div v-for="it in list" :key="it.id" class="mr-row">
          <span class="mf-tile" :style="tileStyle(it)"><AppIcon v-if="it.isDir" name="folder" :size="24" /><span v-else class="glyph">{{ glyphOf(it.name) }}</span></span>
          <span class="mr-row-main">
            <b>{{ it.name }}</b>
            <span>{{ policyName(it.policyId) }} · {{ it.isDir ? '文件夹' : formatBytes(it.size) }} · 删除于 {{ formatTime(it.deletedAt) }}</span>
            <span style="opacity:.8">原位置：{{ it.origPath }}</span>
          </span>
          <span class="mr-row-actions">
            <button @click="restore(it)">恢复</button>
            <button class="danger" @click="askPurge([it.id], false, it.name)">彻底删除</button>
          </span>
        </div>
      </div>
    </div>

    <div v-if="confirm" class="mf-mask" @click.self="confirm = null">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">{{ confirm.all ? '清空回收站？' : '彻底删除？' }}</div>
        <div class="mf-sheet-sub">{{ confirm.all ? `回收站中 ${list.length} 项文件将被永久删除，无法恢复。` : `「${confirm.label}」将被永久删除，无法恢复。` }}</div>
        <div v-if="confirmError" class="mf-error">{{ confirmError }}</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="confirm = null">取消</button>
          <button class="mf-sheet-btn danger" :disabled="busy" @click="execPurge">{{ busy ? '处理中…' : (confirm.all ? '清空回收站' : '彻底删除') }}</button>
        </div>
      </section>
    </div>

    <div v-if="toastMsg" class="mf-toast">{{ toastMsg }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import { fsApi, type Policy, type RecycleItem } from '../../api/modules'
import { useRecycle } from '../../stores/recycle'
import { fileGlyph, formatBytes, formatTime, kindMeta, kindOf } from './fileKinds'

defineEmits<{ (e: 'back'): void }>()

const list = ref<RecycleItem[]>([])
const policies = ref<Policy[]>([])
const recycle = useRecycle()
const loading = ref(false)
const error = ref('')
const busy = ref(false)
const confirm = ref<{ ids: number[]; all: boolean; label: string } | null>(null)
const confirmError = ref('')
const toastMsg = ref('')
let toastTimer = 0
function toast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toastMsg.value = '' }, 2400)
}
const totalSize = computed(() => list.value.reduce((a, x) => a + (x.size || 0), 0))
function policyName(id: number) { return policies.value.find(p => p.id === id)?.name || `存储 #${id}` }
function glyphOf(name: string) { return fileGlyph({ name }) }
function tileStyle(it: RecycleItem) {
  if (it.isDir) return { background: 'linear-gradient(145deg,#ffd76e,#f0a22e)', color: '#7a4b00' }
  const m = kindMeta(kindOf({ name: it.name, isDir: false }))
  return { background: m.bg, color: m.fg }
}
async function load() {
  loading.value = true; error.value = ''
  const [lr, pr] = await Promise.allSettled([fsApi.recycleList(), fsApi.policies()])
  if (lr.status === 'fulfilled') {
    list.value = lr.value || []
    recycle.setCount(list.value.length)
  }
  else error.value = (lr.reason as any)?.message || '读取回收站失败'
  if (pr.status === 'fulfilled') policies.value = pr.value || []
  loading.value = false
}
async function restore(it: RecycleItem) {
  if (busy.value) return
  busy.value = true
  try {
    await fsApi.recycleRestore([it.id])
    toast(`已恢复「${it.name}」`)
    await load()
  } catch (e: any) { toast(e?.message || '恢复失败') }
  finally { busy.value = false }
}
function askPurge(ids: number[], all: boolean, label = '') {
  confirmError.value = ''
  confirm.value = { ids, all, label }
}
async function execPurge() {
  const c = confirm.value
  if (!c || busy.value) return
  busy.value = true; confirmError.value = ''
  try {
    await fsApi.recyclePurge(c.ids, c.all)
    confirm.value = null
    toast(c.all ? '回收站已清空' : '已彻底删除')
    await load()
  } catch (e: any) { confirmError.value = e?.message || '操作失败' }
  finally { busy.value = false }
}
onMounted(load)
</script>