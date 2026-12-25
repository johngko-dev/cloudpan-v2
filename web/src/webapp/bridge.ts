// CloudPan 宿主文件能力（供 PackageHost MessageChannel RPC 调用）：
// 只处理用户经宿主选择器确认的文件，不向沙箱 iframe 暴露登录令牌或父窗口全局对象。
import { ref, type Ref } from 'vue'
import { fsApi, uploadApi } from '../api/modules'


export interface PickFileResult {
  policyId: number
  path: string        // 文件模式 = 文件完整相对路径；文件夹模式 = 目录相对路径
  name: string
  ext: string
  size: number
  url: string         // rawUrl（带 ?t= token），供 <img>/<video>/fetch 直接使用
}
export interface PickOpts {
  title?: string
  filter?: string | null   // 逗号分隔扩展名，空 = 全部
  folder?: boolean         // true = 选目录
  initial?: { policyId?: number; dir?: string }
}

// ---- 文件选择请求队列（FilePickerHost.vue 消费）----
interface Pending { opts: PickOpts; resolve: (v: PickFileResult | null) => void }
const queue: Ref<Pending[]> = ref([])
export function requestFilePick(opts: PickOpts): Promise<PickFileResult | null> {
  return new Promise(resolve => {
    // 整体替换数组而非 push：watch(pickQueue) 只响应 .value 替换（无 deep），
    // 原地 push 不会触发对话框打开
    queue.value = [...queue.value, { opts, resolve }]
  })
}
export const pickQueue = queue

// ---- 保存通道 ----
const TEXT_EXT = new Set(['txt', 'md', 'markdown', 'json', 'csv', 'log', 'js', 'mjs', 'ts', 'vue', 'css', 'scss', 'html', 'htm', 'xml', 'yml', 'yaml', 'ini', 'cfg', 'conf', 'sh', 'bash', 'bat', 'ps1', 'py', 'go', 'java', 'c', 'h', 'cpp', 'sql', 'excalidraw', 'drawio', 'smm', 'svg', 'txtx'])
function isTextLike(name: string, type: string): boolean {
  if ((type || '').startsWith('text/')) return true
  const i = name.lastIndexOf('.')
  return i >= 0 && TEXT_EXT.has(name.slice(i + 1).toLowerCase())
}
async function sha256Hex(blob: Blob): Promise<string> {
  const buf = await blob.arrayBuffer()
  const d = await crypto.subtle.digest('SHA-256', buf)
  return Array.from(new Uint8Array(d)).map(b => b.toString(16).padStart(2, '0')).join('')
}
export async function saveBlob(policyId: number, path: string, blob: Blob): Promise<void> {
  const norm = String(path || '').replace(/\\/g, '/').replace(/^\/+/, '')
  if (!norm) throw new Error('保存路径为空')
  const i = norm.lastIndexOf('/')
  const dir = i > 0 ? norm.slice(0, i) : ''
  const name = i >= 0 ? norm.slice(i + 1) : norm
  if (!name) throw new Error('保存文件名不能为空')
  // 小文本走 writeText（免分片会话）；其余走标准上传泵（单分片）
  if (isTextLike(name, blob.type) && blob.size < 2 * 1024 * 1024) {
    await fsApi.writeText(policyId, norm, await blob.text())
    return
  }
  const r = await uploadApi.init({ policyId, parent: dir, name, size: blob.size, hash: await sha256Hex(blob), chunkSize: Math.max(blob.size, 1) })
  if (r.instant === true) return // 布尔判别式必须显式比较，TS 的真值判断不收窄
  if (r.skipped === true) return // 同名同大小命中：内容相同，等效保存成功（此前未处理，undefined 会拼进分片 URL）
  if (!r.sessionId) throw new Error('上传会话创建失败')
  await uploadApi.chunk(r.sessionId, 0, blob)
  await uploadApi.complete(r.sessionId)
  // 服务端 complete 只负责把会话置为 merging 并异步合并；必须等到 completed 文件才真正落盘，
  // 否则调用方紧接着打开/预览刚保存的文件会 404（保存成功提示也名不副实）。
  const deadline = Date.now() + 10 * 60 * 1000
  for (;;) {
    const st = await uploadApi.status(r.sessionId)
    if (st.status === 'completed') return
    if (st.status === 'failed' || st.status === 'error' || st.status === 'canceled') {
      throw new Error(st.error || '文件合并失败，请重试')
    }
    if (st.status === 'uploading' && st.error) {
      throw new Error(st.error || '文件合并失败，请重试')
    }
    if (Date.now() > deadline) {
      throw new Error('文件仍在服务器合并中，保存超时，请稍后重试')
    }
    await new Promise(resolve => setTimeout(resolve, 200))
  }
}
