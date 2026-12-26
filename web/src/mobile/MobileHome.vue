<template>
  <section class="ms-home" @click.self="$emit('blank')">
    <div class="ms-home-head">
      <div>
        <div class="ms-hello">{{ greeting }}，{{ session.user?.nickname || session.user?.username || '朋友' }}</div>
        <div class="ms-site">{{ session.site.siteName || 'CloudPan' }} · {{ dateText }}</div>
      </div>
      <button class="ms-avatar" title="账户与控制中心" @click="$emit('control')">{{ (session.user?.nickname || session.user?.username || 'C').slice(0, 1) }}</button>
    </div>

    <div class="ms-search-card" @click="$emit('drawer')">
      <AppIcon name="search" :size="16" />
      <span>搜索应用与文件</span>
    </div>

    <div class="ms-grid">
      <button
        v-for="a in orderedApps"
        :key="a.id"
        class="ms-app"
        @click="longPressed ? (longPressed = false) : $emit('open', a)"
        @pointerdown="onDown(a)"
        @pointerup="clearPress"
        @pointerleave="clearPress"
        @pointercancel="clearPress"
        @contextmenu.prevent="onDown(a)"
      >
        <span class="ms-app-icon" :style="iconTint(a)"><AppIcon :name="a.icon" :size="30" /></span>
        <span class="ms-app-name">{{ mobileAppLabel(a.id, a.name) }}</span>
        <span v-if="badge(a.id)" class="ms-badge">{{ badge(a.id) }}</span>
      </button>
      <button v-if="!orderedApps.length" class="ms-empty-add" @click="$emit('drawer')">
        <span>＋</span><span>添加应用</span>
      </button>
    </div>

    <div v-if="menuApp" class="ms-sheet-mask" @click.self="menuApp = null">
      <div class="ms-sheet">
        <div class="ms-sheet-title">{{ mobileAppLabel(menuApp.id, menuApp.name) }}</div>
        <p class="ms-sheet-desc">{{ menuApp.summary || (menuApp.feature ? 'CloudPan 核心应用' : '来自 CloudPan 应用中心') }}</p>
        <button @click="act('open')">打开应用</button>
        <button @click="act('pin')">移到最前</button>
        <button v-if="menuApp.package" class="danger" @click="act('uninstall')">前往应用中心管理</button>
        <button @click="menuApp = null">取消</button>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import { useSession } from '../stores/session'
import type { AppDef } from '../stores/apps'
import { mobileAppLabel } from './registry'

const props = defineProps<{ apps: AppDef[]; order: string[]; updates?: string[] }>()
const emit = defineEmits<{ (e: 'open', app: AppDef): void; (e: 'drawer'): void; (e: 'control'): void; (e: 'pin', app: AppDef): void; (e: 'manage'): void; (e: 'blank'): void }>()
const session = useSession()
const menuApp = ref<AppDef | null>(null)
const longPressed = ref(false)
let pressTimer = 0

const orderedApps = computed(() => {
  const pos = new Map(props.order.map((id, i) => [id, i] as const))
  return [...props.apps].sort((a, b) => (pos.get(a.id) ?? 999) - (pos.get(b.id) ?? 999))
})
const greeting = computed(() => {
  const h = new Date().getHours()
  return h < 6 ? '夜深了' : h < 11 ? '早上好' : h < 14 ? '中午好' : h < 18 ? '下午好' : '晚上好'
})
const dateText = computed(() => new Date().toLocaleDateString('zh-CN', { month: 'long', day: 'numeric', weekday: 'short' }))
function badge(id: string) { return props.updates?.includes(id) ? '新' : '' }
function iconTint(a: AppDef) {
  const hues = ['#4f8cff', '#36b37e', '#ff9f43', '#a66bff', '#00a6c7', '#f05a7e', '#5b6cff']
  const n = [...a.id].reduce((s, c) => s + c.charCodeAt(0), 0)
  return { background: `linear-gradient(145deg, ${hues[n % hues.length]}dd, ${hues[(n + 3) % hues.length]}aa)` }
}
function onDown(a: AppDef) {
  clearPress()
  longPressed.value = false
  pressTimer = window.setTimeout(() => { longPressed.value = true; menuApp.value = a }, 520)
}
function clearPress() { if (pressTimer) { clearTimeout(pressTimer); pressTimer = 0 } }
function act(kind: 'open' | 'pin' | 'uninstall') {
  const app = menuApp.value
  if (!app) return
  menuApp.value = null
  if (kind === 'open') emit('open', app)
  else if (kind === 'pin') emit('pin', app)
  else emit('manage')
}
onBeforeUnmount(clearPress)
</script>
