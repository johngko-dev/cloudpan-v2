<template>
  <div class="login-screen" :class="wpClass" style="display: flex; align-items: center; justify-content: center">
    <!-- 拦截页：独立应用模式停用 / 应用不存在 / 未安装 / 功能未开启 -->
    <div v-if="blockReason" class="glass" style="width: 420px; max-width: 90vw; padding: 40px 36px; text-align: center">
      <AppIcon name="lock" :size="40" />
      <div style="font-size: 15px; font-weight: 600; margin-top: 14px; color: var(--text)">{{ blockReason }}</div>
      <div style="font-size: 12.5px; color: var(--text-3); margin-top: 8px">
        {{ blockHint }}
      </div>
      <div style="margin-top: 22px">
        <button class="btn" @click="goHash('#/login')">前往登录页</button>
      </div>
    </div>

    <!-- 极简登录（独立应用模式专用，无桌面外壳） -->
    <div v-else-if="!authed" class="glass" style="width: 360px; max-width: 90vw; padding: 30px 28px">
      <div style="display: flex; align-items: center; gap: 10px; margin-bottom: 18px">
        <AppIcon :name="app?.icon || 'app'" :size="26" />
        <div style="font-size: 15px; font-weight: 600">{{ app?.name || '应用' }} · 独立模式</div>
      </div>
      <div v-if="site.guestLogin" style="margin-bottom: 14px">
        <button class="btn primary" style="width: 100%" :disabled="busy" @click="doGuest">游客登录</button>
      </div>
      <div v-if="site.guestLogin" style="display: flex; align-items: center; gap: 8px; margin-bottom: 14px; font-size: 11px; color: var(--text-3)">
        <div style="flex: 1; height: 1px; background: var(--stroke)"></div>或账号登录<div style="flex: 1; height: 1px; background: var(--stroke)"></div>
      </div>
      <div style="display: flex; flex-direction: column; gap: 10px">
        <input class="input" v-model="username" placeholder="用户名" @keyup.enter="doLogin" />
        <input class="input" type="password" v-model="password" placeholder="密码" :disabled="busy" @keyup.enter="doLogin" />
        <div v-if="errMsg" style="font-size: 12px; color: #e5534b">{{ errMsg }}</div>
        <button class="btn primary" :disabled="busy" @click="doLogin">{{ busy ? '登录中…' : '登录' }}</button>
      </div>
    </div>

    <!-- 全屏应用（无桌面/任务栏外壳） -->
    <div v-else-if="appComp" style="width: 100%; height: 100%; display: flex; flex-direction: column; background: var(--bg1)">
      <div style="display: flex; align-items: center; gap: 8px; padding: 8px 14px; border-bottom: 1px solid var(--stroke); flex: none; background: var(--card)">
        <AppIcon :name="app?.icon || 'app'" :size="17" />
        <b style="font-size: 13px">{{ app?.name }}</b>
        <span style="font-size: 11px; color: var(--text-3)">独立模式</span>
        <div style="flex: 1"></div>
        <!-- 应用操作区（与窗口模式同一挂载点）：独立模式没有窗口标题栏，操作按钮落在顶栏右侧 -->
        <div class="win-tb-actions" ref="tbActions"></div>
        <button class="tool-btn" title="返回桌面" @click="goHash('#/desktop')">
          <AppIcon name="grid" :size="14" /> 桌面
        </button>
        <button class="tool-btn" title="退出登录" @click="logout">
          <AppIcon name="close" :size="14" /> 退出
        </button>
      </div>
      <div style="flex: 1; overflow: hidden; display: flex">
        <component :is="appComp" :winId="'standalone'" :props="{}" />
      </div>
    </div>
    <!-- 独立模式没有桌面外壳挂载 DialogHost：toast/对话框宿主在此自带，
         否则应用内所有 toast/确认框都会静默丢失 -->
    <DialogHost />
  </div>
</template>

<script setup lang="ts">
// 独立应用模式（#/app/<app>）：不经过桌面外壳，直接全屏打开单个应用。
// 开关：站点设置 standalone_apps（默认开；关闭后访问显示拦截页）。
// 鉴权：未登录显示极简登录（账号 / 游客），登录后按功能门控校验再渲染。
import { ref, computed, provide, onMounted, onBeforeUnmount, watch } from 'vue'
import { useRoute } from 'vue-router'
import axios from 'axios'
import AppIcon from '../components/AppIcon.vue'
import DialogHost from './DialogHost.vue'
import { appDef, canUseApp, syncPackages } from '../stores/apps'
import { useAppState } from '../stores/appstate'
import { appComponent } from '../themes/registry'
import { wallpaperClass } from '../assets/wallpapers'
import { useSession } from '../stores/session'
import { authApi } from '../api/modules'
import { getToken, setToken, clearToken } from '../api/http'
import { TITLEBAR_ACTIONS } from './useWindowChrome'

const route = useRoute()
const session = useSession()
const appstate = useAppState()
const appId = computed(() => (route.params.app as string) || '')
const app = computed(() => appDef(appId.value))
const appComp = computed(() => {
  // 与桌面 windows.open 共用同一套准入：管理员全通；普通用户按 adminOnly / 插件授权 / 核心功能授权判定。
  // 除初始化外还要拦住切换账号后的旧组件实例，防止上一账号的管理台数据残留显示。
  if (!ready.value || !app.value || !canUseApp(app.value.id)) return null
  try { return appComponent(app.value.id) } catch { return null }
})

const ready = ref(false)
const authed = ref(false)
const blockReason = ref('')
const blockHint = ref('')
const busy = ref(false)
const errMsg = ref('')
const username = ref('')
const password = ref('')
const site = ref<any>({ guestLogin: false, standaloneApps: true, theme: 'win12' })

// 顶栏右侧的应用操作区挂载点（与窗口标题栏同一注入键，应用组件无需感知自己跑在哪种外壳里）
const tbActions = ref<HTMLElement | null>(null)
provide(TITLEBAR_ACTIONS, tbActions)

const wpClass = computed(() => wallpaperClass(session.wallpaper))

function blocked(reason: string, hint: string) {
  blockReason.value = reason
  blockHint.value = hint
}

async function loadPublic() {
  try {
    const r: any = (await axios.get('/api/site/public')).data
    if (r.code === 0) site.value = { ...site.value, ...r.data }
  } catch { /* 离线 */ }
}

// 应用商店里的插件按「已安装包」动态注册进 APPS；独立模式直达 #/app/<插件id> 时
// 桌面外壳没有运行过，必须先同步已安装包，否则 appDef() 会误判「应用不存在」。
async function loadPackagesAndSync() {
  await appstate.loadPackages()
  syncPackages(appstate.packages)
}

function checkAppAccess(): boolean {
  if (!app.value) return true
  if (canUseApp(app.value.id)) return true
  if (app.value.adminOnly) {
    blocked('无权访问', `「${app.value.name}」仅管理员可用，当前账号无权访问`)
  } else {
    blocked('功能未开启或暂无权限', `「${app.value.name}」当前账号暂无权限或功能已停用，请联系管理员`)
  }
  return false
}

async function checkAuth() {
  if (!getToken()) {
    authed.value = false
    return
  }
  try {
    await session.loadMe()
    if (!(await appstate.load())) throw new Error('unauthorized')
    await loadPackagesAndSync()
  } catch {
    clearToken()
    authed.value = false
    return
  }
  blockReason.value = ''
  blockHint.value = ''
  authed.value = checkAppAccess()
}

async function init() {
  blockReason.value = ''
  await loadPublic()
  if (site.value.standaloneApps === false) {
    blocked('独立应用模式已停用', '管理员已在站点设置中关闭「独立应用模式」，请通过完整系统访问')
    ready.value = true
    return
  }
  if (getToken()) await checkAuth()
  if (blockReason.value) { ready.value = true; return }
  if (!app.value) {
    // 未登录时暂不判定不存在（插件包需登录后才能拉取），先允许账号/游客登录
    if (authed.value) {
      blocked('应用不存在', '该应用未注册或已被移除（#/app/<应用ID>）')
    }
    ready.value = true
    return
  }
  // 自装清单在独立模式不会自动加载（installableApps 与桌面共用 appstate store），
  // 不先拉取的话刷新 #/app/<可选应用> 会因 installed=[] 误判"应用未安装"
  if (app.value.installable) await appstate.loadInstalled()
  if (authed.value && app.value.installable && !appstate.isInstalled(app.value.id)) {
    blocked('应用未安装', `「${app.value.name}」是可选应用，请先在应用中心安装`)
    ready.value = true
    return
  }
  ready.value = true
}

async function doLogin() {
  busy.value = true; errMsg.value = ''
  try {
    const { loginWithSecondFactor } = await import('./usePasswordLogin')
    const d = await loginWithSecondFactor(username.value, password.value)
    if (!d.token) throw new Error('登录失败')
    setToken(d.token, d.refreshToken)
    await checkAuth()
    if (!authed.value && !blockReason.value) errMsg.value = '登录失败'
    if (authed.value && !app.value) blocked('应用不存在', '该应用未注册或已被移除（#/app/<应用ID>）')
  } catch (e: any) {
    errMsg.value = e.message || '登录失败'
  } finally {
    busy.value = false
  }
}
async function doGuest() {
  busy.value = true; errMsg.value = ''
  try {
    const d = await authApi.guest()
    setToken(d.token, d.refreshToken)
    await checkAuth()
    if (!authed.value && !blockReason.value) errMsg.value = '游客登录失败'
    if (authed.value && !app.value) blocked('应用不存在', '该应用未注册或已被移除（#/app/<应用ID>）')
  } catch (e: any) {
    errMsg.value = e.message || '游客登录失败'
  } finally {
    busy.value = false
  }
}
function logout() {
  clearToken()
  session.user = null
  authed.value = false
  blockReason.value = ''
  void import('../stores/accountReset').then(m => m.resetAccountScopedState())
  location.hash = '#/login'
}
// 模板内联表达式里的裸 location 会被 SFC 编译器当作 setup 绑定解析（得到 undefined），
// 故导航统一走脚本内的全局 location
function goHash(h: string) { location.hash = h }

// SPA 内切换 /app/a → /app/b 时重新校验
watch(appId, () => { init() })

onMounted(() => {
  session.initTheme()
  session.loadSite()
  init()
})
onBeforeUnmount(() => { /* 无定时器 */ })
</script>

<style scoped>
/* 复用登录页毛玻璃卡片风格（.glass/.btn/.input 为全局类） */
</style>
