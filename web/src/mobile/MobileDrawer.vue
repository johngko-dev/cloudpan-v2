<template>
  <div class="ms-drawer-mask" @click.self="$emit('close')">
    <section class="ms-drawer" aria-label="应用抽屉">
      <div class="ms-drawer-handle"></div>
      <div class="ms-drawer-search">
        <AppIcon name="search" :size="16" />
        <input ref="inputEl" v-model.trim="q" placeholder="搜索应用" enterkeyhint="search" />
        <button v-if="q" @click="q = ''">×</button>
      </div>

      <div v-if="!q" class="ms-drawer-tools">
        <button @click="$emit('openAppCenter')">
          <span class="ms-tool-ico"><AppIcon name="appstore" :size="20" /></span>
          <span>云应用中心</span>
          <em v-if="updates?.length">{{ updates.length }} 个更新</em>
        </button>
        <button v-if="tasksAllowed" @click="transfersOpen = !transfersOpen">
          <span class="ms-tool-ico"><AppIcon name="upload" :size="20" /></span>
          <span>传输任务</span>
          <em v-if="activeCount">{{ activeCount }} 个进行中</em>
        </button>
      </div>

      <div v-if="transfersOpen && tasksAllowed && !q" class="ms-transfers">
        <div class="ms-transfers-head">
          <b>上传队列</b>
          <span>{{ transfer.tasks.length }} 个任务</span>
        </div>
        <div v-if="!transfer.tasks.length" class="ms-transfers-empty">暂无上传任务，在「文件」中选择文件上传</div>
        <div v-for="t in transfer.tasks" :key="t.id" class="ms-transfer-row">
          <div class="ms-transfer-top">
            <span class="name">{{ t.name }}</span>
            <span class="pct">{{ t.status === 'done' || t.status === 'instant' ? '完成' : t.status === 'error' ? '失败' : Math.round(t.progress || 0) + '%' }}</span>
          </div>
          <div class="ms-transfer-bar"><i :style="{ width: Math.max(2, t.progress || 0) + '%' }" :class="{ err: t.status === 'error' }"></i></div>
          <div class="ms-transfer-actions">
            <span>{{ statusText(t.status) }}<template v-if="t.errMsg"> · {{ t.errMsg }}</template></span>
            <button v-if="t.status === 'uploading' || t.status === 'hashing' || t.status === 'queued' || t.status === 'merging'" @click="transfer.pause(t.id)">暂停</button>
            <button v-else-if="t.status === 'paused'" @click="transfer.resume(t.id)">继续</button>
            <button v-else-if="t.status === 'error'" @click="transfer.retry(t.id)">重试</button>
          </div>
        </div>
      </div>

      <div class="ms-drawer-section-title">{{ q ? '搜索结果' : '全部应用' }}</div>
      <div class="ms-drawer-grid">
        <button v-for="a in filtered" :key="a.id" class="ms-app" @click="$emit('open', a)">
          <span class="ms-app-icon" :style="iconTint(a)"><AppIcon :name="a.icon" :size="28" /></span>
          <span class="ms-app-name">{{ mobileAppLabel(a.id, a.name) }}</span>
          <span v-if="updates?.includes(a.id)" class="ms-badge">新</span>
        </button>
        <div v-if="!filtered.length" class="ms-drawer-empty">
          {{ q ? '没有找到匹配的应用' : '暂无可用应用，去应用中心安装移动插件' }}
        </div>
      </div>
      <div class="ms-drawer-note">手机云桌面只展示已适配移动端的应用；桌面重应用不会在这里出现。</div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import type { AppDef } from '../stores/apps'
import { mobileAppLabel } from './registry'
import { useAppState } from '../stores/appstate'
import { useTransfer } from '../stores/transfer'

const props = defineProps<{ apps: AppDef[]; updates?: string[]; initialQuery?: string }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'open', app: AppDef): void; (e: 'openAppCenter'): void }>()
const q = ref(props.initialQuery || '')
const inputEl = ref<HTMLInputElement | null>(null)
const transfersOpen = ref(false)
const appstate = useAppState()
const tasksAllowed = computed(() => appstate.isAvailable('tasks'))
const transfer = useTransfer()
const activeCount = computed(() => transfer.tasks.filter(t => ['uploading', 'hashing', 'queued', 'merging'].includes(t.status)).length)
const filtered = computed(() => {
  const k = q.value.toLowerCase()
  if (!k) return props.apps
  return props.apps.filter(a => (a.name + ' ' + a.id + ' ' + (a.summary || '')).toLowerCase().includes(k))
})
watch(() => props.initialQuery, v => { if (v !== undefined) q.value = v })
function statusText(s: string) {
  return ({ queued: '排队中', hashing: '校验中', uploading: '上传中', merging: '合并中', paused: '已暂停', done: '已上传', error: '上传失败', instant: '秒传完成', skipped: '已跳过' } as Record<string, string>)[s] || s
}
function iconTint(a: AppDef) {
  const hues = ['#4f8cff', '#36b37e', '#ff9f43', '#a66bff', '#00a6c7', '#f05a7e', '#5b6cff']
  const n = [...a.id].reduce((s, c) => s + c.charCodeAt(0), 0)
  return { background: `linear-gradient(145deg, ${hues[n % hues.length]}dd, ${hues[(n + 3) % hues.length]}aa)` }
}
</script>
