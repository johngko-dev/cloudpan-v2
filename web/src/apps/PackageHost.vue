<template>
  <div class="pkg-host" @pointerenter="onHostPointerEnter">
    <iframe
      v-if="frameSrc"
      ref="frameEl"
      class="pkg-frame"
      :src="frameSrc"
      :title="manifest?.name || appId"
      :sandbox="frameSandbox"
      allow="fullscreen; clipboard-write; clipboard-read"
      @load="onFrameLoad"
    />
    <div v-else-if="error" class="pkg-state">
      <div class="pkg-state-ico">!</div>
      <div class="pkg-state-title">「{{ appId }}」暂时无法启动</div>
      <div class="pkg-state-desc">{{ error }}</div>
      <button class="btn primary" @click="init">重试</button>
    </div>
    <div v-else class="pkg-state">
      <div class="pkg-spinner"></div>
      <div class="pkg-state-desc">正在为应用创建隔离会话…</div>
    </div>
    <!-- 未保存关闭保护：插件通过 ui.setDirty 上报脏状态后，关闭窗口先在此确认 -->
    <div v-if="pendingClose" class="pkg-close-mask" data-testid="pkg-close-mask" @click.self="cancelPendingClose">
      <div class="pkg-close-dialog" role="dialog" aria-modal="true" :aria-label="closeDialogTitle">
        <template v-if="savingClose">
          <div class="pkg-close-title">正在保存更改…</div>
          <div class="pkg-close-desc">请稍候，保存完成后窗口将自动关闭。</div>
        </template>
        <template v-else>
          <div class="pkg-close-title">{{ closeDialogTitle }}</div>
          <div class="pkg-close-desc">如果不保存，你的更改将会丢失。</div>
          <div class="pkg-close-actions">
            <button class="pkg-close-btn" data-testid="pkg-close-cancel" @click="cancelPendingClose">取消</button>
            <button class="pkg-close-btn danger" data-testid="pkg-close-discard" @click="discardPendingClose">不保存</button>
            <button class="pkg-close-btn primary" data-testid="pkg-close-save" @click="saveAndClose">保存并关闭</button>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { isMobileLayout } from '../utils/mobile'
// 商店应用隔离运行容器：
// 1) 向宿主申请 cpa_ 短时会话，绝不把登录 JWT 交给应用；
// 2) iframe 启用 sandbox 且不含 allow-same-origin → opaque origin，无法读取宿主 DOM/Cookie/存储；
// 3) 文件、偏好、通知与窗口控制全部经 MessageChannel RPC，由宿主按会话权限白名单执行。
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { appStoreApi, fsApi, settingsApi, type PackageManifest, type Policy } from '../api/modules'
import { get, getToken } from '../api/http'
import { requestFilePick, saveBlob } from '../webapp/bridge'
import { getLocalComputeStatus, connectLocalCompute, prepareLocalJob, updateLocalJobStage, runLocalJob, cancelLocalJob } from '../webapp/localCompute'
import { useWindows } from '../stores/windows'
import { useToast } from '../stores/dialog'
import { useAppState } from '../stores/appstate'
import { appDef } from '../stores/apps'
import { rpcListFonts, rpcReadFont } from '../fonts/fontLibrary'

const props = defineProps<{ winId: number; props: any; appId: string }>()
const windows = useWindows()
const toast = useToast()
const appstate = useAppState()

const manifest = ref<PackageManifest | null>(null)
const sid = ref('')
const error = ref('')
const frameEl = ref<HTMLIFrameElement | null>(null)
let channel: MessageChannel | null = null
let loadSeq = 0

const primary = computed(() => {
  const f = props.props || null
  return f && f.policyId && f.path ? f : null
})
const pendingClose = computed(() => windows.pendingCloseId === props.winId)
const closeDialogTitle = computed(() => `要保存对「${manifest.value?.name || props.props?.appTitle || props.appId}」的更改吗？`)
// 应用是否已实现 ui.setDirty 协议（老插件从未上报脏状态，不会触发拦截；如需确认则退回普通关闭）
const dirtySupported = ref(false)
const savingClose = ref(false)
let saveCloseTimer: number | null = null

function clearSaveCloseTimer() {
  if (saveCloseTimer != null) { window.clearTimeout(saveCloseTimer); saveCloseTimer = null }
}
function cancelPendingClose() {
  if (savingClose.value) return
  clearSaveCloseTimer()
  windows.cancelClose()
}
function discardPendingClose() {
  clearSaveCloseTimer()
  savingClose.value = false
  windows.close(props.winId, true)
}
function finishSaveAndClose() {
  clearSaveCloseTimer()
  savingClose.value = false
  windows.close(props.winId, true)
}
function saveAndClose() {
  if (!dirtySupported.value) { discardPendingClose(); return }
  savingClose.value = true
  clearSaveCloseTimer()
  // 通知插件保存当前文档：插件成功后调用 ui.setDirty(false)，宿主据此关闭窗口；
  // 失败或超时（20s）保持窗口打开，用户可重试或取消。
  emitEvent('cp:save-before-close', { timeoutMs: 20000 })
  saveCloseTimer = window.setTimeout(() => {
    saveCloseTimer = null
    if (windows.pendingCloseId !== props.winId) return
    savingClose.value = false
    toast.show('保存超时，窗口已保持打开，请手动保存后再关闭', 'error')
  }, 20000)
}
function extOfName(name: string) {
  const m = /\.([^./\\]+)$/.exec(name)
  return m ? m[1].toLowerCase() : ''
}
// ONLYOFFICE 编辑器在 sandbox(opaque-origin) 中会以 Origin: null 发子资源 XHR，
// 被 DS 的 CORS 策略拦截（模板/语言包/cursors 全部 404），导致 DocsAPI 无法启动。
// 官方签名的特权 Office 插件使用同源窗口（仍只拿 cpa_ 短会话），其余插件维持严格沙箱。
const frameSandbox = computed(() => {
  if (manifest.value?.privileged && manifest.value?.id === 'officeeditor') return undefined
  return 'allow-scripts allow-forms allow-modals allow-popups allow-downloads allow-pointer-lock'
})
const safeRaw = (pid: number, path: string) => `/api/fs/raw?policyId=${pid}&path=${encodeURIComponent(path)}&t=${encodeURIComponent(sid.value)}`

function encodeBoot(obj: any) {
  const bytes = new TextEncoder().encode(JSON.stringify(obj || {}))
  let bin = ''
  bytes.forEach(b => { bin += String.fromCharCode(b) })
  return btoa(bin)
}

const frameSrc = computed(() => {
  if (!sid.value || !manifest.value) return ''
  const entry = ((isMobileLayout() && manifest.value.mobileEntry) || manifest.value.entry || 'index.html').replace(/^\/+/, '')
  const p = new URLSearchParams()
  p.set('winId', String(props.winId))
  const f = primary.value
  const boot: any = {}
  if (f) {
    boot.policyId = f.policyId
    boot.path = f.path
    boot.name = f.name || ''
    boot.ext = (f.ext || '').toLowerCase()
  }
  p.set('boot', encodeBoot(boot))
  if (f) {
    p.set('action', 'open'); p.set('pid', String(f.policyId)); p.set('path', f.path)
    p.set('name', f.name || ''); p.set('ext', (f.ext || '').toLowerCase())
    p.set('url', safeRaw(f.policyId, f.path))
  }
  return `/api/appstore/content/${encodeURIComponent(sid.value)}/${entry}?${p.toString()}`
})

let pickQueue: any[] = []
function emitEvent(name: string, data: any) {
  channel?.port1.postMessage({ type: 'cp:event', name, data })
}

async function handleRpc(method: string, params: any): Promise<any> {
  const m = manifest.value
  const allowed = new Set(m?.permissions || [])
  switch (method) {
    case 'file.pick': {
      if (!allowed.has('fs.pick') && !allowed.has('fs.read')) throw new Error('应用无文件选择权限')
      const r = await requestFilePick({ title: params.title || '选择文件', filter: params.filter || null, folder: !!params.folder, initial: {} })
      if (!r) return null
      const out: any = { policyId: r.policyId, path: r.path, name: r.name, ext: r.ext, size: r.size }
      out.url = params.folder ? '' : safeRaw(r.policyId, r.path)
      return out
    }
    case 'file.list': {
      if (!allowed.has('fs.read') && !allowed.has('fs.pick')) throw new Error('应用无文件浏览权限')
      const policyId = Number(params.policyId || 0)
      const dirPath = String(params.path || '')
      if (!policyId) throw new Error('缺少云盘')
      const r = await fsApi.list(policyId, dirPath)
      const list = (r.items || []).map((it: any) => {
        const itemPath = String(it.path || it.name || '').replace(/^\/+/, '')
        const url = it.isDir ? '' : safeRaw(policyId, itemPath)
        return {
          name: it.name, path: itemPath, isDir: !!it.isDir, size: it.size || 0,
          ext: it.ext || '', modTime: it.modTime || 0,
          url, thumb: url ? url + '&thumb=1' : '', cover: url ? url + '&cover=1' : ''
        }
      })
      return { policyId, path: r.path || dirPath, items: list }
    }
    case 'file.saveAs': {
      if (!allowed.has('fs.write')) throw new Error('应用无文件写入权限')
      const r = await requestFilePick({ title: params.title || '保存文件', folder: true })
      if (!r) return false
      const blob = params.blob
      if (!blob || !(blob instanceof Blob) || blob.size === 0) return true
      const name = String(params.name || 'untitled').replace(/[\\/]/g, '_')
      const dir = (r.path || '').replace(/\/+$/, '')
      const fullPath = (dir ? dir + '/' : '') + name
      await saveBlob(r.policyId, fullPath, blob)
      toast.show(`已保存 ${name}`, 'success')
      // 返回保存目标元数据，插件据此更新文档路径、标题与最近文件；旧插件把对象当 truthy 仍兼容
      return { policyId: r.policyId, path: fullPath, name, ext: extOfName(name) }
    }
    case 'file.read': {
      if (!allowed.has('fs.read')) throw new Error('应用无文件读取权限')
      const policyId = Number(params.policyId || 0)
      const path = String(params.path || '')
      if (!policyId || !path) throw new Error('缺少文件路径')
      // 宿主侧读取再经结构化克隆把字节交给沙箱应用：opaque-origin iframe 直接 fetch
      // 同源 /api/fs/raw 会被 CORS 拦截（Origin: null），因此读取统一走受控 RPC。
      const t = getToken() || ''
      const res = await fetch(`/api/fs/raw?policyId=${policyId}&path=${encodeURIComponent(path)}&t=${encodeURIComponent(t)}`)
      if (!res.ok) throw new Error(`读取文件失败 (${res.status})`)
      return await res.arrayBuffer()
    }
    case 'file.save': {
      if (!allowed.has('fs.write')) throw new Error('应用无文件写入权限')
      const blob = params.blob
      if (!blob || !(blob instanceof Blob)) return false
      const target = typeof params.target === 'string' ? { path: params.target } : (params.target || {})
      const cur = params.file || {}
      let pid = Number(target.policyId) || Number(cur.policyId) || 0
      if (!pid) {
        const ps: Policy[] = await fsApi.policies()
        pid = ps[0]?.id || 0
      }
      if (!pid) throw new Error('没有可用云盘')
      const path = target.path || cur.path || ''
      await saveBlob(pid, path, blob)
      return true
    }
    case 'fonts.list': {
      // 内置离线字体清单：所有商店应用均可在沙箱内读取，不需要额外敏感权限
      return await rpcListFonts()
    }
    case 'fonts.read': {
      // 按字体 id / 旧 value 读取字体二进制；返回独立 ArrayBuffer，插件自行注册 FontFace
      return await rpcReadFont(String(params.id || params.value || ''))
    }
    case 'storage.get': {
      const key = `app.${props.appId}.${String(params.key || '')}`
      const got: any = await settingsApi.get([key])
      const raw = got && got[key]
      if (raw == null) return null
      try { return JSON.parse(raw) } catch { return raw }
    }
    case 'storage.set': {
      const key = `app.${props.appId}.${String(params.key || '')}`
      await settingsApi.set(key, JSON.stringify(params.val))
      return params.val
    }
    case 'ui.toast': {
      toast.show(String(params.text || ''), params.kind === 'error' ? 'error' : params.kind === 'success' ? 'success' : 'info')
      return true
    }
    case 'ui.close': {
      // 插件主动请求关闭同样经过脏状态拦截
      windows.close(props.winId)
      return true
    }
    case 'ui.title': {
      windows.setTitle(props.winId, String(params.title || '应用'))
      return true
    }
    case 'ui.setTitle': {
      windows.setTitle(props.winId, String(params.title || '应用'))
      return true
    }
    case 'ui.setDirty': {
      const dirty = !!(params && (params.dirty ?? params.value))
      dirtySupported.value = true
      windows.setDirty(props.winId, dirty)
      // “保存并关闭”流程中，插件保存成功后上报干净状态 → 关闭窗口
      if (savingClose.value && !dirty) finishSaveAndClose()
      return true
    }
    case 'ui.open': {
      const id = String(params.appId || '')
      const def = appDef(id)
      if (!def || !appstate.isAvailable(def.feature || '')) throw new Error('应用未安装或当前账号不可用')
      await windows.open(id, params.props || null)
      return true
    }
    case 'weather.locate': {
      if (!allowed.has('weather.read')) throw new Error('应用无天气定位权限')
      return await get('/weather/locate')
    }
    case 'localCompute.status': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      return await getLocalComputeStatus()
    }
    case 'localCompute.connect': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      return await connectLocalCompute(String(params.reason || ''))
    }
    case 'localCompute.prepareJob': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      const profile = params.profile === 'audio' ? 'audio' : 'video'
      return await prepareLocalJob(String(params.requestId || ''), profile, params.options || {})
    }
    case 'localCompute.updateJob': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      return await updateLocalJobStage(String(params.requestId || ''), String(params.stage || ''), Number(params.progress || 0))
    }
    case 'localCompute.runJob': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      return await runLocalJob(params, (p) => emitEvent('localCompute.progress', p))
    }
    case 'localCompute.cancelJob': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      return await cancelLocalJob(String(params.requestId || ''))
    }
    case 'localCompute.disconnect': {
      if (!allowed.has('localCompute')) throw new Error('应用无本机渲染权限')
      const { unpairLocalHelper } = await import('../webapp/localCompute')
      await unpairLocalHelper()
      return true
    }
    default:
      throw new Error('宿主未授权该操作：' + method)
  }
}

function onChannelMessage(ev: MessageEvent) {
  const d = ev.data || {}
  if (d.type === 'cp:ready') return
  if (d.type === 'cp:rpc') {
    const id = d.id
    Promise.resolve().then(() => handleRpc(d.method, d.params || {})).then(result => {
      channel?.port1.postMessage({ type: 'cp:rpc', id, ok: true, result })
    }).catch(e => {
      channel?.port1.postMessage({ type: 'cp:rpc', id, ok: false, error: e?.message || String(e) })
    })
  }
}

function postOpenFiles() {
  // picasa 灯箱同类翻页：使用安全的 cpa_ 资源 URL，旧 addOpenFiles 通道在包内经 SDK 转事件
  const list = Array.isArray(props.props?.list) ? props.props.list : []
  if (props.appId !== 'picasa' || !list.length || !sid.value || !frameEl.value?.contentWindow) return
  const items = list.filter((x: any) => x && x.policyId && x.path).map((x: any) => ({
    policyId: x.policyId, path: x.path, name: x.name, ext: (x.ext || '').toLowerCase(), url: safeRaw(x.policyId, x.path)
  }))
  if (!items.length) return
  const cur = primary.value
  const curItem = cur ? items.find((x: any) => x.path === cur.path) : null
  const expand = curItem ? items.map((x: any) => ({ ...x, default: x === curItem })) : items
  frameEl.value.contentWindow.postMessage({ action: 'addOpenFiles', files: [curItem ? { ...curItem, expandFiles: expand } : { expandFiles: expand }] }, '*')
  emitEvent('addOpenFiles', { files: expand })
}

let didReady = false
function isHostModalOpen() {
  return !!document.querySelector('.dialog-mask')
}
// 插件运行在独立 iframe 中，键盘事件不会冒泡到宿主窗口。打开插件、切回窗口或鼠标移入
// 插件视界时主动把键盘焦点交给 iframe，让应用快捷键与输入框无需再点一下即可使用。
function focusFrame() {
  if (!frameEl.value || !sid.value) return
  if (windows.activeId !== props.winId) return
  const w = windows.wins.find(x => x.id === props.winId)
  if (!w || w.minimized || w.minimizing) return
  if (isHostModalOpen()) return
  try { frameEl.value.focus({ preventScroll: true }) } catch { frameEl.value.focus() }
  try { frameEl.value.contentWindow?.focus() } catch { /* opaque-origin 沙箱不允许访问父级，但允许聚焦自身窗口 */ }
}
function onHostPointerEnter() {
  if (windows.activeId === props.winId) focusFrame()
}
function onFrameLoad() {
  if (!frameEl.value?.contentWindow) return
  if (!didReady) {
    didReady = true
    channel = new MessageChannel()
    channel.port1.onmessage = onChannelMessage
    channel.port1.start?.()
    frameEl.value.contentWindow.postMessage({ type: 'cp:init', appId: props.appId, winId: props.winId }, '*', [channel.port2])
    window.setTimeout(postOpenFiles, 120)
  }
  onHostPointerEnter()
  window.setTimeout(focusFrame, 60)
}

async function init() {
  const seq = ++loadSeq
  error.value = ''; manifest.value = null; sid.value = ''; didReady = false
  channel?.port1.close(); channel = null
  clearSaveCloseTimer(); savingClose.value = false; dirtySupported.value = false
  windows.setDirty(props.winId, false)
  if (windows.pendingCloseId === props.winId) windows.cancelClose()
  try {
    const s = await appStoreApi.createSession(props.appId)
    if (seq !== loadSeq) return
    manifest.value = s.manifest
    sid.value = s.sid
    if (!props.props?.appTitle) windows.setTitle(props.winId, s.manifest?.name || props.appId)
  } catch (e: any) {
    if (seq !== loadSeq) return
    const msg = e?.message || '无法创建应用会话'
    error.value = /403|无权|禁用|未安装|过期/.test(msg) ? msg : `请确认应用已安装且处于启用状态。${msg}`
  }
}

watch(() => props.appId, init)
watch(() => windows.activeId, (id) => {
  if (id !== props.winId) return
  nextTick(() => window.setTimeout(focusFrame, 0))
})
watch(
  () => {
    const w = windows.wins.find(x => x.id === props.winId)
    return w ? `${w.minimized}:${w.minimizing}` : ''
  },
  (state, prev) => {
    if (state === 'false:false' && prev && prev !== state) {
      nextTick(() => window.setTimeout(focusFrame, 0))
    }
  }
)
init().catch(() => {})
onBeforeUnmount(() => {
  loadSeq++
  clearSaveCloseTimer()
  if (windows.pendingCloseId === props.winId) windows.cancelClose()
  channel?.port1.close(); channel = null
})
</script>

<style scoped>
.pkg-host { display: flex; flex: 1; min-height: 0; background: #fff; position: relative; }
.pkg-frame { flex: 1; width: 100%; height: 100%; border: none; background: #fff; }
.pkg-state { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 10px; padding: 30px; color: var(--text-2); font-size: 13px; text-align: center; }
.pkg-state-ico { width: 42px; height: 42px; border-radius: 50%; background: #fee2e2; color: #b91c1c; display: grid; place-items: center; font-weight: 800; font-size: 22px; }
.pkg-state-title { font-size: 15px; font-weight: 600; color: var(--text-1); }
.pkg-state-desc { max-width: 420px; line-height: 1.6; }
.pkg-close-mask { position: absolute; inset: 0; z-index: 5; display: grid; place-items: center; padding: 20px; background: rgba(8, 12, 22, .46); backdrop-filter: blur(2px); }
.pkg-close-dialog { width: min(420px, 100%); box-sizing: border-box; padding: 22px 22px 18px; border-radius: 14px; background: #fff; color: var(--text-1); box-shadow: 0 22px 60px rgba(0, 0, 0, .28), 0 0 0 1px rgba(15, 23, 42, .06); }
.pkg-close-title { font-size: 15px; font-weight: 700; line-height: 1.5; margin-bottom: 8px; }
.pkg-close-desc { font-size: 13px; line-height: 1.65; color: var(--text-2); margin-bottom: 18px; }
.pkg-close-actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 8px; }
.pkg-close-btn { height: 34px; padding: 0 14px; border-radius: 8px; border: 1px solid var(--stroke-b, #d7deea); background: #fff; color: var(--text-1); font-size: 13px; font-weight: 600; cursor: pointer; }
.pkg-close-btn:hover { background: #f4f6fa; }
.pkg-close-btn.danger { color: #b91c1c; border-color: #fecaca; background: #fff7f7; }
.pkg-close-btn.danger:hover { background: #fee2e2; }
.pkg-close-btn.primary { color: #fff; border-color: #2563eb; background: #2563eb; }
.pkg-close-btn.primary:hover { background: #1d4ed8; }
.pkg-spinner { width: 28px; height: 28px; border: 3px solid var(--stroke-b); border-top-color: #2563eb; border-radius: 50%; animation: pkgspin .8s linear infinite; }
@keyframes pkgspin { to { transform: rotate(360deg); } }
</style>
