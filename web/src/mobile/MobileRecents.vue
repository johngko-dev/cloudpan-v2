<template>
  <div class="ms-recents-mask" @click.self="$emit('close')">
    <section class="ms-recents" aria-label="最近任务">
      <div class="ms-recents-head">
        <b>最近任务</b>
        <button @click="$emit('clearAll')">全部关闭</button>
      </div>
      <div v-if="!wins.length" class="ms-recents-empty">没有后台应用</div>
      <div class="ms-recents-list">
        <article v-for="w in wins" :key="w.id" class="ms-recent-card" @click="$emit('focus', w.id)">
          <div class="ms-recent-preview">
            <span class="ms-recent-ico"><AppIcon :name="w.icon || w.app" :size="34" /></span>
            <b>{{ w.title || w.app }}</b>
            <span class="ms-recent-sub">{{ appName(w.app) }}</span>
          </div>
          <button class="ms-recent-close" title="关闭任务" @click.stop="$emit('closeWin', w.id)">×</button>
        </article>
      </div>
      <button class="ms-recents-home" @click="$emit('home')">回到桌面</button>
    </section>
  </div>
</template>

<script setup lang="ts">
import AppIcon from '../components/AppIcon.vue'
import { appDef } from '../stores/apps'
import { mobileAppLabel } from './registry'
defineProps<{ wins: { id: number; app: string; title: string; icon?: string }[] }>()
defineEmits<{ (e: 'close'): void; (e: 'focus', id: number): void; (e: 'closeWin', id: number): void; (e: 'clearAll'): void; (e: 'home'): void }>()
function appName(id: string) { return mobileAppLabel(id, appDef(id)?.name || id) }
</script>
