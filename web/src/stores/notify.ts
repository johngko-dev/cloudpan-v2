import { watch } from 'vue'
import { defineStore } from 'pinia'
import { notifyApi, type NotifyItem } from '../api/modules'
import { getToken } from '../api/http'
import { useAppState } from './appstate'
import { useWindows } from './windows'
import { notificationTarget } from '../utils/notificationTarget'

// 通知深链：任务中心被停用/无权限时 task 通知仍可展示和已读，但不显示「查看任务」也不尝试开窗
function resolveTarget(n: NotifyItem) {
  return notificationTarget(n, { tasksAvailable: useAppState().isAvailable('tasks') })
}

// 模块级：权限未决时的 watcher（页面生命周期内只建一个，任务栏多次挂载不重复订阅）
let permWatcher: (() => void) | null = null
// 模块级：visibilitychange 监听只绑一次（见 startPolling）
let visBound = false

// SSE 重连退避：EventSource 自带重连节奏不可控且拿不到状态码，改为自行指数退避
const SSE_BASE_DELAY = 1000
const SSE_MAX_DELAY = 60000
const SSE_GIVE_UP = 8 // 连续失败上限：超过则放弃重连（功能被停用/无权限），靠 30s 轮询兜底

// 站内通知：30s 轮询未读数，打开面板时拉取列表
export const useNotify = defineStore('notify', {
  state: () => ({
    list: [] as NotifyItem[],
    unread: 0,
    open: false,
    loading: false,
    timer: 0 as ReturnType<typeof setTimeout> | undefined,
    /** 轮询是否处于活跃期（startPolling~stopPolling）：后台 tab 暂停时 timer 清零但此标志保持，
     *  与「已停止（登出）」区分——回前台据此恢复 */
    pollActive: false,
    es: null as EventSource | null,
    // 实时推送（SSE）是否已断开：面板据此提示"改为定时刷新"
    streamDown: false,
    sseFails: 0,
    sseTimer: 0 as ReturnType<typeof setTimeout> | undefined
  }),
  getters: {
    hasUnread: (s) => s.unread > 0
  },
  actions: {
    async poll() {
      try {
        const r = await notifyApi.unread()
        this.unread = r.count || 0
      } catch (e) {
        // 403 = 权限被收回/功能被停用：必须停轮询，否则每 30s 一个 403 无限持续。
        // startPolling 注释声称「权限变更时 watcher 会重新评估」——实际 appstate 不会
        // 自动重拉 /apps，watcher 感知不到收回，只能在这里终结。401 由 http 拦截器
        // 接管（刷新/登出），不在此处理。
        if ((e as { response?: { status?: number } } | null)?.response?.status === 403) this.stopPolling()
      }
    },
    async openPanel() {
      this.open = !this.open
      if (this.open) await this.refresh()
    },
    close() { this.open = false },
    async refresh() {
      this.loading = true
      try {
        // 未读数必须走专用计数接口：列表上限 50 条，未读超过 50 时按列表重算会把角标数算小
        const [items, u] = await Promise.all([notifyApi.list(50), notifyApi.unread()])
        this.list = items
        this.unread = u.count || 0
      } catch { /* 忽略 */ } finally { this.loading = false }
    },
    async markRead(id: number) {
      const n = this.list.find(x => x.id === id)
      if (!n || n.read) return // 已读项重复点击不应再减未读数
      await notifyApi.read(id)
      n.read = true
      this.unread = Math.max(0, this.unread - 1)
    },
    actionLabel(n: NotifyItem) { return resolveTarget(n)?.label || '' },
    async activate(n: NotifyItem) {
      // 已读失败时保留面板，避免用户点了通知却既没有反馈也没有跳转
      try { await this.markRead(n.id) } catch { return }
      const target = resolveTarget(n)
      if (!target) return
      const windows = useWindows()
      windows.open(target.app, target.props, { title: target.title, icon: target.icon })
      this.close()
    },
    async markAll() {
      await notifyApi.readAll()
      this.list.forEach(n => { n.read = true })
      this.unread = 0
    },
    // 一键软清除：数据保留在库（管理员可在审计/通知记录查看），本地面板立即清空
    async clear() {
      try { await notifyApi.clear() } catch { return }
      this.list = []
      this.unread = 0
    },
    /** 登出/切换账号：停轮询与 SSE，并清空所有通知内存态，防止上一账号列表残留。 */
    reset() {
      this.stopPolling()
      this.list = []
      this.unread = 0
      this.loading = false
      this.open = false
    },
    startPolling() {
      if (this.pollActive) return
      const appstate = useAppState()
      const start = () => {
        if (this.pollActive) return
        // 当前用户被禁用 notify（组/个人权限，与后端 AppGate 一致）：不轮询、不开 SSE，
        // 否则会连续收到 403 且 EventSource 报 MIME 错误；权限变更时 watcher 会重新评估
        if (!appstate.isAvailable('notify')) return
        this.pollActive = true
        this.beginPoll()
        this.startStream() // SSE 实时推送 + 轮询兜底
        // 性能：后台 tab 暂停 30s 轮询（SSE 保持连接，实时事件不受影响），回前台立即补一轮
        if (!visBound) {
          visBound = true
          document.addEventListener('visibilitychange', () => {
            if (document.hidden) {
              if (this.timer) { clearInterval(this.timer); this.timer = 0 }
            } else this.beginPoll()
          })
        }
      }
      // appstate 异步加载：权限未决时不能按"默认允许"开流（无权限用户会拿到 403）
      if (appstate.loaded) start()
      else if (!permWatcher) permWatcher = watch([() => appstate.loaded, () => appstate.allowed], ([l]) => { if (l) start() })
    },
    /** 启动/恢复 30s 轮询 interval（未在活跃期或已在跑则无操作） */
    beginPoll() {
      if (!this.pollActive || this.timer) return
      this.poll()
      this.timer = setInterval(() => this.poll(), 30000)
    },
    stopPolling() {
      this.pollActive = false
      if (this.timer) { clearInterval(this.timer); this.timer = 0 }
      this.stopStream()
      // 释放模块级权限 watcher：登出/切换账号后不再持有旧的 appstate 响应式订阅
      if (permWatcher) { permWatcher(); permWatcher = null }
    },
    // SSE：/api/notify/stream（?t= JWT；EventSource 不能自定义请求头）。
    // 连上新通知立即刷新；失败后自行关闭并按指数退避重连，连续 SSE_GIVE_UP 次仍失败
    // （如功能被管理员停用）则放弃，靠 30s 轮询兜底，并把"实时推送已断开"暴露给面板。
    startStream() {
      this.sseFails = 0
      this.streamDown = false
      this.openStream()
    },
    openStream() {
      if (this.es) { this.es.close(); this.es = null }
      const t = getToken()
      if (!t) return
      let es: EventSource
      try { es = new EventSource('/api/notify/stream?t=' + t) } catch { return }
      es.onopen = () => { this.sseFails = 0; this.streamDown = false; this.refresh() }
      es.addEventListener('notify', () => { this.refresh() })
      es.onerror = () => {
        es.close()
        if (this.es === es) this.es = null
        this.sseFails++
        this.streamDown = true
        if (this.sseFails >= SSE_GIVE_UP) return // 放弃重连：轮询兜底
        // 指数退避 1s → 2s → 4s … 上限 60s；轮询已停（登出）则不再重连
        const delay = Math.min(SSE_MAX_DELAY, SSE_BASE_DELAY * 2 ** (this.sseFails - 1))
        if (this.sseTimer) clearTimeout(this.sseTimer)
        this.sseTimer = window.setTimeout(() => { if (this.timer) this.openStream() }, delay)
      }
      this.es = es
    },
    stopStream() {
      if (this.sseTimer) { clearTimeout(this.sseTimer); this.sseTimer = 0 }
      if (this.es) { this.es.close(); this.es = null }
      this.streamDown = false
      this.sseFails = 0
    }
  }
})
