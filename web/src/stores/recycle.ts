import { defineStore } from 'pinia'
import { fsApi } from '../api/modules'
import { getToken } from '../api/http'
import { useSession } from './session'

/**
 * 全局回收站状态（三主题桌面 / Dock / 启动器 / 移动端入口共用）。
 * - 按当前登录身份隔离：切换账号先清零并丢弃旧账号在途响应；
 * - 只缓存条目数，不缓存列表；失败保留当前值，首次加载失败按空回收站显示；
 * - 删除/恢复/彻底删除/清空成功后由 api/modules.ts 派发 cp-recycle-changed 触发刷新。
 */
export const useRecycle = defineStore('recycle', {
  state: () => ({
    count: 0,
    /** 当前 count 归属的身份戳 `${id}:${role}`；空串 = 未绑定 */
    owner: '',
    loading: false,
    /** 最近一次成功同步时间（focus/visibility 节流用） */
    syncedAt: 0,
    /** 请求序号：切换账号/重置后在途响应直接丢弃 */
    seq: 0
  }),
  getters: {
    hasItems: (s) => s.count > 0
  },
  actions: {
    currentOwner(): string {
      const s = useSession()
      return s.user ? `${s.user.id}:${s.user.role}` : ''
    },
    reset() {
      this.seq++
      this.count = 0
      this.owner = ''
      this.syncedAt = 0
      this.loading = false
    },
    /** 身份变化时调用：账号不同则立刻清空上一账号的回收站状态 */
    syncIdentity() {
      const owner = getToken() ? this.currentOwner() : ''
      if (this.owner !== owner) {
        this.seq++
        this.count = 0
        this.owner = owner
        this.syncedAt = 0
      }
      return owner
    },
    async refresh() {
      const owner = this.syncIdentity()
      if (!owner) return
      const seq = ++this.seq
      this.loading = true
      try {
        const list = await fsApi.recycleList()
        // 请求期间切换了账号或 reset：旧响应绝对不能覆盖新账号状态
        if (seq !== this.seq || this.currentOwner() !== owner) return
        this.setCount(Array.isArray(list) ? list.length : 0)
      } catch {
        // 失败保留当前状态；首次加载失败时 count 仍为 0（显示空回收站）
      } finally {
        if (seq === this.seq) this.loading = false
      }
    },
    /** 窗口重新聚焦/页面恢复可见时调用，短时间节流避免频繁请求 */
    async refreshThrottled(ms = 1500) {
      const owner = this.syncIdentity()
      if (!owner) return
      if (this.syncedAt && Date.now() - this.syncedAt < ms) return
      await this.refresh()
    },
    /** 回收站页面拿到列表后直接回写数量，省掉一次重复请求 */
    setCount(n: number) {
      this.count = Math.max(0, Number.isFinite(n) ? Math.floor(n) : 0)
      this.syncedAt = Date.now()
    }
  }
})