import { post } from '../api/http'

/** 前端 UI 动作批量上报（打开目录/打开文件/剪贴板复制剪切/应用启动等） */
export interface OpEvent {
  action: string
  policyId?: number
  path?: string
  destPolicyId?: number
  destPath?: string
  targetType?: string
  itemCount?: number
  sizeBytes?: number
  detail?: string
  source?: 'desktop' | 'mobile' | 'plugin' | 'web'
  meta?: Record<string, any>
  taskId?: string
}

const queue: OpEvent[] = []
let timer: number | undefined
let flushing = false

function detectSource(): 'desktop' | 'mobile' | 'web' {
  try {
    if (window.matchMedia?.('(max-width: 768px)').matches) return 'mobile'
    return 'desktop'
  } catch { return 'web' }
}

async function flush() {
  if (flushing || !queue.length) return
  flushing = true
  const batch = queue.splice(0, queue.length)
  try {
    for (const evt of batch) {
      await post('/operations/event', { ...evt, source: evt.source || detectSource() })
    }
  } catch { /* 上报失败不打扰用户，下次动作会继续上报 */ }
  finally { flushing = false; if (queue.length) schedule() }
}

function schedule() {
  if (timer != null) return
  timer = window.setTimeout(() => { timer = undefined; void flush() }, 350)
}

export function trackOp(action: string, evt: Omit<OpEvent, 'action'> = {}) {
  queue.push({ action, ...evt })
  if (queue.length >= 20) { void flush() } else schedule()
}
