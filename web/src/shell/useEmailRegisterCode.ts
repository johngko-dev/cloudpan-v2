// 注册页「邮箱验证码」发送与 60 秒冷却：Windows / macOS / Deepin 三套主题共用。
import { ref, onBeforeUnmount } from 'vue'
import { authApi } from '../api/modules'

export function useEmailRegisterCode(onError: (msg: string) => void) {
  const sending = ref(false)
  const cooldown = ref(0)
  let timer: number | undefined
  function start(seconds: number) {
    window.clearInterval(timer)
    cooldown.value = Math.max(0, Math.ceil(seconds || 0))
    if (!cooldown.value) return
    timer = window.setInterval(() => {
      cooldown.value = Math.max(0, cooldown.value - 1)
      if (!cooldown.value) window.clearInterval(timer)
    }, 1000)
  }
  async function send(username: string, email: string) {
    if (sending.value || cooldown.value > 0) return
    if (!username.trim()) { onError('请先填写用户名，再发送邮箱验证码'); return }
    if (!email.trim()) { onError('请填写邮箱地址'); return }
    onError('')
    sending.value = true
    try {
      const r = await authApi.registerSendCode(username.trim(), email.trim())
      start(r.retryAfter || 60)
    } catch (e: any) {
      onError(e?.message || '发送验证码失败')
    } finally {
      sending.value = false
    }
  }
  onBeforeUnmount(() => window.clearInterval(timer))
  return { sending, cooldown, send }
}