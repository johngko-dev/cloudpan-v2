<template>
  <div v-if="ready" class="sw-update" role="status">
    <span>发现 CloudPan 新版本；请先保存正在编辑的内容，再刷新更新。</span>
    <button @click="apply">刷新更新</button>
    <button class="x" aria-label="稍后" @click="ready = false">×</button>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { applySwUpdate } from '../utils/pwa'
const ready = ref(false)
function onReady() { ready.value = true }
async function apply() { ready.value = false; await applySwUpdate() }
onMounted(() => window.addEventListener('cp-sw-update-ready', onReady))
onBeforeUnmount(() => window.removeEventListener('cp-sw-update-ready', onReady))
</script>

<style scoped>
.sw-update { position: fixed; left: 50%; bottom: 20px; transform: translateX(-50%); z-index: 9700; display: flex; align-items: center; gap: 10px; max-width: calc(100vw - 24px); padding: 9px 12px; border-radius: 14px; background: rgba(18,25,48,.94); color: #fff; font-size: 12.5px; box-shadow: 0 10px 30px rgba(0,0,0,.32); }
.sw-update button { flex: none; border: 0; border-radius: 9px; padding: 6px 11px; background: #4f86ff; color: #fff; font-size: 12px; font-weight: 650; cursor: pointer; }
.sw-update button.x { background: rgba(255,255,255,.14); padding: 4px 8px; }
</style>
