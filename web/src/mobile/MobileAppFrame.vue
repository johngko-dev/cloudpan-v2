<template>
  <div class="maf-root">
    <header class="maf-head">
      <button class="maf-back" title="返回" @click="$emit('back')">‹</button>
      <div class="maf-title">{{ win.title || appName }}</div>
      <button class="maf-home" title="回到桌面" @click="$emit('home')">●</button>
    </header>
    <div class="maf-body" :class="{ 'no-scroll': win.app === 'appcenter' }">
      <MobileAppCenter v-if="win.app === 'appcenter'" @open="openFromCenter" @changed="$emit('changed')" />
      <component v-else :is="comp" :key="win.id" :winId="win.id" :props="win.props || {}" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { appComponent } from '../themes/registry'
import { useWindows, type WinState } from '../stores/windows'
import { appDef } from '../stores/apps'
import MobileAppCenter from './MobileAppCenter.vue'

const props = defineProps<{ win: WinState }>()
const emit = defineEmits<{ (e: 'back'): void; (e: 'home'): void; (e: 'changed'): void }>()
const windows = useWindows()
const comp = computed(() => appComponent(props.win.app))
const appName = computed(() => appDef(props.win.app)?.name || props.win.app)
function openFromCenter(id: string) { windows.open(id) }
</script>
