// Windows 桌面 PWA 安装引导：捕获 Chromium/Edge 的 beforeinstallprompt，
// 保存可延迟触发的安装事件；同时维护「安装完成 / 用户关闭」状态。
import { computed, ref } from 'vue'

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed'; platform: string }>
}

const deferred = ref<BeforeInstallPromptEvent | null>(null)
const installed = ref(false)
const dismissed = ref(localStorage.getItem('cp_pwa_install_dismissed') === '1')
let inited = false

export function isStandaloneMode(): boolean {
  if (typeof window === 'undefined') return false
  return window.matchMedia('(display-mode: standalone)').matches
    || window.matchMedia('(display-mode: window-controls-overlay)').matches
    || (navigator as any).standalone === true
}

export function initInstallPrompt(): void {
  if (inited || typeof window === 'undefined') return
  inited = true
  installed.value = isStandaloneMode()
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault()
    deferred.value = e as BeforeInstallPromptEvent
  })
  window.addEventListener('appinstalled', () => {
    installed.value = true
    deferred.value = null
    try { localStorage.setItem('cp_pwa_installed', '1') } catch { /* 忽略 */ }
  })
}

export const installPromptState = {
  canPrompt: computed(() => !!deferred.value),
  installed,
  dismissed
}

export async function promptInstall(): Promise<'accepted' | 'dismissed' | 'unavailable'> {
  const ev = deferred.value
  if (!ev) return 'unavailable'
  await ev.prompt()
  const choice = await ev.userChoice.catch(() => ({ outcome: 'dismissed' as const }))
  if (choice.outcome === 'accepted') {
    installed.value = true
    deferred.value = null
  }
  return choice.outcome
}

export function dismissInstallPrompt(): void {
  dismissed.value = true
  try { localStorage.setItem('cp_pwa_install_dismissed', '1') } catch { /* 忽略 */ }
}
