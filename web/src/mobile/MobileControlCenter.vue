<template>
  <div class="ms-cc-mask" @click.self="$emit('close')">
    <section class="ms-cc" aria-label="控制中心">
      <div class="ms-cc-handle"></div>
      <div class="ms-cc-title">控制中心</div>
      <div class="ms-cc-tiles">
        <button class="ms-cc-tile" :class="{ on: session.dark }" @click="session.setDark(!session.dark)">
          <AppIcon name="settings" :size="22" />
          <span>深色模式</span>
          <em>{{ session.dark ? '已开启' : '已关闭' }}</em>
        </button>
        <button class="ms-cc-tile on" @click="refreshPage">
          <AppIcon name="refresh" :size="22" />
          <span>刷新云桌面</span>
          <em>重新同步</em>
        </button>
        <button class="ms-cc-tile" @click="clearCache">
          <AppIcon name="cloud" :size="22" />
          <span>清理静态缓存</span>
          <em>保留登录</em>
        </button>
        <button v-if="tasksAllowed" class="ms-cc-tile" @click="openTransfers">
          <AppIcon name="upload" :size="22" />
          <span>传输任务</span>
          <em>{{ transfer.activeCount ? `${transfer.activeCount} 个进行中` : '查看上传队列' }}</em>
        </button>
      </div>
      <div class="ms-cc-account">
        <div class="avatar">{{ (session.user?.nickname || session.user?.username || 'C').slice(0, 1) }}</div>
        <div>
          <b>{{ session.user?.nickname || session.user?.username }}</b>
          <span>{{ session.site.siteName || 'CloudPan' }} · {{ session.user?.role === 'admin' ? '管理员' : '成员' }}</span>
        </div>
      </div>
      <button class="ms-cc-logout" @click="logout">退出登录</button>
      <div v-if="msg" class="ms-cc-msg">{{ msg }}</div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import { useAppState } from '../stores/appstate'
import { useSession } from '../stores/session'
import { useWindows } from '../stores/windows'
import { useTransfer } from '../stores/transfer'
const emit = defineEmits<{ (e: 'close'): void }>()
const session = useSession()
const appstate = useAppState()
const tasksAllowed = computed(() => appstate.isAvailable('tasks'))
const windows = useWindows()
const transfer = useTransfer()
const msg = ref('')
async function clearCache() {
  try {
    if ('caches' in window) {
      const keys = await caches.keys()
      await Promise.all(keys.map(k => caches.delete(k)))
    }
    msg.value = '静态缓存已清理，文件数据与登录状态不受影响'
  } catch { msg.value = '缓存清理失败，请稍后重试' }
}
function refreshPage() { emit('close'); location.reload() }
function openTransfers() {
  windows.open('tasks', {}, { title: '传输' })
  emit('close')
}
function logout() { emit('close'); session.logout() }
</script>
