// CloudPan 本地计算桥（宿主侧）：
// 插件运行在 opaque-origin iframe 中，无法直接访问 127.0.0.1 的本机渲染助手；
// 所有探测、配对、HMAC 签名请求、分片上传与结果下载都由宿主根页面完成，再经 MessageChannel 把结果 Blob 交给插件。
// 安全边界：本机助手只监听回环地址并校验站点来源；配对后每个请求都用设备密钥做 HMAC-SHA256 签名。
import { ref } from 'vue'

export interface HelperEncoder {
  id: string
  name: string
  hardware: boolean
}
export interface HelperCapabilities {
  ffmpeg: boolean
  ffmpegVersion?: string
  videoEncoders?: HelperEncoder[]
  audioEncoders?: string[]
  preferredVideo?: string
  preferredAudio?: string
  hardwareAccelerated?: boolean
  gpu?: string
  supportedProfiles?: string[]
  supportedTargets?: string[]
  /** 0.1.3+：支持导出开始时预创建任务并上报浏览器合成阶段进度 */
  preparedJobs?: boolean
}
export type LoopbackPermissionState = 'granted' | 'prompt' | 'denied' | 'unsupported'
export interface LocalComputeStatus {
  installed: boolean
  paired?: boolean
  port?: number
  helperName?: string
  helperVersion?: string
  capabilities?: HelperCapabilities
  reason?: string
  /** Chrome/Edge 145+ 本地网络访问权限（loopback-network / “此设备上的应用”） */
  permission?: LoopbackPermissionState
}
export interface LocalHelperToken {
  port: number
  origin: string
  tokenId: string
  secret: string
  helperName: string
  helperVersion: string
  capabilities?: HelperCapabilities
  pairedAt: number
}
export interface LocalJobOptions {
  target: string
  videoCopy?: boolean
  preferHardware?: boolean
  mute?: boolean
  width?: number
  height?: number
  fps?: number
  bitrate?: number
  audioBitrate?: number
  duration?: number
  [key: string]: unknown
}
export interface LocalJobRequest {
  requestId?: string
  /** prepareLocalJob 成功返回的任务编号；存在时直接向该任务附加媒体并上传 */
  preparedJobId?: string
  profile: 'video' | 'audio'
  options: LocalJobOptions
  main: Blob | ArrayBuffer | Uint8Array
  audio?: Blob | ArrayBuffer | Uint8Array | null
}
export interface PreparedLocalJob {
  supported: boolean
  requestId: string
  jobId?: string
  port?: number
  error?: string
  reason?: string
}
export interface LocalJobProgress {
  requestId: string
  jobId?: string
  phase: 'preparing' | 'uploading' | 'queued' | 'running' | 'done' | 'error' | 'cancelled'
  state?: string
  progress?: number
  renderer?: string
  error?: string
}
export interface LocalJobResult {
  ok: true
  blob: Blob
  mime: string
  renderer: string
  jobId: string
}

const TOKEN_KEY = 'cp.localCompute.session.v1'
const HELPER_NAME = 'CloudPan Render Helper'
const HELPER_PORTS = [38471, 38472, 38473, 38474, 38475]
// 本地增强组件由官方母程序分发；从 GitHub 下载部署到其他域名的实例也统一指向 yun.johngko.com 下载。
export const HELPER_DOWNLOAD_URL = 'https://yun.johngko.com/downloads/cloudpan-render-helper/CloudPanRenderHelper-Setup-0.1.3.exe'
export const HELPER_DOWNLOAD_NAME = 'CloudPanRenderHelper-Setup-0.1.3.exe'
export const HELPER_DOWNLOAD_SIZE = '约 50 MB'

const activeJobs = new Map<string, { port: number; jobId: string; cancelled: boolean }>()

function hex(buf: ArrayBuffer | Uint8Array): string {
  const arr = buf instanceof Uint8Array ? buf : new Uint8Array(buf)
  let out = ''
  for (let i = 0; i < arr.length; i++) out += arr[i].toString(16).padStart(2, '0')
  return out
}
function randomHex(bytes = 16): string {
  const b = new Uint8Array(bytes)
  crypto.getRandomValues(b)
  return hex(b)
}
async function sha256HexBytes(data: Uint8Array): Promise<string> {
  // 复制到独立 ArrayBuffer，规避 SharedArrayBuffer/偏移视图导致的 subtle.digest 兼容问题
  const copy = new Uint8Array(data.byteLength)
  copy.set(data)
  return hex(await crypto.subtle.digest('SHA-256', copy.buffer))
}
function hexToBytes(s: string): Uint8Array {
  if (!/^[0-9a-f]+$/i.test(s) || s.length % 2 !== 0) throw new Error('本机助手设备凭证已损坏，请重新配对')
  const out = new Uint8Array(s.length / 2)
  for (let i = 0; i < out.length; i++) out[i] = parseInt(s.slice(i * 2, i * 2 + 2), 16)
  return out
}
async function hmacHex(secretHex: string, payload: string): Promise<string> {
  const key = await crypto.subtle.importKey('raw', hexToBytes(secretHex), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign'])
  const sig = await crypto.subtle.sign('HMAC', key, new TextEncoder().encode(payload))
  return hex(sig)
}

export function loadLocalToken(): LocalHelperToken | null {
  try {
    const raw = localStorage.getItem(TOKEN_KEY)
    if (!raw) return null
    const t = JSON.parse(raw)
    if (!t || !t.tokenId || !t.secret || !t.port) return null
    return t as LocalHelperToken
  } catch {
    return null
  }
}
function saveLocalToken(t: LocalHelperToken) {
  try { localStorage.setItem(TOKEN_KEY, JSON.stringify(t)) } catch { /* 隐私模式忽略 */ }
}
export function clearLocalToken() {
  try { localStorage.removeItem(TOKEN_KEY) } catch { /* ignore */ }
}

interface HealthInfo {
  name: string
  version: string
  paired: boolean
  capabilities?: HelperCapabilities
}

async function fetchHealth(port: number, timeoutMs = 900): Promise<HealthInfo | null> {
  const ctrl = new AbortController()
  const timer = window.setTimeout(() => ctrl.abort(), timeoutMs)
  try {
    const res = await fetch(`http://127.0.0.1:${port}/v1/health`, { cache: 'no-store', signal: ctrl.signal })
    if (!res.ok) return null
    const data = await res.json()
    if (!data || data.name !== HELPER_NAME) return null
    return {
      name: data.name,
      version: data.version || '',
      paired: !!data.paired,
      capabilities: data.capabilities
    }
  } catch {
    return null
  } finally {
    window.clearTimeout(timer)
  }
}

async function scanHelper(): Promise<{ port: number; info: HealthInfo } | null> {
  const saved = loadLocalToken()?.port
  const ports = saved ? [saved, ...HELPER_PORTS.filter(p => p !== saved)] : HELPER_PORTS
  const results = await Promise.all(ports.map(async port => ({ port, info: await fetchHealth(port) })))
  return results.find(r => r.info) as { port: number; info: HealthInfo } | null || null
}

class HelperHttpError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

async function parseError(res: Response): Promise<string> {
  try {
    const text = await res.text()
    try {
      const j = JSON.parse(text)
      if (j && j.error) return String(j.error)
    } catch { /* not json */ }
    return text || `HTTP ${res.status}`
  } catch {
    return `HTTP ${res.status}`
  }
}

async function signedFetch(
  port: number,
  method: string,
  pathWithQuery: string,
  body?: BodyInit | null,
  extraHeaders?: Record<string, string>,
  timeoutMs = 0
): Promise<Response> {
  const tok = loadLocalToken()
  if (!tok || tok.port !== port) throw new HelperHttpError('本机助手尚未配对或端口已变化，请重新连接', 401)
  let hash = 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'
  if (body != null) {
    if (body instanceof Blob) hash = await sha256HexBytes(new Uint8Array(await body.arrayBuffer()))
    else if (body instanceof ArrayBuffer) hash = await sha256HexBytes(new Uint8Array(body))
    else if (ArrayBuffer.isView(body)) hash = await sha256HexBytes(new Uint8Array(body.buffer, body.byteOffset, body.byteLength))
    else if (typeof body === 'string') hash = await sha256HexBytes(new TextEncoder().encode(body))
    else throw new Error('不支持的本机助手请求体类型')
  }
  const ts = String(Date.now())
  const nonce = randomHex(16)
  const payload = `${method.toUpperCase()}\n${pathWithQuery}\n${ts}\n${nonce}\n${hash}`
  const signature = await hmacHex(tok.secret, payload)
  const headers: Record<string, string> = {
    'X-CP-Token': tok.tokenId,
    'X-CP-Timestamp': ts,
    'X-CP-Nonce': nonce,
    'X-CP-Signature': signature,
    ...(extraHeaders || {})
  }
  const ctrl = new AbortController()
  const timer = timeoutMs > 0 ? window.setTimeout(() => ctrl.abort(), timeoutMs) : null
  try {
    const res = await fetch(`http://127.0.0.1:${port}${pathWithQuery}`, {
      method,
      headers,
      body: body ?? undefined,
      cache: 'no-store',
      signal: ctrl.signal
    })
    if (res.status === 401) {
      clearLocalToken()
      throw new HelperHttpError((await parseError(res)) || '本机助手认证失败，请重新连接', 401)
    }
    return res
  } finally {
    if (timer != null) window.clearTimeout(timer)
  }
}

/** 查询 Chrome/Edge 145+ 的本地回环访问权限；旧浏览器/不支持时返回 unsupported。
 * 注意：绝不能查询旧组合名 'local-network-access'（旧版 Chrome 会崩溃），只查细粒度名。 */
export async function queryLoopbackPermission(): Promise<LoopbackPermissionState> {
  try {
    const perms = (navigator as any).permissions
    if (!perms || typeof perms.query !== 'function') return 'unsupported'
    const st = await perms.query({ name: 'loopback-network' })
    if (st && (st.state === 'granted' || st.state === 'denied' || st.state === 'prompt')) return st.state
    return 'unsupported'
  } catch {
    return 'unsupported'
  }
}

export async function getLocalComputeStatus(): Promise<LocalComputeStatus> {
  const found = await scanHelper()
  const permission = await queryLoopbackPermission()
  if (!found) {
    let reason = '未检测到本机渲染助手'
    if (permission === 'denied') reason = '浏览器已阻止 CloudPan 访问本机应用与服务'
    else if (permission === 'prompt') reason = '需要先允许浏览器访问本机应用与服务'
    return { installed: false, paired: false, reason, permission }
  }
  const tok = loadLocalToken()
  if (tok && tok.port === found.port) {
    try {
      const res = await signedFetch(found.port, 'GET', '/api/status', null, undefined, 3000)
      if (!res.ok) throw new HelperHttpError(await parseError(res), res.status)
      const st = await res.json()
      const next: LocalHelperToken = {
        ...tok,
        helperName: st.helperName || tok.helperName,
        helperVersion: st.helperVersion || tok.helperVersion,
        capabilities: st.capabilities || tok.capabilities
      }
      saveLocalToken(next)
      return {
        installed: true,
        paired: true,
        port: found.port,
        helperName: next.helperName,
        helperVersion: next.helperVersion,
        capabilities: next.capabilities,
        permission
      }
    } catch (e: any) {
      if (e?.status === 401) {
        return {
          installed: true,
          paired: false,
          port: found.port,
          helperName: found.info.name,
          helperVersion: found.info.version,
          reason: '本机助手配对已失效，请重新配对',
          permission
        }
      }
      return {
        installed: true,
        paired: false,
        port: found.port,
        helperName: found.info.name,
        helperVersion: found.info.version,
        reason: e?.message || '无法连接本机助手',
        permission
      }
    }
  }
  return {
    installed: true,
    paired: false,
    port: found.port,
    helperName: found.info.name,
    helperVersion: found.info.version,
    capabilities: found.info.capabilities,
    reason: '本机助手尚未与当前 CloudPan 站点配对',
    permission
  }
}

async function pairStart(port: number): Promise<{ pairId: string; expiresIn: number }> {
  const res = await fetch(`http://127.0.0.1:${port}/v1/pair/start`, { method: 'POST', cache: 'no-store' })
  if (!res.ok) throw new HelperHttpError(await parseError(res), res.status)
  return await res.json()
}

async function pairConfirm(port: number, pairId: string, code: string, label = 'CloudPan Web'): Promise<LocalComputeStatus> {
  const res = await fetch(`http://127.0.0.1:${port}/v1/pair/confirm`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ pairId, code, label }),
    cache: 'no-store'
  })
  if (!res.ok) throw new HelperHttpError(await parseError(res), res.status)
  const data = await res.json()
  if (!data?.tokenId || !data?.secret) throw new Error('本机助手返回的配对凭证不完整')
  const tok: LocalHelperToken = {
    port,
    origin: location.origin,
    tokenId: data.tokenId,
    secret: data.secret,
    helperName: data.helperName || HELPER_NAME,
    helperVersion: data.helperVersion || '',
    capabilities: data.capabilities,
    pairedAt: Date.now()
  }
  saveLocalToken(tok)
  return {
    installed: true,
    paired: true,
    port,
    helperName: tok.helperName,
    helperVersion: tok.helperVersion,
    capabilities: tok.capabilities
  }
}

export async function unpairLocalHelper(): Promise<void> {
  const tok = loadLocalToken()
  if (!tok) return
  try {
    const res = await signedFetch(tok.port, 'DELETE', '/api/token', null, undefined, 3000)
    if (!res.ok && res.status !== 401) throw new HelperHttpError(await parseError(res), res.status)
  } catch (e: any) {
    if (e?.status !== 401) throw e
  } finally {
    clearLocalToken()
  }
}

// ---------- 全局“连接本机渲染助手”弹窗状态 ----------
export interface LocalComputeDialogState {
  open: boolean
  reason: string
  loading: boolean
  status: LocalComputeStatus | null
  pairId: string
  pairExpiresAt: number
  pairing: boolean
  error: string
  success: boolean
  purging: boolean
}
export const lcDialog = ref<LocalComputeDialogState | null>(null)
let dialogResolve: ((s: LocalComputeStatus | null) => void) | null = null

export async function refreshLocalDialog(): Promise<void> {
  const d = lcDialog.value
  if (!d) return
  d.loading = true; d.error = ''
  try {
    const st = await getLocalComputeStatus()
    if (!lcDialog.value) return
    lcDialog.value.status = st
    lcDialog.value.success = !!st.paired
    if (st.installed && !st.paired && st.port && !lcDialog.value.pairId) {
      await startLocalDialogPairing()
    }
  } finally {
    if (lcDialog.value) lcDialog.value.loading = false
  }
}

export async function startLocalDialogPairing(): Promise<void> {
  const d = lcDialog.value
  if (!d || !d.status?.installed || !d.status.port) return
  d.error = ''
  try {
    const r = await pairStart(d.status.port)
    if (!lcDialog.value) return
    lcDialog.value.pairId = r.pairId
    lcDialog.value.pairExpiresAt = Date.now() + Number(r.expiresIn || 120) * 1000
  } catch (e: any) {
    if (lcDialog.value) lcDialog.value.error = e?.message || '发起配对失败，请确认本机助手正在运行'
  }
}

export async function confirmLocalDialogPairing(code: string): Promise<boolean> {
  const d = lcDialog.value
  if (!d || !d.status?.port) return false
  if (!/^\d{6}$/.test(code.trim())) {
    d.error = '请输入助手控制台显示的 6 位数字配对码'
    return false
  }
  d.pairing = true; d.error = ''
  try {
    const st = await pairConfirm(d.status.port, d.pairId, code.trim())
    if (!lcDialog.value) return true
    lcDialog.value.status = st
    lcDialog.value.success = true
    lcDialog.value.pairId = ''
    return true
  } catch (e: any) {
    if (lcDialog.value) lcDialog.value.error = e?.message || '配对失败，请重新尝试'
    return false
  } finally {
    if (lcDialog.value) lcDialog.value.pairing = false
  }
}

export function closeLocalDialog(accept = true): void {
  const d = lcDialog.value
  const resolve = dialogResolve
  const result = accept ? (d?.status || null) : null
  dialogResolve = null
  lcDialog.value = null
  resolve?.(result)
}

export function connectLocalCompute(reason = ''): Promise<LocalComputeStatus | null> {
  if (lcDialog.value?.open) return new Promise(resolve => {
    const prev = dialogResolve
    dialogResolve = (st) => { prev?.(st); resolve(st) }
  })
  return new Promise(resolve => {
    dialogResolve = resolve
    lcDialog.value = {
      open: true,
      reason,
      loading: true,
      status: null,
      pairId: '',
      pairExpiresAt: 0,
      pairing: false,
      error: '',
      success: false,
      purging: false
    }
    void refreshLocalDialog()
  })
}

// ---------- 任务执行 ----------
function asBlob(v: Blob | ArrayBuffer | Uint8Array, fallbackType: string): Blob {
  if (v instanceof Blob) return v.type ? v : new Blob([v], { type: fallbackType })
  if (v instanceof ArrayBuffer) return new Blob([v], { type: fallbackType })
  if (ArrayBuffer.isView(v)) {
    const copy = new Uint8Array(v.byteLength)
    copy.set(new Uint8Array(v.buffer, v.byteOffset, v.byteLength))
    return new Blob([copy], { type: fallbackType })
  }
  throw new Error('本机渲染输入数据类型无效')
}

function sanitizeOptions(o: LocalJobOptions): LocalJobOptions {
  // 白名单转发，绝不把任意字段传给本机助手
  const out: LocalJobOptions = { target: String(o.target || '') }
  if (o.videoCopy != null) out.videoCopy = !!o.videoCopy
  if (o.preferHardware != null) out.preferHardware = !!o.preferHardware
  if (o.mute != null) out.mute = !!o.mute
  for (const k of ['width', 'height', 'fps', 'bitrate', 'audioBitrate', 'duration'] as const) {
    if (o[k] != null && Number.isFinite(Number(o[k]))) out[k] = Number(o[k])
  }
  return out
}

const sleep = (ms: number) => new Promise(resolve => setTimeout(resolve, ms))

/** 导出开始前预创建本机助手任务，使浏览器逐帧合成母版期间助手控制台就能看到进行中任务。
 * 旧版助手（不支持 preparedJobs）返回 supported:false，调用方继续沿用原流程即可。 */
export async function prepareLocalJob(
  requestId: string,
  profile: 'video' | 'audio',
  options: LocalJobOptions
): Promise<PreparedLocalJob> {
  const status = await getLocalComputeStatus()
  if (!status.installed || !status.paired || !status.port) {
    return { supported: false, requestId, reason: status.reason || '本机渲染助手未安装或尚未配对' }
  }
  if (!status.capabilities?.preparedJobs) return { supported: false, requestId }
  const body = JSON.stringify({ profile, options: sanitizeOptions(options) })
  const res = await signedFetch(status.port, 'POST', '/api/jobs/prepare', body, { 'Content-Type': 'application/json' }, 15000)
  if (res.status === 404 || res.status === 405) return { supported: false, requestId }
  if (!res.ok) return { supported: true, requestId, port: status.port, error: await parseError(res) }
  const created = await res.json()
  const jobId = String(created?.jobId || '')
  if (!jobId) return { supported: true, requestId, port: status.port, error: '本机助手未返回任务编号' }
  activeJobs.set(requestId, { port: status.port, jobId, cancelled: false })
  return { supported: true, requestId, jobId, port: status.port }
}

/** 上报浏览器侧准备阶段（例如逐帧合成母版）的进度，失败静默忽略，不影响导出主流程。 */
export async function updateLocalJobStage(requestId: string, stage: string, progress: number): Promise<boolean> {
  const entry = activeJobs.get(requestId)
  if (!entry || entry.cancelled) return false
  const body = JSON.stringify({
    stage: String(stage || '').slice(0, 160),
    progress: Math.max(0, Math.min(99, Math.round(Number(progress) || 0)))
  })
  try {
    const res = await signedFetch(entry.port, 'POST', `/api/jobs/${encodeURIComponent(entry.jobId)}/stage`, body, { 'Content-Type': 'application/json' }, 3000)
    return res.ok
  } catch {
    return false
  }
}

export async function runLocalJob(req: LocalJobRequest, onProgress?: (p: LocalJobProgress) => void): Promise<LocalJobResult> {
  const requestId = req.requestId || `lc-${randomHex(6)}`
  const baseReport = (p: Omit<LocalJobProgress, 'requestId'>) => {
    try { onProgress?.({ requestId, ...p }) } catch { /* 忽略回调异常 */ }
  }
  let entry = activeJobs.get(requestId)
  let port = entry?.port || 0
  let jobId = entry?.jobId || ''
  const reusePrepared = !!(entry && req.preparedJobId && entry.jobId === req.preparedJobId)
  if (!reusePrepared) {
    // 没有可用的预创建任务时（旧助手或页面刷新），保留原有新建任务路径
    entry = undefined
    const status = await getLocalComputeStatus()
    if (!status.installed || !status.paired || !status.port) {
      throw new Error(status.reason || '本机渲染助手未安装或尚未配对')
    }
    port = status.port
  }
  if (entry?.cancelled) throw new Error('已取消本机渲染')
  const main = asBlob(req.main, 'application/octet-stream')
  const audio = req.audio ? asBlob(req.audio, 'audio/wav') : null
  if (main.size === 0) throw new Error('本机渲染输入视频为空')
  baseReport({ phase: 'preparing', progress: 0 })
  let chunkSize = 4 * 1024 * 1024
  if (reusePrepared && entry) {
    const attachBody = JSON.stringify({ mainSize: main.size, audioSize: audio ? audio.size : 0 })
    const ar = await signedFetch(port, 'POST', `/api/jobs/${encodeURIComponent(jobId)}/attach`, attachBody, { 'Content-Type': 'application/json' }, 30000)
    if (!ar.ok) {
      if (ar.status === 404) {
        // 任务在浏览器合成期间已丢失（例如助手重启），改走普通新建任务
        activeJobs.delete(requestId)
        entry = undefined
        const status = await getLocalComputeStatus()
        if (!status.installed || !status.paired || !status.port) throw new Error(status.reason || '本机渲染助手未安装或尚未配对')
        port = status.port
      } else {
        const msg = await parseError(ar)
        activeJobs.delete(requestId)
        try { await signedFetch(port, 'DELETE', `/api/jobs/${encodeURIComponent(jobId)}`, null, undefined, 4000) } catch { /* ignore */ }
        throw new Error(msg)
      }
    } else {
      const attached = await ar.json().catch(() => ({}))
      chunkSize = Math.max(64 * 1024, Number(attached.chunkSize) || 4 * 1024 * 1024)
    }
  }
  if (!entry) {
    const createBody = JSON.stringify({
      profile: req.profile,
      options: sanitizeOptions(req.options),
      mainSize: main.size,
      audioSize: audio ? audio.size : 0
    })
    const cr = await signedFetch(port, 'POST', '/api/jobs', createBody, { 'Content-Type': 'application/json' }, 30000)
    if (!cr.ok) throw new Error(await parseError(cr))
    const created = await cr.json()
    jobId = created.jobId
    if (!jobId) throw new Error('本机助手未返回任务编号')
    entry = { port, jobId, cancelled: false }
    activeJobs.set(requestId, entry)
    chunkSize = Math.max(64 * 1024, Number(created.chunkSize) || 4 * 1024 * 1024)
  }
  const activeEntry = entry
  const uploadOne = async (blob: Blob, isAudio: boolean, basePct: number, spanPct: number) => {
    const totalChunks = Math.max(1, Math.ceil(blob.size / chunkSize))
    for (let i = 0; i < totalChunks; i++) {
      if (activeEntry.cancelled) throw new Error('已取消本机渲染')
      const part = blob.slice(i * chunkSize, Math.min(blob.size, (i + 1) * chunkSize))
      const path = isAudio
        ? `/api/jobs/${encodeURIComponent(jobId)}/upload/audio/${i}`
        : `/api/jobs/${encodeURIComponent(jobId)}/upload/${i}`
      const res = await signedFetch(port, 'POST', path, part, { 'Content-Type': 'application/octet-stream' }, 120000)
      if (!res.ok) throw new Error(await parseError(res))
      baseReport({ jobId, phase: 'uploading', progress: Math.round(basePct + spanPct * ((i + 1) / totalChunks)) })
    }
    return totalChunks
  }
  try {
    const mainFraction = audio ? 0.6 : 1
    const mainChunks = await uploadOne(main, false, 0, Math.round(18 * mainFraction))
    let audioChunks = 0
    if (audio) audioChunks = await uploadOne(audio, true, Math.round(18 * mainFraction), 18 - Math.round(18 * mainFraction))
    const finishBody = JSON.stringify({ chunks: mainChunks, size: main.size, audioChunks, audioSize: audio ? audio.size : 0 })
    const fr = await signedFetch(port, 'POST', `/api/jobs/${encodeURIComponent(jobId)}/finish`, finishBody, { 'Content-Type': 'application/json' }, 30000)
    if (!fr.ok) throw new Error(await parseError(fr))
    const deadline = Date.now() + 6 * 60 * 60 * 1000
    for (;;) {
      if (activeEntry.cancelled) throw new Error('已取消本机渲染')
      if (Date.now() > deadline) throw new Error('本机渲染超时')
      const sr = await signedFetch(port, 'GET', `/api/jobs/${encodeURIComponent(jobId)}`, null, undefined, 15000)
      if (sr.status === 404) throw new Error('本机渲染任务已失效，请重新导出')
      if (!sr.ok) throw new Error(await parseError(sr))
      const st = await sr.json()
      const phase = (st.state === 'running' || st.state === 'queued') ? st.state : 'running'
      baseReport({ jobId, phase, state: st.state, progress: 20 + Math.round((Number(st.progress) || 0) * 0.75), renderer: st.renderer || '' })
      if (st.state === 'done') break
      if (st.state === 'error') throw new Error(st.error || '本机渲染失败')
      if (st.state === 'cancelled') throw new Error('已取消本机渲染')
      await sleep(220)
    }
    baseReport({ jobId, phase: 'running', state: 'done', progress: 96 })
    const dr = await signedFetch(port, 'GET', `/api/jobs/${encodeURIComponent(jobId)}/file`, null, undefined, 10 * 60 * 1000)
    if (!dr.ok) throw new Error(await parseError(dr))
    const blob = await dr.blob()
    if (blob.size === 0) throw new Error('本机助手返回了空文件')
    const sr = await signedFetch(port, 'GET', `/api/jobs/${encodeURIComponent(jobId)}`, null, undefined, 5000)
    const st = sr.ok ? await sr.json() : {}
    const result: LocalJobResult = {
      ok: true,
      blob,
      mime: st.mime || blob.type || 'application/octet-stream',
      renderer: st.renderer || '本机渲染助手',
      jobId
    }
    baseReport({ jobId, phase: 'done', state: 'done', progress: 100, renderer: result.renderer })
    return result
  } catch (e: any) {
    if (activeEntry.cancelled) baseReport({ jobId, phase: 'cancelled', error: '已取消本机渲染' })
    else baseReport({ jobId, phase: 'error', error: e?.message || String(e) })
    throw e
  } finally {
    activeJobs.delete(requestId)
    // 任务结束（成功/失败/取消）立即请助手清理临时文件和分片；0.1.3+ 会保留“最近任务”记录，旧版会直接删除任务。
    try {
      await signedFetch(port, 'DELETE', `/api/jobs/${encodeURIComponent(jobId)}`, null, undefined, 4000)
    } catch { /* 忽略清理失败，助手会在 15 分钟后自动回收 */ }
  }
}

export async function cancelLocalJob(requestId: string): Promise<boolean> {
  const entry = activeJobs.get(requestId)
  if (!entry || entry.cancelled) return false
  entry.cancelled = true
  try {
    const res = await signedFetch(entry.port, 'DELETE', `/api/jobs/${encodeURIComponent(entry.jobId)}`, null, undefined, 5000)
    return res.ok || res.status === 404
  } catch {
    return false
  }
}