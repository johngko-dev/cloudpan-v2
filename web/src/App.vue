<template>
  <router-view />
  <!-- v9os 商店 webapp 的选文件/保存文件对话框宿主（bridge.ts 的 pickQueue 驱动） -->
  <FilePickerHost />
  <!-- 本地计算桥（本机渲染助手）全局连接/配对弹窗 -->
  <LocalComputeDialog />
  <SwUpdateNotice />
  <!-- 全局文件复制/剪切任务进度对话框（桌面/移动通用） -->
  <FileOpsDialog />
</template>

<script setup lang="ts">
import { watch, onMounted, onBeforeUnmount } from 'vue'
import { useSession } from './stores/session'
import { useAppState } from './stores/appstate'
import { useRecycle } from './stores/recycle'
import { ensureBootData } from './stores/boot'
import FilePickerHost from './webapp/FilePickerHost.vue'
import LocalComputeDialog from './webapp/LocalComputeDialog.vue'
import SwUpdateNotice from './shell/SwUpdateNotice.vue'
import FileOpsDialog from './shell/FileOpsDialog.vue'

// 登录/切换账号后补拉功能清单：启动时的 load() 发生在登录前（无令牌，401），
// 而 /apps 的 allowed 与当前用户相关——身份确定后必须重新拉取，
// 否则无权限的功能（如被用户组禁用的终端）入口不会隐藏
const session = useSession()
const appstate = useAppState()
const recycle = useRecycle()
let accessTimer: number | undefined
const onRecycleChanged = () => { void recycle.refresh() }
const onRecycleFocus = () => { void recycle.refreshThrottled() }
const onRecycleVisibility = () => { if (!document.hidden) void recycle.refreshThrottled() }
onMounted(() => {
  // 权限/插件启停即时生效：每 12 秒轻量检查 permVersion，变更时重拉权限与插件清单
  accessTimer = window.setInterval(() => { if (session.user) appstate.refreshIfChanged() }, 12000)
  // 回收站双状态图标：全局监听写操作事件与回到前台，离开桌面/切主题/移动布局都能同步
  window.addEventListener('cp-recycle-changed', onRecycleChanged)
  window.addEventListener('cp-refresh-recycle', onRecycleChanged)
  window.addEventListener('focus', onRecycleFocus)
  document.addEventListener('visibilitychange', onRecycleVisibility)
})
onBeforeUnmount(() => {
  if (accessTimer) clearInterval(accessTimer)
  window.removeEventListener('cp-recycle-changed', onRecycleChanged)
  window.removeEventListener('cp-refresh-recycle', onRecycleChanged)
  window.removeEventListener('focus', onRecycleFocus)
  document.removeEventListener('visibilitychange', onRecycleVisibility)
})
watch(() => session.user ? `${session.user.id}:${session.user.role}` : '', (id) => {
  // 身份确定/切换后补拉功能清单：ensureBootData 内部按 loadedFor 身份戳判断，
  // 同一身份幂等跳过、跨身份重拉（去重并发），不再裸调 apps.load() 造成重复请求
  if (id) {
    ensureBootData()
    void recycle.refresh()
  } else {
    recycle.reset()
  }
}, { immediate: true })
</script>
