<template>
  <header class="ms-status" @click="$emit('control')">
    <span class="ms-status-time">{{ clock }}</span>
    <span class="ms-status-brand">CloudPan</span>
    <span class="ms-status-right">
      <span class="ms-signal" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
      <span class="ms-net">5G</span>
      <span class="ms-battery" aria-label="电量"><i :style="{ width: battery + '%' }"></i></span>
    </span>
  </header>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

const now = ref(new Date())
const battery = ref(82)
let timer = 0
const clock = computed(() => now.value.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false }))
function tick() { now.value = new Date() }
async function readBattery() {
  try {
    const b = (navigator as any).getBattery?.()
    if (b) { battery.value = Math.round((await b).level * 100) }
  } catch { /* 忽略：不支持 Battery API 时显示占位电量 */ }
}
onMounted(() => { timer = window.setInterval(tick, 1000); tick(); void readBattery() })
onBeforeUnmount(() => { if (timer) clearInterval(timer) })
defineEmits<{ (e: 'control'): void }>()
</script>
