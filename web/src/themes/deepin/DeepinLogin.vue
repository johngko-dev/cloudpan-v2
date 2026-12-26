<template>
  <!-- DDE 25 登录：左 40% 大时钟 / 右 60% 用户区 / 右下圆形按钮 / 左下 logo -->
  <div class="login-screen" :class="wallpaperClass(session.wallpaper)">
    <a v-if="session.site.edition === 'official'" class="cp-login-download" href="https://yun.johngko.com/downloads/" target="_blank" rel="noopener noreferrer" title="下载客户端与桌面程序">
      <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M4 20h16"/></svg>
      <span>下载中心</span>
    </a>
    <div class="dde-login-clock">
      <div class="t">{{ clock }}</div>
      <div class="d">{{ dateStr }}</div>
    </div>

    <!-- 账号登录为主入口（大选项卡切 账号/游客）；站点开启游客时才显示「游客」页 -->
    <div class="dde-login-user" :class="{ shake: shaking }" v-if="stage === 'form'">
      <div class="dde-login-tabs" v-if="session.site.guestLogin">
        <button type="button" :class="{ on: mode === 'account' }" @click="mode = 'account'">账号登录</button>
        <button type="button" :class="{ on: mode === 'guest' }" @click="mode = 'guest'">游客</button>
      </div>
      <template v-if="mode === 'guest' && session.site.guestLogin">
        <div class="avatar">{{ initial }}</div>
        <div class="uname">游客</div>
        <p class="dde-login-hint">以游客身份浏览云盘，无需密码（工作区 24 小时后自动清理）</p>
        <button class="btn primary" style="margin-top: 12px" :disabled="loading" @click="doGuestLogin">{{ loading ? '进入中…' : '以游客身份进入' }}</button>
      </template>
      <template v-else>
        <div class="avatar">{{ initial }}</div>
        <img v-if="session.site.brandLogo" class="cp-brand-logo" :src="session.site.brandLogo" alt="" />
        <div class="uname">{{ session.site.siteName }}</div>
        <form style="display: flex; flex-direction: column; gap: 10px; margin-top: 12px" @submit.prevent="doLogin">
          <input class="input" type="text" placeholder="用户名" v-model="username" autofocus />
          <input class="input" type="password" placeholder="密码" v-model="password" />
          <button class="btn primary" type="submit" :disabled="loading">{{ loading ? '登录中…' : '登 录' }}</button>
        </form>
      </template>
      <div v-if="errMsg" class="dde-login-err">{{ errMsg }}</div>
      <div v-if="session.site.registerOpen" class="dde-login-reg">
        <a href="#/register">注册新账号</a>
      </div>
      <!-- 演示文档入口（管理台站点设置填入演示分享 token 后显示） -->
      <div v-if="session.site.demoShare" class="dde-login-demo">
        <a :href="'#/s/' + session.site.demoShare">体验在线文档</a>
      </div>
      <div v-if="session.site.announcement" class="dde-login-notice" v-html="noticeHtml"></div>
    </div>
    <div v-else-if="stage === 'welcome'" class="dde-login-user">
      <div class="avatar">{{ initial }}</div>
      <div class="uname">欢迎，{{ session.user?.nickname || session.user?.username }}</div>
    </div>

    <div class="dde-ctrls-br">
      <button class="dde-round-btn" title="关机" @click="router.replace('/boot')"><AppIcon name="power" :size="15" /></button>
    </div>
    <div class="dde-logo-bl">
      <AppIcon name="cloud" :size="24" class="lg" />
      <span>CloudPan 25</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { useSession } from '../../stores/session'
import { wallpaperClass } from '../../assets/wallpapers'
import { setToken } from '../../api/http'
import AppIcon from '../../components/AppIcon.vue'
import { renderMD } from '../../utils/markdown'

const router = useRouter()
const session = useSession()
// 公告支持 Markdown（管理台站点设置编写，DOMPurify 消毒后渲染）
const noticeHtml = computed(() => renderMD(session.site.announcement || ''))
// 登录模式：account=账号密码（主入口/默认）/ guest=游客。站点关闭游客登录后强制账号模式
const mode = ref<'guest' | 'account'>('account')
const username = ref('')
const password = ref('')
const loading = ref(false)
const shaking = ref(false)
const stage = ref<'form' | 'welcome'>('form')
const errMsg = ref('')
const clock = ref('')
const dateStr = ref('')
let timer: number

const initial = computed(() => (mode.value === 'guest' ? '游' : ((username.value || '用').charAt(0).toUpperCase())))

watch(() => session.site.guestLogin, (ok) => { if (!ok) mode.value = 'account' })

function tick() {
  const d = new Date()
  clock.value = d.toTimeString().slice(0, 5)
  dateStr.value = `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日 星期${'日一二三四五六'[d.getDay()]}`
}
onMounted(() => {
  session.loadSite()
  tick(); timer = setInterval(tick, 10000)
})
onBeforeUnmount(() => clearInterval(timer))

async function doGuestLogin() {
  if (loading.value) return
  loading.value = true
  errMsg.value = ''
  try {
    const res = await import('../../api/modules').then(m => m.authApi.guest())
    setToken(res.token!, res.refreshToken!)
    await session.loadMe()
    stage.value = 'welcome'
    setTimeout(() => router.replace('/desktop'), 900)
  } catch (e: any) {
    errMsg.value = e.message
    shaking.value = true
    setTimeout(() => (shaking.value = false), 450)
    mode.value = 'account'
  } finally {
    loading.value = false
  }
}

async function doLogin() {
  if (!username.value || !password.value || loading.value) return
  loading.value = true
  try {
    const res = await import('../../shell/usePasswordLogin').then(m => m.loginWithSecondFactor(username.value, password.value))
    setToken(res.token!, res.refreshToken!)
    await session.loadMe()
    stage.value = 'welcome'
    setTimeout(() => router.replace('/desktop'), 900)
  } catch (e: any) {
    errMsg.value = e.message
    shaking.value = true
    setTimeout(() => (shaking.value = false), 450)
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
/* 模式选项卡（账号登录 / 游客）：DDE 分段控件，激活项主题蓝底白字 */
.dde-login-tabs {
  display: inline-flex; gap: 3px; padding: 3px; margin-bottom: 2px;
  background: rgba(255, 255, 255, 0.16); border-radius: 9px;
  backdrop-filter: blur(16px); -webkit-backdrop-filter: blur(16px);
}
.dde-login-tabs button {
  appearance: none; border: none; background: transparent; cursor: pointer;
  color: rgba(255, 255, 255, 0.8); font-size: 13.5px; padding: 7px 26px; border-radius: 6px;
  transition: background 160ms, color 160ms;
}
.dde-login-tabs button:hover { color: #fff; }
.dde-login-tabs button.on { background: var(--theme-1); color: #fff; font-weight: 600; }
/* 游客页提示语 */
.dde-login-hint {
  margin-top: -4px; color: rgba(255, 255, 255, 0.8); font-size: 12.5px; text-align: center;
  text-shadow: 0 1px 6px rgba(0, 0, 0, 0.4);
}
.dde-login-demo {
  margin-top: 12px;
  text-align: center;
}
.dde-login-demo a {
  display: inline-block;
  color: #ffffffc0;
  font-size: 12.5px;
  padding: 5px 14px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.1);
  text-decoration: none;
  user-select: none;
  transition: background 150ms, color 150ms;
}
.dde-login-demo a:hover {
  background: rgba(255, 255, 255, 0.2);
  color: #fff;
}
</style>
