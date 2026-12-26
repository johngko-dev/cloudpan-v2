import { defineStore } from 'pinia'

interface DialogState {
  kind: 'confirm' | 'prompt' | 'alert'
  title: string
  message: string
  inputValue: string
  okText: string
  cancelText: string
  danger: boolean
  /** prompt 输入框类型（如 password；默认 text） */
  inputType?: string
  // 异构 Promise resolver 槽：confirm/prompt/alert 的 resolve 签名各不相同（boolean / string|null / void），
  // 参数位置是逆变的，写 unknown 反而放不进去，故此处保留 any（唯一一处刻意保留）
  resolver: (v: any) => void
}

// 系统内对话框（替代浏览器原生 prompt/alert/confirm —— 原生弹窗会被内嵌浏览器/自动化环境拦截）
export const useUiDialog = defineStore('uiDialog', {
  state: () => ({ d: null as DialogState | null }),
  actions: {
    /** 覆写未关闭的旧对话框前，先把旧 Promise 以取消语义 settle——否则旧调用方的
     *  await 永远挂起（触发场景：双击菜单项/循环内重复调用；resolve 语义与 cancel() 一致） */
    dismissStale() {
      const d = this.d
      if (!d) return
      d.resolver(d.kind === 'prompt' ? null : false)
      this.d = null
    },
    confirm(title: string, message = '', opts: { danger?: boolean; okText?: string } = {}): Promise<boolean> {
      this.dismissStale()
      return new Promise(resolve => {
        this.d = { kind: 'confirm', title, message, inputValue: '', okText: opts.okText || '确定', cancelText: '取消', danger: !!opts.danger, resolver: resolve }
      })
    },
    prompt(title: string, defaultValue = '', okText = '确定', opts: { inputType?: string; message?: string } = {}): Promise<string | null> {
      this.dismissStale()
      return new Promise(resolve => {
        this.d = { kind: 'prompt', title, message: opts.message || '', inputValue: defaultValue, okText, cancelText: '取消', danger: false, inputType: opts.inputType || 'text', resolver: resolve }
      })
    },
    alert(title: string, message = ''): Promise<void> {
      this.dismissStale()
      return new Promise(resolve => {
        this.d = { kind: 'alert', title, message, inputValue: '', okText: '确定', cancelText: '', danger: false, resolver: resolve }
      })
    },
    ok() {
      const d = this.d
      if (!d) return
      d.resolver(d.kind === 'prompt' ? d.inputValue : true)
      this.d = null
    },
    cancel() {
      const d = this.d
      if (!d) return
      d.resolver(d.kind === 'prompt' ? null : false)
      this.d = null
    }
  }
})

export const useToast = defineStore('toast', {
  state: () => ({ list: [] as { id: number; text: string; kind: string }[] }),
  actions: {
    show(text: string, kind = 'info') {
      const id = Date.now() + Math.random()
      this.list.push({ id, text, kind })
      setTimeout(() => { this.list = this.list.filter(t => t.id !== id) }, 3200)
    },
    error(text: string) { this.show(text, 'error') },
    success(text: string) { this.show(text, 'success') }
  }
})
