<template>
  <div class="mf-preview" role="dialog" aria-modal="true" :aria-label="cur.name">
    <header class="mp-top" :class="{ light }">
      <button class="mp-btn" title="返回" @click="$emit('close')">‹</button>
      <b>{{ cur.name }}</b>
      <button class="mp-btn more" title="更多" @click="menuOpen = true">•••</button>
    </header>

    <main class="mp-body" :class="{ light }">
      <!-- 图片：左右切换 + 双指缩放 + 双击放大 -->
      <template v-if="kind === 'image'">
        <div
          class="mp-image-wrap"
          @pointerdown="imgDown"
          @pointermove="imgMove"
          @pointerup="imgUp"
          @pointercancel="imgUp"
          @dblclick="toggleZoom"
        >
          <div v-if="!imgLoaded && !imgError" class="mp-center-card"><div class="big">🖼</div><p>正在加载图片…</p></div>
          <img
            v-if="!imgError"
            :key="cur.path"
            class="mp-image"
            :src="raw"
            :alt="cur.name"
            :style="{ transform: `translate(${tx}px, ${ty}px) scale(${scale})` }"
            draggable="false"
            @load="imgLoaded = true"
            @error="imgError = true"
          />
          <div v-if="imgError" class="mp-center-card">
            <div class="big">!</div><h3>图片加载失败</h3><p>文件可能已移动，或当前网络不可用。</p>
            <button class="btn" @click="retryImage">重新加载</button>
          </div>
        </div>
        <div v-if="gallery.length > 1" class="mp-counter">{{ current + 1 }} / {{ gallery.length }}</div>
      </template>

      <!-- 视频 -->
      <template v-else-if="kind === 'video'">
        <video ref="videoEl" class="mp-video" :src="raw" controls playsinline preload="metadata" @error="mediaError = true"></video>
        <div v-if="mediaError" class="mp-center-card" style="position:absolute">
          <div class="big">▶</div><h3>浏览器无法播放该视频</h3><p>可能是编码格式不受支持，可以下载后使用系统播放器打开。</p>
          <button class="btn" @click="downloadCur">下载视频</button>
        </div>
      </template>

      <!-- 音频 -->
      <template v-else-if="kind === 'audio'">
        <div class="mp-audio">
          <img v-if="coverOk" class="mp-audio-cover" :src="cover" alt="" @error="coverOk = false" />
          <div v-else class="mp-audio-cover">♪</div>
          <h3>{{ cur.name }}</h3>
          <audio ref="audioEl" :src="raw" controls preload="metadata" style="color-scheme: dark"></audio>
        </div>
      </template>

      <!-- 文本/代码/Markdown -->
      <template v-else-if="kind === 'text'">
        <div class="mp-doc" :class="{ mono: !isMarkdown }">
          <div class="mp-doc-head">
            <span>{{ textLoading ? '正在读取…' : editing ? '编辑文本' : `${formatBytes(cur.size)} · 只读预览` }}</span>
            <button v-if="!editing" :disabled="textLoading || !!textError" @click="startEdit">编辑</button>
            <template v-else>
              <button class="secondary" @click="cancelEdit">取消</button>
              <button :disabled="saving" @click="saveEdit">{{ saving ? '保存中…' : '保存' }}</button>
            </template>
          </div>
          <div v-if="textError" class="mf-error" style="margin:4px 0">{{ textError }} <button @click="loadText">重试</button></div>
          <div v-else-if="textLoading" class="mf-empty"><div class="mf-empty-ico">…</div>正在读取文件内容</div>
          <template v-else-if="editing">
            <textarea v-model="draft" spellcheck="false" autocapitalize="off"></textarea>
          </template>
          <template v-else>
            <div v-if="isMarkdown && renderedHtml" class="mp-md" v-html="renderedHtml"></div>
            <template v-else>{{ textContent }}</template>
          </template>
        </div>
      </template>

      <!-- PDF 内嵌，iOS 可新页面打开/下载 -->
      <template v-else-if="kind === 'pdf'">
        <iframe class="mp-pdf" :src="raw" title="PDF 预览"></iframe>
      </template>

      <!-- Office：跳转桌面同款全页 Office 编辑器，或降级下载 -->
      <template v-else-if="kind === 'office'">
        <div class="mp-center-card">
          <div class="big"><AppIcon name="office" :size="32" /></div>
          <h3>{{ cur.name }}</h3>
          <p>{{ formatBytes(cur.size) }} · Office 文档</p>
          <button v-if="session.site.officeConfigured" class="btn" @click="openOffice">在线打开</button>
          <p v-else style="margin-bottom:10px">当前站点未启用在线 Office，可下载后使用本机应用打开。</p>
          <button class="btn secondary" @click="downloadCur">下载到本地</button>
        </div>
      </template>

      <!-- 压缩包：按需列出内部条目 -->
      <template v-else-if="kind === 'archive'">
        <div class="mp-doc">
          <div class="mp-doc-head">
            <span>{{ archiveMeta ? `${archiveMeta.format} · ${archiveMeta.compress}` : '压缩包内容' }}</span>
            <button class="secondary" :disabled="archiveLoading" @click="loadArchive">{{ archiveLoading ? '读取中…' : '查看内容' }}</button>
          </div>
          <div v-if="archiveError" class="mf-error">{{ archiveError }}</div>
          <div v-else-if="archiveEntries.length" class="mp-archive-list">
            <div v-for="en in archiveEntries.slice(0, 500)" :key="en.name" class="mp-archive-row">
              <span>{{ en.isDir ? '📁' : '📄' }}</span>
              <b>{{ en.name }}</b>
              <em>{{ en.isDir ? '' : formatBytes(en.size) }}</em>
            </div>
            <div v-if="archiveEntries.length > 500" class="mp-archive-more">仅展示前 500 项，共 {{ archiveEntries.length }} 项</div>
          </div>
          <div v-else class="mf-empty">点击「查看内容」列出压缩包内文件；完整解压请下载后使用电脑端或系统工具处理。</div>
        </div>
      </template>

      <!-- 其他类型：信息卡 + 下载 / 用已安装移动插件打开 -->
      <template v-else>
        <div class="mp-center-card">
          <div class="big"><AppIcon :name="kindMeta(kind).icon" :size="32" /></div>
          <h3>{{ cur.name }}</h3>
          <p>{{ kindMeta(kind).label }} · {{ formatBytes(cur.size) }}<template v-if="cur.modTime"> · {{ formatTime(cur.modTime) }}</template></p>
          <button class="btn" @click="downloadCur">下载到本地</button>
          <button v-for="a in openWithApps" :key="a.appId" class="btn secondary" @click="openWith(a.appId)">用「{{ a.manifest.name || a.appId }}」打开</button>
          <p v-if="!openWithApps.length" style="margin:10px 0 0">没有已安装的移动应用声明支持此格式，下载后可用系统应用打开。</p>
        </div>
      </template>
    </main>

    <footer v-if="showBottom" class="mp-bottom" :class="{ light }">
      <button @click="$emit('share', cur)"><span class="mp-bottom-ico">↗</span>分享</button>
      <button @click="downloadCur"><span class="mp-bottom-ico">↓</span>下载</button>
      <button v-if="kind === 'pdf'" @click="openRaw"><span class="mp-bottom-ico">◉</span>浏览器打开</button>
      <button @click="menuOpen = true"><span class="mp-bottom-ico">•••</span>更多</button>
      <button @click="$emit('delete', cur)"><span class="mp-bottom-ico">⌫</span>删除</button>
    </footer>

    <div v-if="menuOpen" class="mp-sheet-wrap mf-mask" @click.self="menuOpen = false">
      <section class="mf-sheet">
        <div class="mf-sheet-handle"></div>
        <div class="mf-sheet-title">{{ cur.name }}</div>
        <div class="mf-sheet-sub">{{ kindMeta(kind).label }} · {{ formatBytes(cur.size) }}<template v-if="cur.modTime"> · {{ formatTime(cur.modTime) }}</template></div>
        <div class="mf-sheet-list">
          <button class="mf-sheet-item" @click="menuOpen = false; openRaw()"><span class="si-ico">↗</span><span class="si-txt">在浏览器中打开</span></button>
          <button class="mf-sheet-item" @click="menuOpen = false; downloadCur()"><span class="si-ico">↓</span><span class="si-txt">下载原文件</span></button>
          <button class="mf-sheet-item" @click="menuOpen = false; $emit('share', cur)"><span class="si-ico">⇧</span><span class="si-txt">分享链接</span></button>
          <button v-if="kind === 'text'" class="mf-sheet-item" @click="menuOpen = false; startEdit()"><span class="si-ico">✎</span><span class="si-txt">编辑文本</span></button>
          <button class="mf-sheet-item danger" @click="menuOpen = false; $emit('delete', cur)"><span class="si-ico">⌫</span><span class="si-txt">删除文件</span></button>
        </div>
        <button class="mf-sheet-btn secondary" @click="menuOpen = false">取消</button>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import AppIcon from '../../components/AppIcon.vue'
import { downloadUrl, fsApi, type FileItem } from '../../api/modules'
import { useSession } from '../../stores/session'
import { useAppState } from '../../stores/appstate'
import { useWindows } from '../../stores/windows'
import { kindMeta, kindOf, formatBytes, formatTime, extLower } from './fileKinds'

interface ArchiveEntry { name: string; size: number; mtime: number; isDir: boolean }

const props = defineProps<{ policyId: number; item: FileItem; siblings?: FileItem[]; policyName?: string }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'share', item: FileItem): void; (e: 'delete', item: FileItem): void }>()

const session = useSession()
const appstate = useAppState()
const windows = useWindows()

const gallery = computed<FileItem[]>(() => {
  if (kindOf(props.item) === 'image' && props.siblings?.length) {
    const list = props.siblings.filter(x => !x.isDir && kindOf(x) === 'image')
    if (list.length && !list.some(x => x.path === props.item.path)) return [props.item, ...list]
    return list.length ? list : [props.item]
  }
  return [props.item]
})
const current = ref(Math.max(0, gallery.value.findIndex(x => x.path === props.item.path)))
const cur = computed<FileItem>(() => gallery.value[current.value] || props.item)
const kind = computed(() => kindOf(cur.value))
const raw = computed(() => fsApi.rawUrl(props.policyId, cur.value.path))
const cover = computed(() => fsApi.coverUrl(props.policyId, cur.value.path))
const coverOk = ref(true)
const light = computed(() => ['text', 'office', 'archive', 'other'].includes(kind.value))
const showBottom = computed(() => !['video'].includes(kind.value))

const imgLoaded = ref(false)
const imgError = ref(false)
const mediaError = ref(false)
const scale = ref(1); const tx = ref(0); const ty = ref(0)
const pointers = new Map<number, { x: number; y: number }>()
let startScale = 1, startDist = 0, startTx = 0, startTy = 0, startX = 0, startY = 0, moved = false, lastTapAt = 0

const textContent = ref(''); const originalText = ref(''); const draft = ref(''); const editing = ref(false)
const textLoading = ref(false); const textError = ref(''); const saving = ref(false)
const isMarkdown = computed(() => ['md', 'markdown'].includes(extLower(cur.value.name, cur.value.ext)))
const renderedHtml = computed(() => editing.value ? '' : DOMPurify.sanitize(marked.parse(textContent.value || '', { async: false }) as string))

const archiveMeta = ref<{ format: string; compress: string } | null>(null)
const archiveEntries = ref<ArchiveEntry[]>([]); const archiveLoading = ref(false); const archiveError = ref('')
const menuOpen = ref(false)
const videoEl = ref<HTMLVideoElement | null>(null)
const audioEl = ref<HTMLAudioElement | null>(null)

const openWithApps = computed(() => {
  const ext = extLower(cur.value.name, cur.value.ext)
  return appstate.packages.filter(p => {
    if (!p.enabled || p.allowed === false) return false
    const m = p.manifest
    if (!(m.devices || []).includes('mobile')) return false
    return (m.fileHandlers || []).some(h => (h.ext || []).some(x => String(x).toLowerCase().replace(/^\./, '') === ext))
  })
})

function resetForCurrent() {
  imgLoaded.value = false; imgError.value = false; mediaError.value = false; coverOk.value = true
  scale.value = 1; tx.value = 0; ty.value = 0; editing.value = false; menuOpen.value = false
  archiveMeta.value = null; archiveEntries.value = []; archiveError.value = ''
  if (kind.value === 'text') void loadText()
}

watch(() => cur.value.path, resetForCurrent)
watch(() => kind.value, k => { if (k === 'text') void loadText() }, { immediate: true })

async function loadText() {
  if (kind.value !== 'text') return
  textLoading.value = true; textError.value = ''
  try {
    const r = await fsApi.readText(props.policyId, cur.value.path)
    textContent.value = r.content || ''; originalText.value = textContent.value
  } catch (e: any) { textError.value = e?.message || '读取文本失败' }
  finally { textLoading.value = false }
}
function startEdit() {
  if (textLoading.value || textError.value) return
  draft.value = textContent.value; editing.value = true; menuOpen.value = false
}
function cancelEdit() { editing.value = false; draft.value = textContent.value }
async function saveEdit() {
  saving.value = true
  try {
    await fsApi.writeText(props.policyId, cur.value.path, draft.value)
    textContent.value = draft.value; originalText.value = draft.value; editing.value = false
  } catch (e: any) { textError.value = e?.message || '保存失败' }
  finally { saving.value = false }
}

function retryImage() { imgError.value = false; imgLoaded.value = false; tx.value = 0; ty.value = 0; scale.value = 1 }
function toggleZoom() {
  if (scale.value > 1) { scale.value = 1; tx.value = 0; ty.value = 0 }
  else { scale.value = 2.3 }
}
function clamp(n: number, a: number, b: number) { return Math.max(a, Math.min(b, n)) }
function imgDown(e: PointerEvent) {
  if (kind.value !== 'image') return
  const el = e.currentTarget as HTMLElement
  try { el.setPointerCapture(e.pointerId) } catch { /* ignore */ }
  pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
  if (pointers.size === 1) {
    startX = e.clientX; startY = e.clientY; startTx = tx.value; startTy = ty.value; moved = false
  } else if (pointers.size === 2) {
    const [a, b] = Array.from(pointers.values())
    startDist = Math.hypot(a.x - b.x, a.y - b.y) || 1
    startScale = scale.value
  }
}
function imgMove(e: PointerEvent) {
  if (!pointers.has(e.pointerId)) return
  pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
  if (pointers.size === 2) {
    const [a, b] = Array.from(pointers.values())
    const dist = Math.hypot(a.x - b.x, a.y - b.y)
    scale.value = clamp(startScale * (dist / startDist), 1, 5)
    moved = true
  } else if (pointers.size === 1) {
    const dx = e.clientX - startX, dy = e.clientY - startY
    if (Math.abs(dx) > 6 || Math.abs(dy) > 6) moved = true
    if (scale.value > 1) {
      tx.value = startTx + dx; ty.value = startTy + dy
    }
  }
}
function imgUp(e: PointerEvent) {
  const wasSingle = pointers.size === 1
  const dx = e.clientX - startX, dy = e.clientY - startY
  pointers.delete(e.pointerId)
  if (scale.value <= 1.02) {
    scale.value = 1; tx.value = 0; ty.value = 0
    if (wasSingle && Math.abs(dx) > 56 && Math.abs(dx) > Math.abs(dy) * 1.3 && gallery.value.length > 1) {
      if (dx < 0) nextImg(); else prevImg()
      return
    }
  } else if (scale.value > 1) {
    // 限制拖动范围，避免图片被拖出屏幕外
    const limit = 0.6 * Math.min(window.innerWidth, 520)
    tx.value = clamp(tx.value, -limit, limit); ty.value = clamp(ty.value, -limit, limit)
  }
  if (!moved) {
    const now = Date.now()
    if (now - lastTapAt < 320) { toggleZoom(); lastTapAt = 0 } else lastTapAt = now
  }
}
function prevImg() { if (current.value > 0) current.value-- }
function nextImg() { if (current.value < gallery.value.length - 1) current.value++ }

function downloadCur() {
  const a = document.createElement('a')
  a.href = downloadUrl(props.policyId, [cur.value.path])
  a.download = cur.value.name
  a.rel = 'noopener'
  document.body.appendChild(a); a.click(); a.remove()
}
function openRaw() { window.open(raw.value, '_blank', 'noopener') }
function openOffice() {
  location.hash = `#/office?policyId=${props.policyId}&path=${encodeURIComponent(cur.value.path)}`
}
async function loadArchive() {
  if (archiveLoading.value) return
  archiveLoading.value = true; archiveError.value = ''
  try {
    const r = await fsApi.archiveList(props.policyId, cur.value.path)
    archiveMeta.value = r.meta; archiveEntries.value = r.entries || []
  } catch (e: any) { archiveError.value = e?.message || '无法读取压缩包内容' }
  finally { archiveLoading.value = false }
}
function openWith(appId: string) {
  const ext = extLower(cur.value.name, cur.value.ext)
  windows.open(appId, {
    policyId: props.policyId, path: cur.value.path, name: cur.value.name, size: cur.value.size, ext,
    list: gallery.value.map(x => ({ ...x, policyId: props.policyId, ext: extLower(x.name, x.ext) }))
  }, { title: cur.value.name })
  emit('close')
}

onBeforeUnmount(() => {
  try { videoEl.value?.pause() } catch { /* ignore */ }
  try { audioEl.value?.pause() } catch { /* ignore */ }
})
</script>

<style scoped>
.mp-md :deep(h1), .mp-md :deep(h2), .mp-md :deep(h3) { margin: .7em 0 .35em; line-height: 1.35; }
.mp-md :deep(p) { margin: .5em 0; }
.mp-md :deep(pre) { padding: 10px; border-radius: 10px; background: rgba(128,140,170,.12); overflow-x: auto; }
.mp-md :deep(code) { font-family: ui-monospace, Menlo, Consolas, monospace; }
.mp-md :deep(img) { max-width: 100%; border-radius: 10px; }
.mp-md :deep(a) { color: var(--mf-accent, #3e7bf6); }
.mp-md :deep(table) { border-collapse: collapse; width: 100%; font-size: 12px; }
.mp-md :deep(th), .mp-md :deep(td) { border: 1px solid var(--mf-line, #dce4f2); padding: 5px 6px; }
.mp-archive-list { display: flex; flex-direction: column; }
.mp-archive-row { display: flex; align-items: center; gap: 8px; padding: 9px 2px; border-bottom: 1px solid var(--mf-line, #dce4f2); font-size: 12.5px; }
.mp-archive-row b { flex: 1; min-width: 0; font-weight: 550; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mp-archive-row em { flex: none; font-style: normal; color: var(--mf-muted, #6f7b93); font-size: 11px; }
.mp-archive-more { padding: 10px 0; text-align: center; color: var(--mf-muted, #6f7b93); font-size: 11.5px; }
</style>