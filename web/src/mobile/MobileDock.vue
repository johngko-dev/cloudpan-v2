<template>
  <nav class="ms-dock" aria-label="Dock">
    <button v-for="it in items" :key="it.id" class="ms-dock-item" @click="$emit('launch', it)">
      <span class="ms-dock-icon"><AppIcon :name="it.icon" :size="24" /></span>
      <span class="ms-dock-label">{{ it.name }}</span>
    </button>
    <button class="ms-dock-item" @click="$emit('more')">
      <span class="ms-dock-icon more"><AppIcon name="appstore" :size="24" /></span>
      <span class="ms-dock-label">更多</span>
    </button>
  </nav>
</template>

<script setup lang="ts">
import AppIcon from '../components/AppIcon.vue'
import type { AppDef } from '../stores/apps'
defineProps<{ items: AppDef[] }>()
defineEmits<{ (e: 'launch', app: AppDef): void; (e: 'more'): void }>()
</script>
