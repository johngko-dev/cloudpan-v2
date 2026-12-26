<template>
  <!-- 真实 macOS 登录：壁纸上直接放 大时钟 + 头像 + 胶囊输入（无卡片）。
       默认游客登录（不暴露任何账号名）；「使用账号登录」切换账号密码模式 -->
  <div class="login-screen mac-login" :class="wallpaperClass(session.wallpaper)">
    <a v-if="session.site.edition === 'official'" class="cp-login-download" href="https://yun.johngko.com/downloads/" target="_blank" rel="noopener noreferrer" title="下载客户端与桌面程序">
      <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M4 20h16"/></svg>
      <span>下载中心</span>
    </a>
    <div class="mac-clock">
      <div class="t">{{ clock }}</div>
      <div class="d">{{ dateStr }}</div>
    </div>
    <div class="mac-login-form" :class="{ shake: shaking }" v-if="stage === 'form'">
      <!-- 模式选项卡：账号登录为主入口；站点开启游客时才显示「游客」页 -->
      <div class="mac-login-tabs" v-if="session.site.guestLogin">
        <button type="button" :class="{ on: mode === 'account' }" @click="mode = 'account'">账号登录</button>
        <button type="button" :class="{ on: mode === 'guest' }" @click="mode = 'guest'">游客</button>
      </div>
      <template v-if="mode === 'guest' && session.site.guestLogin">
        <div class="avatar">{{ initial }}</div>
        <div class="mac-login-name">游客</div>
        <p class="mac-login-hint">以游客身份浏览云盘，无需密码（工作区 24 小时后自动清理）</p>
        <button class="mac-login-go mac-login-go-text" :disabled="loading" @click="doGuestLogin">
          {{ loading ? '进入中…' : '以游客身份进入' }}
        </button>
      </template>
      <template v-else>
        <div class="avatar">{{ initial }}</div>
        <img v-if="session.site.brandLogo" class="cp-brand-logo" :src="session.site.brandLogo" alt="" />
        <div class="mac-login-name">{{ session.site.siteName }}</div>
        <form @submit.prevent="doLogin">
          <input class="mac-login-input" type="text" placeholder="用户名" v-model="username" autofocus />
          <input class="mac-login-input" type="password" placeholder="密码" v-model="password" />
          <button class="mac-login-go" type="submit" :disabled="loading" title="登录">
            <AppIcon name="fwd" :size="15" />
          </button>
        </form>
      </template>
      <div v-if="errMsg" class="mac-login-err">{{ errMsg }}</div>
      <div v-if="session.site.registerOpen" class="mac-login-reg">
        <a href="#/register">创建新账号</a>
      </div>
      <!-- 演示文档入口（管理台站点设置填入演示分享 token 后显示） -->
      <a v-if="session.site.demoShare" class="mac-login-demo" :href="'#/s/' + session.site.demoShare">体验在线文档</a>
    </div>
    <div v-if="session.site.announcement && stage === 'form'" class="mac-login-notice" v-html="noticeHtml"></div>
    <div class="mac-login-welcome" v-else-if="stage === 'welcome'">
      <div class="avatar">{{ initial }}</div>
      <div class="mac-login-name">欢迎，{{ session.user?.nickname || session.user?.username }}</div>
    </div>
    <button class="mac-power" @click="router.replace('/boot')">
      <AppIcon name="power" :size="15" />
    </button>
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
.mac-login-go-text {
  width: 100%;
  padding: 9px 18px;
  border: none;
  border-radius: 999px;
  background: linear-gradient(135deg, var(--theme-1, #0a84ff), var(--theme-2, #5ac8fa));
  color: #fff;
  font-size: 14px;
  cursor: pointer;
  margin-top: 4px;
}
.mac-login-go-text:disabled { opacity: 0.6; cursor: default; }
/* 模式选项卡（账号登录 / 游客）：毛玻璃胶囊，激活项白底深字（macOS 语言） */
.mac-login-tabs {
  display: inline-flex; gap: 3px; padding: 3px; margin-bottom: 4px;
  background: rgba(255, 255, 255, 0.18); border-radius: 999px;
  -webkit-backdrop-filter: blur(20px); backdrop-filter: blur(20px);
}
.mac-login-tabs button {
  appearance: none; border: none; background: transparent; cursor: pointer;
  color: rgba(255, 255, 255, 0.85); font-size: 13.5px; padding: 7px 24px; border-radius: 999px;
  transition: background 160ms, color 160ms;
}
.mac-login-tabs button:hover { color: #fff; }
.mac-login-tabs button.on {
  background: rgba(255, 255, 255, 0.92); color: #1d1d1f; font-weight: 600;
}
/* 游客页提示语 */
.mac-login-hint {
  margin-top: -4px; color: rgba(255, 255, 255, 0.8); font-size: 12.5px; text-align: center;
  text-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
}
.mac-login-demo {
  display: block;
  margin-top: 14px;
  text-align: center;
  color: #ffffffc8;
  font-size: 12.5px;
  text-decoration: none;
  user-select: none;
  transition: color 150ms;
}
.mac-login-demo:hover {
  color: #fff;
  text-decoration: underline;
}
</style>
