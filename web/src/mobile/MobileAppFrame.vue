<template>
  <div class="maf-root" :class="{ 'maf-standalone': standalone || blocked }">
    <header v-if="!standalone && !blocked" class="maf-head">
      <button class="maf-back" title="返回" @click="$emit('back')">‹</button>
      <div class="maf-title">{{ win.title || appName }}</div>
      <button class="maf-home" title="回到桌面" @click="$emit('home')">●</button>
    </header>
    <div class="maf-body" :class="{ 'no-scroll': standalone || blocked || win.app === 'appcenter' }">
      <div v-if="blocked" class="maf-blocked">
        <div class="maf-blocked-ico"><AppIcon name="lock" :size="30" /></div>
        <b>{{ blocked === 'admin' ? '管理后台请在电脑端操作' : '该应用未适配手机端' }}</b>
        <p>{{ blocked === 'admin' ? '手机端只提供文件、传输、设置与应用中心等个人功能。' : '请使用电脑端打开此应用，手机端不会加载桌面窗口。' }}</p>
        <button @click="$emit('home')">回到桌面</button>
      </div>
      <component
        v-else
        ref="coreRef"
        :is="comp"
        :key="win.id"
        :winId="win.id"
        :props="win.props || {}"
        @back="$emit('back')"
        @changed="$emit('changed')"
        @open="openFromCenter"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import { useWindows, type WinState } from '../stores/windows'
import { appDef } from '../stores/apps'
import { canOpenMobileApp, isStandaloneMobileApp, mobileAppComponent, mobilePackageComponent } from './registry'

const props = defineProps<{ win: WinState }>()
const emit = defineEmits<{ (e: 'back'): void; (e: 'home'): void; (e: 'changed'): void }>()
const windows = useWindows()
const coreRef = ref<any>(null)
const def = computed(() => appDef(props.win.app))
const isPackage = computed(() => !!def.value?.package)
const blocked = computed(() => {
  if (props.win.app === 'admin') return 'admin'
  if (!canOpenMobileApp(props.win.app, isPackage.value)) return 'unsupported'
  return ''
})
const standalone = computed(() => !isPackage.value && !blocked.value && isStandaloneMobileApp(props.win.app))
const comp = computed(() => {
  if (isPackage.value) return mobilePackageComponent(props.win.app)
  return mobileAppComponent(props.win.app)
})
const appName = computed(() => def.value?.name || props.win.app)

/** 交给当前移动应用先处理返回（关闭预览 / 退出多选 / 返回上级）；true 表示已消费 */
async function handleBack(): Promise<boolean> {
  if (blocked.value) return false
  const fn = coreRef.value?.handleBack
  if (typeof fn === 'function') {
    try { return !!(await fn()) } catch { return false }
  }
  return false
}
function openFromCenter(id: string) {
  if (canOpenMobileApp(id, !!appDef(id)?.package)) windows.open(id)
}
defineExpose({ handleBack })
</script>