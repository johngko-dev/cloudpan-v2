<template>
  <div class="mt-root">
    <header class="mt-top">
      <button class="mf-iconbtn" title="返回" @click="$emit('back')">‹</button>
      <h1>传输</h1>
      <button v-if="transfer.pausedCount" class="mf-iconbtn text" title="全部开始" @click="transfer.resumeAll()">开始</button>
      <button v-else-if="transfer.activeCount" class="mf-iconbtn text" title="全部暂停" @click="transfer.pauseAll()">暂停</button>
    </header>

    <div class="mt-tabs">
      <button v-for="t in tabs" :key="t.key" class="mf-chip" :class="{ on: tab === t.key }" @click="tab = t.key">
        {{ t.label }}<template v-if="t.count"> {{ t.count }}</template>
      </button>
    </div>

    <div class="mt-tools">
      <button :disabled="!transfer.errorCount" @click="transfer.retryFailed()">重试失败{{ transfer.errorCount ? ` (${transfer.errorCount})` : '' }}</button>
      <button :disabled="!transfer.finishedCount" @click="confirmClear = true">清理已完成{{ transfer.finishedCount ? ` (${transfer.finishedCount})` : '' }}</button>
      <button :disabled="!transfer.pausedCount" @click="transfer.resumeAll()">全部开始</button>
      <button :disabled="!transfer.activeCount" @click="transfer.pauseAll()">全部暂停</button>
    </div>

    <div class="mf-scroll">
      <div v-if="!filtered.length" class="mf-empty">
        <div class="mf-empty-ico"><AppIcon name="upload" :size="30" /></div>
        <template v-if="tab === 'all'">
          <b>还没有上传任务</b>在「文件」里选择上传文件、相册或拍照，任务会显示在这里。下载文件由浏览器自行接管，不会出现在此列表。
        </template>
        <template v-else><b>{{ tab === 'active' ? '没有进行中的任务' : tab === 'done' ? '还没有完成的任务' : '没有失败的任务' }}</b>切换上方分类查看其他任务。</template>
      </div>
      <div v-else class="mt-list">
        <article v-for="t in filtered" :key="t.id" class="mt-card">
          <div class="mt-card-top">
            <span class="mt-card-icon" :style="{ color: metaOf(t).fg }"><span style="font-size:10px;font-weight:800">{{ glyphOf(t) }}</span></span>
            <span class="mt-card-info">
              <b>{{ t.name }}</b>
              <span>{{ formatBytes(t.size) }} · {{ t.parent === '/' ? '根目录' : t.parent }} · {{ statusLabel(t) }}</span>
            </span>
            <span class="mt-pct" :class="pctClass(t)">{{ pctText(t) }}</span>
          </div>
          <div class="mt-bar"><i :class="pctClass(t)" :style="{ width: Math.max(0, Math.min(100, pctValue(t))) + '%' }"></i></div>
          <div class="mt-card-foot">
            <span>{{ footerText(t) }}</span>
            <span class="actions">
              <button v-if="canPause(t)" @click="transfer.pause(t.id)">暂停</button>
              <button v-if="t.status === 'paused'" @click="transfer.resume(t.id)">继续</button>
              <button v-if="t.status === 'error'" @click="transfer.retry(t.id)">重试</button>
              <button v-if="canCancel(t)" class="danger" @click="transfer.cancel(t.id)">取消</button>
            </span>
          </div>
          <div v-if="t.status === 'error' && t.errMsg" class="mf-error" style="margin-bottom:0;margin-top:8px">{{ t.errMsg }}</div>
        </article>
      </div>
    </div>

    <div v-if="confirmClear" class="mf-mask" @click.self="confirmClear = false">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">清理已完成任务？</div>
        <div class="mf-sheet-sub">仅从列表移除 {{ transfer.finishedCount }} 条已结束记录，不会删除云端文件。</div>
        <div class="mf-sheet-row">
          <button class="mf-sheet-btn secondary" @click="confirmClear = false">取消</button>
          <button class="mf-sheet-btn" @click="clearFinished">清理</button>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import { useTransfer, type TransferTask } from '../../stores/transfer'
import { fileGlyph, formatBytes, kindMeta, kindOf } from './fileKinds'

defineEmits<{ (e: 'back'): void }>()
const transfer = useTransfer()
type Tab = 'all' | 'active' | 'done' | 'error'
const tab = ref<Tab>('all')
const confirmClear = ref(false)

const isActive = (t: TransferTask) => ['queued', 'hashing', 'uploading', 'merging', 'paused'].includes(t.status)
const isDone = (t: TransferTask) => ['done', 'instant', 'skipped'].includes(t.status)
const tabs = computed(() => [
  { key: 'all' as Tab, label: '全部', count: transfer.tasks.length },
  { key: 'active' as Tab, label: '进行中', count: transfer.tasks.filter(isActive).length },
  { key: 'done' as Tab, label: '已完成', count: transfer.tasks.filter(isDone).length },
  { key: 'error' as Tab, label: '失败', count: transfer.errorCount }
])
const filtered = computed(() => {
  const list = [...transfer.tasks].reverse()
  if (tab.value === 'active') return list.filter(isActive)
  if (tab.value === 'done') return list.filter(isDone)
  if (tab.value === 'error') return list.filter(t => t.status === 'error')
  return list
})

function metaOf(t: TransferTask) { return kindMeta(kindOf({ name: t.name, isDir: false })) }
function glyphOf(t: TransferTask) {
  const g = fileGlyph({ name: t.name })
  // 任务图标槽只有 36px，用单字更像系统状态
  return g.length > 3 ? g.slice(0, 2) : g
}
function statusLabel(t: TransferTask): string {
  const map: Record<string, string> = { queued: '排队中', hashing: '校验中', uploading: '上传中', merging: '合并中', paused: '已暂停', done: '已完成', instant: '秒传完成', skipped: '已跳过（云端已有相同文件）', error: '失败' }
  return map[t.status] || t.status
}
function pctValue(t: TransferTask): number {
  if (isDone(t)) return 100
  if (t.status === 'error' || t.status === 'paused' || t.status === 'queued') return t.progress || 0
  return t.progress || 0
}
function pctText(t: TransferTask): string {
  if (isDone(t)) return t.status === 'skipped' ? '跳过' : t.status === 'instant' ? '秒传' : '完成'
  if (t.status === 'error') return '失败'
  return `${Math.round(t.progress || 0)}%`
}
function pctClass(t: TransferTask): string {
  if (isDone(t)) return 'done'
  if (t.status === 'error') return 'err'
  return ''
}
function footerText(t: TransferTask): string {
  if (t.status === 'uploading') {
    const speed = t.speed > 0 ? ` · ${formatBytes(t.speed)}/s` : ''
    return `${formatBytes(t.uploaded)} / ${formatBytes(t.size)}${speed}`
  }
  if (isDone(t)) return t.status === 'skipped' ? '云端已有同名同大小文件，未重复上传' : formatBytes(t.size)
  if (t.status === 'error') return '点右侧「重试」继续，或取消移除'
  if (t.status === 'paused') return `已传 ${formatBytes(t.uploaded)} / ${formatBytes(t.size)}`
  if (t.status === 'merging') return '所有分片已送达，正在合并文件'
  if (t.status === 'hashing') return '正在本地计算校验值，完成后开始上传'
  return '等待空闲上传通道'
}
function canPause(t: TransferTask) { return ['queued', 'hashing', 'uploading', 'merging'].includes(t.status) }
function canCancel(t: TransferTask) { return ['queued', 'hashing', 'uploading', 'merging', 'paused', 'error'].includes(t.status) }
function clearFinished() { transfer.clearFinished(); confirmClear.value = false }
</script>