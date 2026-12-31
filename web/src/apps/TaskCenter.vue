<template>
  <!-- 统一任务中心：聚合「本机上传/秒传队列（transfer store）」与「服务端离线下载队列（5s 轮询）」 -->
  <div class="app-root tc-root">
    <div v-if="!allowed" class="tc-blocked">
      <AppIcon name="tasks" :size="36" />
      <b>任务中心已停用或暂无权限</b>
      <p>请联系管理员为你的用户组开通「任务中心」功能。上传、离线下载等已有功能不受影响。</p>
    </div>
    <template v-else>
    <div class="app-toolbar">
      <AppIcon name="tasks" :size="18" />
      <b>任务中心</b>
      <div class="tc-tabs">
        <button class="tc-tab" :class="{ on: tab === 'running' }" @click="switchTab('running')">
          进行中任务 <span class="tc-tab-n">{{ runningCount }}</span>
        </button>
        <button class="tc-tab" :class="{ on: tab === 'history' }" @click="switchTab('history')">
          操作记录 <span class="tc-tab-n">{{ histTotal }}</span>
        </button>
        <button v-if="isAdmin" class="tc-tab" :class="{ on: tab === 'all' }" @click="switchTab('all')">
          全站任务 <span class="tc-tab-n">{{ allTasks.length }}</span>
        </button>
      </div>
      <span class="tc-sub" v-if="tab === 'running'">进行中 {{ runningCount }} · 已完成 {{ finishedCount }}</span>
      <span class="tc-sub" v-else-if="tab === 'history'">全部操作留痕 · 共 {{ histTotal }} 条</span>
      <span class="tc-sub" v-else>管理员视角 · 全站最近 {{ allTasks.length }} 条</span>
      <div style="flex: 1"></div>
      <template v-if="tab === 'running'">
        <button class="tool-btn" :disabled="refreshing" @click="() => { loadOffline(); loadTasks() }" title="刷新任务">
          <AppIcon name="refresh" :size="15" />
        </button>
        <button class="tool-btn" :disabled="!tc.tasks.some(t => t.status === 'done' || t.status === 'instant')"
          @click="tc.clearFinished()">清除已完成</button>
      </template>
      <template v-else-if="tab === 'history'">
        <button class="tool-btn" :disabled="histLoading" @click="loadHistory(true)" title="刷新操作记录">
          <AppIcon name="refresh" :size="15" />
        </button>
        <button class="tool-btn" @click="exportHistory">导出 CSV</button>
      </template>
      <template v-else>
        <button class="tool-btn" :disabled="allLoading" @click="loadAdminTasks" title="刷新全站任务">
          <AppIcon name="refresh" :size="15" />
        </button>
      </template>
    </div>

    <div class="tc-body" v-show="tab === 'running'">
      <!-- 上传 / 秒传：本机队列（实时响应）+ 服务端任务行（跨刷新可见，5s 轮询） -->
      <div class="tc-sec">
        <div class="tc-sec-title">
          <AppIcon name="upload" :size="15" /> 上传 / 秒传
          <span class="tc-sec-count">{{ tc.tasks.length + serverUploads.length }}</span>
        </div>
        <div v-if="!tc.tasks.length && !serverUploads.length" class="tc-empty">暂无上传任务（在资源管理器中上传文件后会出现在这里）</div>
        <div v-for="t in tc.tasks" :key="t.id" class="tc-row" :class="{ focused: isFocused(t.id) }">
          <AppIcon :name="t.status === 'error' ? 'file' : 'upload'" :size="20" />
          <div class="tc-main">
            <div class="tc-name" :title="t.name">{{ t.name }}</div>
            <div class="tc-bar">
              <div class="tc-bar-fill" :class="{ err: t.status === 'error', ok: t.status === 'done' || t.status === 'instant' }"
                :style="{ width: (t.status === 'done' || t.status === 'instant' ? 100 : t.progress) + '%' }"></div>
            </div>
          </div>
          <div class="tc-meta">{{ fmtSize(t.size) }}</div>
          <div class="tc-st" :class="tCls(t.status)" :title="t.status === 'instant' ? '服务器已有相同内容，直接秒存，本次上传 0 字节' : ''">{{ tStatusText(t.status, t.errMsg, t.hashProgress) }}</div>
          <div class="tc-ops">
            <button v-if="t.status === 'error'" class="tool-btn" title="重试（自动续传已上传分片）" @click="tc.retry(t.id)">
              <AppIcon name="refresh" :size="14" />
            </button>
            <button v-else-if="t.status === 'uploading' || t.status === 'hashing' || t.status === 'merging'" class="tool-btn" title="暂停" @click="tc.pause(t.id)">
              <AppIcon name="pause" :size="14" />
            </button>
            <button v-else-if="t.status === 'paused'" class="tool-btn" title="继续" @click="tc.resume(t.id)">
              <AppIcon name="play" :size="14" />
            </button>
            <button class="tool-btn" title="取消" @click="tc.cancel(t.id)"><AppIcon name="close" :size="14" /></button>
          </div>
        </div>
        <!-- 服务端上传任务行：刷新/重登后仍可见（含合并中/已完成/失败历史） -->
        <div v-for="t in serverUploads" :key="'su' + t.id" class="tc-row" :class="{ focused: isFocused(t.id) }">
          <AppIcon :name="t.status === 'error' ? 'file' : 'upload'" :size="20" />
          <div class="tc-main">
            <div class="tc-name" :title="t.name">{{ t.name }}</div>
            <div class="tc-bar">
              <div class="tc-bar-fill" :class="{ err: t.status === 'error', ok: t.status === 'finished' }"
                :style="{ width: (t.status === 'finished' ? 100 : t.progress) + '%' }"></div>
            </div>
            <div class="tc-subline" v-if="t.parent && t.parent !== '/'">{{ t.parent }}</div>
          </div>
          <div class="tc-meta">{{ fmtSize(t.size) }}</div>
          <div class="tc-st" :class="tCls(t.status)">{{ suStatusText(t) }}</div>
          <div class="tc-ops">
            <button v-if="t.status === 'processing' && t.sid" class="tool-btn" title="取消" @click="cancelServerUpload(t)">
              <AppIcon name="close" :size="14" />
            </button>
          </div>
        </div>
      </div>

      <!-- 离线下载（服务端队列，5s 轮询） -->
      <div v-if="offlineAllowed" class="tc-sec">
        <div class="tc-sec-title">
          <AppIcon name="download" :size="15" /> 离线下载
          <span class="tc-sec-count">{{ offline.length }}</span>
          <button class="tool-btn" @click="offAddShow = !offAddShow">{{ offAddShow ? '收起' : '＋ 新建' }}</button>
        </div>
        <div v-if="offAddShow" class="tc-addform">
          <input class="input" v-model="offUrl" placeholder="http(s) 直链 / .torrent / magnet: 磁力链接" style="flex: 1" @keyup.enter="addOffline" />
          <select class="input" v-model.number="offPolicyId" style="width: 150px">
            <option v-for="p in offPolicies" :key="p.id" :value="p.id">{{ p.name }} ({{ p.letter }})</option>
          </select>
          <input class="input" v-model="offDest" placeholder="保存目录，如 /downloads" style="width: 160px" @keyup.enter="addOffline" />
          <button class="btn primary" :disabled="!offUrl.trim() || offBusy" @click="addOffline">{{ offBusy ? '添加中…' : '添加' }}</button>
          <div v-if="offMsg" class="tc-errmsg">{{ offMsg }}</div>
        </div>
        <div v-if="!offline.length && !offAddShow" class="tc-empty">暂无离线下载任务</div>
        <div v-for="t in offline" :key="t.id" class="tc-row" :class="{ focused: isFocused(t.id) }">
          <AppIcon :name="t.status === 'error' ? 'file' : (t.kind === 'bt' ? 'cloud' : 'download')" :size="20" />
          <div class="tc-main">
            <div class="tc-name" :title="t.url">{{ t.name || t.url }}</div>
            <div class="tc-bar">
              <div class="tc-bar-fill" :class="{ err: t.status === 'error', ok: t.status === 'finished' }"
                :style="{ width: (t.status === 'finished' ? 100 : t.progress) + '%' }"></div>
            </div>
            <div class="tc-subline" v-if="t.dest !== '/'">保存到 {{ t.dest }}</div>
          </div>
          <div class="tc-st" :class="tCls(t.status)">{{ offStatusText(t.status) }}</div>
          <div class="tc-ops">
            <button v-if="t.status === 'queued' || t.status === 'processing'" class="tool-btn" title="取消" @click="cancelOffline(t.id)">
              <AppIcon name="close" :size="14" />
            </button>
          </div>
        </div>
      </div>

      <!-- 文件任务：压缩 / 解压（服务端任务队列，与离线下载共用 5s 轮询） -->
      <div class="tc-sec">
        <div class="tc-sec-title">
          <AppIcon name="archive" :size="15" /> 文件任务（压缩 / 解压）
          <span class="tc-sec-count">{{ fileTasks.length }}</span>
        </div>
        <div v-if="!fileTasks.length" class="tc-empty">暂无文件任务（在资源管理器或压缩包浏览器中压缩/解压后会出现在这里）</div>
        <div v-for="t in fileTasks" :key="'ft' + t.id" class="tc-row" :class="{ focused: isFocused(t.id) }">
          <AppIcon :name="t.status === 'error' ? 'file' : 'archive'" :size="20" />
          <div class="tc-main">
            <div class="tc-name" :title="t.name">{{ t.name }}</div>
            <div class="tc-bar">
              <div class="tc-bar-fill" :class="{ err: t.status === 'error', ok: t.status === 'finished' }"
                :style="{ width: (t.status === 'finished' ? 100 : t.progress) + '%' }"></div>
            </div>
            <div class="tc-subline" v-if="t.sub">{{ t.sub }}</div>
          </div>
          <div class="tc-st" :class="tCls(t.status)">{{ ftStatusText(t) }}</div>
          <div class="tc-ops">
            <button v-if="t.status === 'queued' || t.status === 'processing'" class="tool-btn" title="取消" @click="cancelFileTask(t.id)">
              <AppIcon name="close" :size="14" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 操作记录：全量用户可见动作（打开/复制/剪切/移动/删除/应用/插件/分享/设置/登录等），成功与失败都留痕 -->
    <div v-if="tab === 'history'" class="tc-body tc-history">
      <div class="tc-filters">
        <input class="input tc-search" v-model="histKeyword" placeholder="搜索文件名 / 路径 / 动作 / 错误…" @keyup.enter="loadHistory(true)" />
        <select class="input" v-model="histCategory" @change="loadHistory(true)">
          <option value="all">全部分类</option>
          <option value="file">文件操作</option>
          <option value="open">打开与查看</option>
          <option value="app">应用与插件</option>
          <option value="share">分享与协作</option>
          <option value="auth">登录与账户</option>
          <option value="settings">设置</option>
          <option v-if="isAdmin" value="admin">管理操作</option>
          <option value="system">系统</option>
        </select>
        <select class="input" v-model="histStatus" @change="loadHistory(true)">
          <option value="all">全部状态</option>
          <option value="success">成功</option>
          <option value="failed">失败</option>
          <option value="running">进行中</option>
          <option value="cancelled">已取消</option>
        </select>
        <button class="btn" @click="loadHistory(true)">筛选</button>
      </div>
      <div class="tc-history-scroll">
        <div v-if="histLoading && !histItems.length" class="tc-empty">正在加载操作记录…</div>
        <div v-else-if="!histItems.length" class="tc-empty">暂无符合条件的操作记录</div>
        <template v-for="grp in histGroups" :key="grp.date">
          <div class="tc-date"><span>{{ grp.date }}</span><span class="tc-date-n">{{ grp.items.length }} 条</span></div>
          <div v-for="it in grp.items" :key="it.id" class="tc-hist-row" :class="[it.status || 'success', { open: expandedId === it.id }]" @click="toggleHist(it.id)">
            <div class="tc-hist-ico" :class="it.status || 'success'">
              <AppIcon :name="histIcon(it)" :size="17" />
            </div>
            <div class="tc-hist-main">
              <div class="tc-hist-line">
                <span class="tc-hist-act">{{ actionLabel(it) }}</span>
                <span v-if="it.status === 'failed'" class="tc-badge fail">失败</span>
                <span v-else-if="it.status === 'running'" class="tc-badge run">进行中</span>
                <span v-else-if="it.status === 'cancelled'" class="tc-badge idle">已取消</span>
                <span v-else class="tc-badge ok">成功</span>
                <span class="tc-hist-time" :title="fmtFullTime(it.createdAt)">{{ timeAgo(it.createdAt) }}</span>
              </div>
              <div class="tc-hist-target" :title="histTarget(it)">{{ it.detail || histTarget(it) }}</div>
              <div v-if="it.error" class="tc-hist-err">原因：{{ it.error }}</div>
              <div v-if="expandedId === it.id" class="tc-hist-detail">
                <div><b>动作：</b>{{ it.action }}（{{ actionLabel(it) }}）</div>
                <div v-if="it.policyName || it.policyId"><b>源位置：</b>{{ it.policyName || ('策略#' + it.policyId) }}:{{ it.path || '/' }}</div>
                <div v-else-if="it.path"><b>路径：</b>{{ it.path }}</div>
                <div v-if="it.destPolicyName || it.destPolicyId"><b>目标位置：</b>{{ it.destPolicyName || ('策略#' + it.destPolicyId) }}:{{ it.destPath || '/' }}</div>
                <div v-if="it.itemCount"><b>项目数：</b>{{ it.itemCount }}<template v-if="it.sizeBytes"> · {{ fmtSize(it.sizeBytes) }}</template></div>
                <div v-if="it.durationMs != null && it.durationMs > 0"><b>耗时：</b>{{ fmtDuration(it.durationMs) }}</div>
                <div v-if="it.source"><b>来源：</b>{{ sourceLabel(it.source) }}</div>
                <div v-if="it.taskId"><b>任务 ID：</b>{{ it.taskId }}</div>
                <div><b>时间：</b>{{ fmtFullTime(it.createdAt) }}<template v-if="it.ip"> · IP {{ it.ip }}</template></div>
                <div v-if="it.meta"><b>附加信息：</b><code>{{ it.meta }}</code></div>
              </div>
            </div>
          </div>
        </template>
        <div v-if="histItems.length < histTotal" class="tc-more">
          <button class="btn" :disabled="histLoading" @click="loadHistory(false)">{{ histLoading ? '加载中…' : `加载更多（已显示 ${histItems.length}/${histTotal}）` }}</button>
        </div>
      </div>
    </div>

    <!-- 管理员全站任务：仅管理员可见且只在选中该页签时请求 /api/admin/tasks；普通用户永不请求 -->
    <div v-if="tab === 'all'" class="tc-body">
      <div class="tc-sec">
        <div class="tc-sec-title">
          <AppIcon name="admin" :size="15" /> 全站任务（所有用户）
          <span class="tc-sec-count">{{ allTasks.length }}</span>
          <span class="tc-sub">最近 100 条</span>
        </div>
        <div v-if="allLoading && !allTasks.length" class="tc-empty">正在加载全站任务…</div>
        <div v-else-if="!allTasks.length" class="tc-empty">暂无任务记录</div>
        <div v-for="t in allTasks" :key="'all' + t.id" class="tc-all-row">
          <div class="tc-all-user">{{ t.username || ('用户#' + t.userId) }}</div>
          <div class="tc-all-main">
            <div class="tc-all-name" :title="taskDisplayName(t)">{{ taskDisplayName(t) }}</div>
            <div class="tc-subline">#{{ t.id }} · {{ fmtFullTime(t.createdAt) }}</div>
            <div v-if="t.status === 'error' && t.error" class="tc-hist-err">{{ t.error }}</div>
          </div>
          <span class="tc-badge" :class="taskBadgeClass(t.status)">{{ adminTaskStatus(t.status) }}</span>
          <div class="tc-all-progress">
            <div class="tc-bar">
              <div class="tc-bar-fill" :class="{ err: t.status === 'error', ok: t.status === 'finished' }"
                :style="{ width: (t.status === 'finished' ? 100 : Math.max(0, Math.min(100, t.progress || 0))) + '%' }"></div>
            </div>
            <span>{{ t.status === 'finished' ? 100 : Math.round(t.progress || 0) }}%</span>
          </div>
          <span class="tc-all-type">{{ taskTypeName(t.type) }}</span>
        </div>
      </div>
    </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, nextTick, watch } from 'vue'
import AppIcon from '../components/AppIcon.vue'
import { get, post, del } from '../api/http'
import { useTransfer } from '../stores/transfer'
import { canUseOffline } from '../stores/apps'
import { useAppState } from '../stores/appstate'
import { useSession } from '../stores/session'
import { adminApi, auditApi, type AuditItem, type TaskItem } from '../api/modules'

const hostProps = defineProps<{ props?: { focusTaskId?: number; tab?: string } }>()
const focusTaskId = computed(() => Number(hostProps.props?.focusTaskId || 0))
function isFocused(id: string | number) { return focusTaskId.value > 0 && Number(id) === focusTaskId.value }

const tc = useTransfer()
const appstate = useAppState()
const session = useSession()
const isAdmin = computed(() => session.user?.role === 'admin')
// 任务中心核心功能门禁：管理员全通；普通用户按组/个人权限与全局开关决定（未加载完成前 fail-closed）
const allowed = computed(() => appstate.isAvailable('tasks'))
// 响应式：离线下载可用性取决于异步加载的用户组权限与系统功能开关
const offlineAllowed = computed(() => canUseOffline())

const runningCount = computed(() =>
  tc.tasks.filter(t => t.status === 'uploading' || t.status === 'hashing' || t.status === 'merging').length +
  serverUploads.value.filter(t => t.status === 'processing').length +
  offline.value.filter(t => t.status === 'queued' || t.status === 'processing').length +
  fileTasks.value.filter(t => t.status === 'queued' || t.status === 'processing').length)
const finishedCount = computed(() =>
  tc.tasks.filter(t => t.status === 'done' || t.status === 'instant').length +
  serverUploads.value.filter(t => t.status === 'finished').length +
  offline.value.filter(t => t.status === 'finished').length +
  fileTasks.value.filter(t => t.status === 'finished').length)

function fmtSize(n: number) {
  if (n > 1 << 30) return (n / (1 << 30)).toFixed(2) + ' GB'
  if (n > 1 << 20) return (n / (1 << 20)).toFixed(1) + ' MB'
  if (n > 1024) return (n / 1024).toFixed(1) + ' KB'
  return n + ' B'
}
function tCls(s: string) {
  if (s === 'done' || s === 'instant' || s === 'finished') return 'ok'
  if (s === 'error') return 'err'
  if (s === 'paused' || s === 'canceled') return 'idle'
  return 'run'
}
function tStatusText(s: string, errMsg?: string, hashProgress?: number) {
  switch (s) {
    case 'hashing': return `本机校验中${typeof hashProgress === 'number' && hashProgress > 0 ? ' ' + hashProgress + '%' : ''}（不上传）`
    case 'uploading': return '上传中'
    case 'merging': return '合并中…'
    case 'paused': return '已暂停'
    case 'done': return '已完成'
    case 'instant': return '秒传完成 · 0 字节上传'
    case 'error': return errMsg ? '失败：' + errMsg.slice(0, 40) : '失败'
    default: return s
  }
}
function offStatusText(s: string) {
  switch (s) {
    case 'queued': return '排队中'
    case 'processing': return '下载中'
    case 'finished': return '已完成'
    case 'error': return '失败'
    case 'canceled': return '已取消'
    default: return s
  }
}

// ---- 离线下载（服务端任务队列，5s 轮询）----
interface OffTask {
  id: number; type: string; status: string; progress: number; error: string
  url: string; name?: string; dest: string; kind: string
}
const offline = ref<OffTask[]>([])
const offAddShow = ref(false)
const offUrl = ref('')
const offDest = ref('/downloads')
const offPolicyId = ref(0)
const offPolicies = ref<any[]>([])
const offBusy = ref(false)
const offMsg = ref('')
const refreshing = ref(false)
let timer: number | undefined

async function loadOffline() {
  if (!allowed.value || !offlineAllowed.value) return
  refreshing.value = true
  try {
    const d = await get<any[]>('/offline')
    offline.value = (d || []).map(t => {
      let p: any = {}
      try { p = JSON.parse(t.props || '{}') } catch { /* ignore */ }
      return { id: t.id, type: t.type, status: t.status, progress: t.progress ?? 0, error: t.error || '',
        url: p.url || '', name: p.name || '', dest: p.dest || '/', kind: p.kind || 'http' }
    })
  } catch { /* 轮询失败静默，下轮重试 */ } finally {
    refreshing.value = false
  }
}
async function loadPolicies() {
  if (!allowed.value || !offlineAllowed.value) return
  try {
    const d = await get<any[]>('/policies')
    offPolicies.value = (d || []).filter((p: any) => p.uploadCapable !== false)
    if (offPolicies.value.length && !offPolicyId.value) offPolicyId.value = offPolicies.value[0].id
  } catch { /* ignore */ }
}
async function addOffline() {
  offMsg.value = ''
  if (!offUrl.value.trim() || !offPolicyId.value) return
  offBusy.value = true
  try {
    await post('/offline', {
      policyId: offPolicyId.value,
      dest: offDest.value.trim() || '/',
      url: offUrl.value.trim()
    })
    offUrl.value = ''
    offAddShow.value = false
    await loadOffline()
  } catch (e: any) {
    offMsg.value = e?.message || '添加失败'
  } finally {
    offBusy.value = false
  }
}
async function cancelOffline(id: number) {
  try { await del(`/tasks/${id}`); await loadOffline() } catch (e: any) { offMsg.value = e?.message || '取消失败' }
}

// ---- 服务端任务（GET /tasks 全类型，一次拉取分两路：压缩/解压 + 上传）----
interface FileTask { id: number; type: string; status: string; progress: number; error: string; name: string; sub: string }
const fileTasks = ref<FileTask[]>([])
interface ServerUpload { id: number; status: string; progress: number; error: string; name: string; parent: string; size: number; sid: string; phase: string }
const serverUploads = ref<ServerUpload[]>([])
async function loadTasks() {
  if (!allowed.value) return
  try {
    const d = await get<any[]>('/tasks')
    fileTasks.value = (d || [])
      .filter(t => t.type === 'compress' || t.type === 'decompress')
      .map(t => {
        let p: any = {}
        try { p = JSON.parse(t.props || '{}') } catch { /* ignore */ }
        const isZip = t.type === 'compress'
        const nm = isZip
          ? (p.name || '压缩任务')
          : (p.path ? p.path.split('/').filter(Boolean).pop() + ' → 解压' : '解压任务')
        const sub = isZip
          ? `压缩 ${p.paths?.length || 0} 项 → ${p.name || ''}`
          : (p.path || '') + (p.dst ? ' → ' + p.dst : '')
        return { id: t.id, type: t.type, status: t.status, progress: t.progress ?? 0, error: t.error || '', name: nm, sub }
      })
    // 上传任务行：本机队列（tc.tasks）仍在跑同一会话的去重——实时行有更细的操作
    const liveSids = new Set(tc.tasks
      .filter(t => t.sessionId && (t.status === 'hashing' || t.status === 'uploading' || t.status === 'merging' || t.status === 'paused'))
      .map(t => t.sessionId))
    serverUploads.value = (d || [])
      .filter(t => t.type === 'upload')
      .map(t => {
        let p: any = {}
        try { p = JSON.parse(t.props || '{}') } catch { /* ignore */ }
        return { id: t.id, status: t.status, progress: t.progress ?? 0, error: t.error || '',
          name: p.name || '上传任务', parent: p.parent || '', size: p.size || 0,
          sid: p.sid || '', phase: p.phase || '' }
      })
      .filter(u => !u.sid || !liveSids.has(u.sid))
  } catch { /* 轮询失败静默，下轮重试 */ }
}
function suStatusText(t: ServerUpload) {
  switch (t.status) {
    case 'queued': return '排队中'
    case 'processing': return t.phase === 'merge' ? '合并中…' : '上传中'
    case 'finished': return '已完成'
    case 'error': return t.error ? '失败：' + t.error.slice(0, 24) : '失败'
    case 'canceled': return '已取消'
    default: return t.status
  }
}
async function cancelServerUpload(t: ServerUpload) {
  try { await del(`/upload/${t.sid}`); await loadTasks() } catch (e: any) { toastFile(e?.message || '取消失败') }
}
function ftStatusText(t: FileTask) {
  switch (t.status) {
    case 'queued': return '排队中'
    case 'processing': return t.type === 'compress' ? '压缩中' : '解压中'
    case 'finished': return '已完成'
    case 'error': return t.error ? '失败：' + t.error.slice(0, 24) : '失败'
    case 'canceled': return '已取消'
    default: return t.status
  }
}
async function cancelFileTask(id: number) {
  try { await del(`/tasks/${id}`); await loadTasks() } catch (e: any) { toastFile(e?.message || '取消失败') }
}
function toastFile(msg: string) { /* 文件任务取消失败提示（复用离线区错误位避免跨区干扰） */ offMsg.value = msg }

let focusScrolled = false
watch([focusTaskId, serverUploads, offline, fileTasks], async () => {
  if (!focusTaskId.value || focusScrolled) return
  await nextTick()
  const row = document.querySelector('.tc-row.focused')
  if (row) {
    row.scrollIntoView({ block: 'center', behavior: 'smooth' })
    focusScrolled = true
  }
}, { flush: 'post' })

// ---- 操作记录（任务中心时间线）----
const tab = ref<'running' | 'history' | 'all'>('running')
const histItems = ref<AuditItem[]>([])
const histTotal = ref(0)
const histPage = ref(1)
const histLoading = ref(false)
const histKeyword = ref('')
const histCategory = ref('all')
const histStatus = ref('all')
const expandedId = ref<number | null>(null)
const HIST_PAGE_SIZE = 50
let histTimer: number | undefined

const ACTION_LABELS: Record<string, string> = {
  'file.open_dir': '打开文件夹', 'file.open': '打开文件', 'file.preview': '预览文件', 'file.download': '下载文件',
  'file.copy': '复制', 'file.move': '移动 / 剪切', 'file.clipboard_copy': '复制', 'file.clipboard_cut': '剪切',
  'file.delete': '删除', 'file.rename': '重命名', 'file.mkdir': '新建文件夹', 'file.upload': '上传',
  'file.upload_cancel': '取消上传', 'file.edit': '编辑保存', 'file.archive': '压缩', 'file.extract': '解压',
  'file.recycle_restore': '恢复回收站文件', 'file.recycle_purge': '清空回收站', 'file.purge': '清理重复文件',
  'file.version_restore': '恢复历史版本', 'file.pdf': 'PDF 工具', 'file.star': '收藏', 'file.tag': '设置标签',
  'file.copy_job': '复制任务', 'file.move_job': '剪切任务', 'file.task_cancel': '取消任务', 'file.offline': '离线下载', 'file.offline_cancel': '取消离线下载',
  'app.open': '打开应用', 'app.close': '关闭应用', 'app.install': '安装应用', 'app.toggle': '启停应用',
  'plugin.open': '插件打开文件', 'plugin.save': '插件保存文件', 'plugin.export': '插件导出文件',
  'share.create': '创建分享', 'share.cancel': '取消分享', 'share.save': '转存分享', 'share.open': '打开分享',
  'auth.login': '登录', 'auth.logout': '退出登录', 'auth.password': '修改密码',
  'settings.update': '修改设置', 'settings.open': '打开设置', 'user.update': '修改个人资料',
  'admin.settings': '修改站点设置', 'admin.policy': '管理存储策略', 'admin.user': '管理用户', 'admin.group': '管理用户组',
  'admin.cloud': '云盘授权', 'admin.app': '管理应用', 'admin.update': '系统更新', 'task.open': '打开任务中心'
}
function actionLabel(it: AuditItem) { return ACTION_LABELS[it.action] || it.detail?.split(' ')[0] || it.action }
function histTarget(it: AuditItem) {
  const src = it.policyName ? `${it.policyName}:${it.path || '/'}` : (it.path || '')
  const dst = it.destPolicyName ? `${it.destPolicyName}:${it.destPath || '/'}` : (it.destPath || '')
  if (src && dst) return `${src} → ${dst}`
  return src || dst || it.detail || '—'
}
function histIcon(it: AuditItem): string {
  const a = it.action || ''
  if (a.includes('delete') || a.includes('purge')) return 'trash'
  if (a.includes('download') || a.includes('offline')) return 'download'
  if (a.includes('upload')) return 'upload'
  if (a.includes('copy') || a.includes('move') || a.includes('clipboard')) return 'copy'
  if (a.includes('archive')) return 'archive'
  if (a.startsWith('app.') || a.startsWith('plugin.')) return 'apps'
  if (a.startsWith('share')) return 'share2'
  if (a.startsWith('auth')) return 'user'
  if (a.startsWith('settings') || a.startsWith('admin')) return 'settings'
  if (it.targetType === 'folder' || a.includes('open_dir') || a.includes('mkdir')) return 'folder'
  return 'file'
}
function sourceLabel(s?: string) { return ({ desktop: '桌面端', mobile: '移动端', plugin: '插件', web: '网页', server: '服务端' } as Record<string, string>)[s || ''] || s || '—' }
function fmtFullTime(s: string) { const d = new Date(s); return isNaN(d.getTime()) ? s : d.toLocaleString('zh-CN', { hour12: false }) }
function timeAgo(s: string) {
  const d = new Date(s); const diff = Date.now() - d.getTime()
  if (isNaN(d.getTime())) return s
  if (diff < 60_000) return '刚刚'
  if (diff < 3600_000) return `${Math.floor(diff / 60_000)} 分钟前`
  if (diff < 86400_000) return `${Math.floor(diff / 3600_000)} 小时前`
  return d.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
}
function fmtDuration(ms: number) {
  if (ms < 1000) return `${ms} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} 秒`
  return `${Math.floor(ms / 60_000)} 分 ${Math.round((ms % 60_000) / 1000)} 秒`
}
function toggleHist(id: number) { expandedId.value = expandedId.value === id ? null : id }
const histGroups = computed(() => {
  const out: { date: string; items: AuditItem[] }[] = []
  const today = new Date(); const yest = new Date(Date.now() - 86400_000)
  const dkey = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  const tk = dkey(today), yk = dkey(yest)
  for (const it of histItems.value) {
    const d = new Date(it.createdAt); const k = dkey(d)
    let label = k
    if (k === tk) label = '今天'
    else if (k === yk) label = '昨天'
    else if (k !== 'NaN-NaN-NaN') label = `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`
    let g = out.find(x => x.date === label)
    if (!g) { g = { date: label, items: [] }; out.push(g) }
    g.items.push(it)
  }
  return out
})
async function loadHistory(reset = true) {
  if (histLoading.value || !allowed.value) return
  if (!isAdmin.value && histCategory.value === 'admin') histCategory.value = 'all'
  histLoading.value = true
  try {
    if (reset) { histPage.value = 1 }
    const extra: Record<string, string | number> = {
      category: histCategory.value, status: histStatus.value
    }
    const r = await auditApi.mine(histPage.value, HIST_PAGE_SIZE, histKeyword.value.trim(), extra)
    histTotal.value = r.total || 0
    if (reset) histItems.value = r.items || []
    else {
      const seen = new Set(histItems.value.map(x => x.id))
      histItems.value = [...histItems.value, ...(r.items || []).filter((x: AuditItem) => !seen.has(x.id))]
    }
    if (reset && histItems.value.length < histTotal.value) histPage.value = 2
    else if (!reset) histPage.value += 1
  } catch { /* 保留已加载记录 */ }
  finally { histLoading.value = false }
}
function stopHistoryTimer() {
  if (histTimer != null) { window.clearInterval(histTimer); histTimer = undefined }
}
function startHistoryTimer() {
  if (histTimer == null) histTimer = window.setInterval(() => { if (allowed.value && tab.value === 'history' && !histLoading.value) void loadHistory(true) }, 8000)
}
function switchTab(t: 'running' | 'history' | 'all') {
  if (!allowed.value) return
  if (t === 'all' && !isAdmin.value) return
  tab.value = t
  if (t === 'history') {
    void loadHistory(true)
    startHistoryTimer()
  } else stopHistoryTimer()
  if (t === 'all') void loadAdminTasks()
  if (t === 'running') { void loadOffline(); void loadTasks() }
}
function csvCell(v: any) { const s = String(v ?? ''); return /[",\n]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s }
async function exportHistory() {
  try {
    const all: AuditItem[] = []
    for (let page = 1; page <= 50; page++) {
      const r = await auditApi.mine(page, 200, histKeyword.value.trim(), { category: histCategory.value, status: histStatus.value })
      all.push(...(r.items || []))
      if (all.length >= (r.total || 0) || (r.items || []).length < 200) break
    }
    const head = ['时间', '用户', '分类', '动作', '状态', '源位置', '目标位置', '项目数', '字节数', '耗时(ms)', '来源', '错误', '详情', '任务ID', 'IP']
    const lines = [head.map(csvCell).join(',')]
    for (const it of all) {
      lines.push([
        fmtFullTime(it.createdAt), it.username, it.category || '', actionLabel(it) + '(' + it.action + ')', it.status || 'success',
        (it.policyName ? it.policyName + ':' : '') + (it.path || ''), (it.destPolicyName ? it.destPolicyName + ':' : '') + (it.destPath || ''),
        it.itemCount || '', it.sizeBytes || '', it.durationMs || '', sourceLabel(it.source), it.error || '', it.detail || '', it.taskId || '', it.ip || ''
      ].map(csvCell).join(','))
    }
    const blob = new Blob(['\ufeff' + lines.join('\n')], { type: 'text/csv;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `operation-records-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')}.csv`
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  } catch (e: any) { toastFile(e?.message || '导出失败') }
}

// ---- 管理员全站任务（只读） ----
const allTasks = ref<TaskItem[]>([])
const allLoading = ref(false)
let allReqSeq = 0
async function loadAdminTasks() {
  if (!allowed.value || !isAdmin.value) return
  const seq = ++allReqSeq
  allLoading.value = true
  try {
    const d = await adminApi.tasks()
    if (seq === allReqSeq) allTasks.value = d || []
  } catch { /* 保留已加载记录 */ } finally {
    if (seq === allReqSeq) allLoading.value = false
  }
}
function taskTypeName(t: string) {
  return ({ upload: '上传', offline: 'HTTP 离线', bt: 'BT/磁力链', compress: '压缩', decompress: '解压', transfer: '转存' } as Record<string, string>)[t] || t
}
function adminTaskStatus(s: string) {
  return ({ queued: '排队中', processing: '执行中', finished: '已完成', error: '失败', canceled: '已取消' } as Record<string, string>)[s] || s
}
function taskBadgeClass(s: string) {
  if (s === 'finished') return 'ok'
  if (s === 'error') return 'fail'
  if (s === 'canceled') return 'idle'
  return 'run'
}
function taskDisplayName(t: TaskItem) {
  let p: any = {}
  try { p = JSON.parse(t.props || '{}') } catch { /* ignore */ }
  if (p.name) return String(p.name)
  if (p.url) return String(p.url)
  if (p.path) return String(p.path).split('/').filter(Boolean).pop() || String(p.path)
  return `${taskTypeName(t.type)} #${t.id}`
}

let pollStarted = false
function startPolling() {
  if (pollStarted || !allowed.value) return
  pollStarted = true
  if (hostProps.props?.tab === 'history' && tab.value === 'running') tab.value = 'history'
  if (tab.value === 'history') {
    void loadHistory(true)
    startHistoryTimer()
  }
  if (tab.value === 'all' && isAdmin.value) void loadAdminTasks()
  loadOffline()
  loadTasks()
  loadPolicies()
  timer = window.setInterval(() => {
    if (!allowed.value) return
    loadOffline()
    loadTasks()
  }, 5000)
}
function stopPolling() {
  pollStarted = false
  if (timer) { window.clearInterval(timer); timer = undefined }
  stopHistoryTimer()
  allReqSeq++ // 丢弃停权前发出的在途全站任务响应
  allLoading.value = false
}

onMounted(startPolling)
watch(allowed, (v) => {
  if (v) startPolling()
  else stopPolling()
})
watch(isAdmin, (admin) => {
  if (admin || !allowed.value) return
  // 管理员身份被收回：立刻退出全站视图，丢弃已加载的全站任务数据
  allReqSeq++
  allTasks.value = []
  allLoading.value = false
  if (tab.value === 'all') switchTab('running')
})
onBeforeUnmount(stopPolling)
</script>

<style scoped>
.tc-root { display: flex; flex-direction: column; min-height: 0 }
.tc-sub { font-size: 12px; color: var(--text-3); margin-left: 6px }
.tc-body { flex: 1; min-height: 0; overflow-y: auto; overflow-x: hidden; padding: 8px 16px 16px }
.tc-sec { margin-top: 10px }
.tc-sec-title {
  display: flex; align-items: center; gap: 7px;
  font-size: 13px; font-weight: 600; color: var(--text-2);
  padding: 6px 2px;
}
.tc-sec-count {
  font-size: 11px; color: var(--text-3); font-weight: 400;
  background: rgba(127, 127, 127, 0.15); border-radius: 999px; padding: 1px 8px;
}
.tc-empty {
  font-size: 12.5px; color: var(--text-3);
  padding: 18px 4px; text-align: center;
}
.tc-row {
  display: grid;
  grid-template-columns: 30px 1fr 90px 110px 74px;
  align-items: center; gap: 10px;
  padding: 8px 6px; border-bottom: 1px solid var(--stroke);
  border-radius: 9px; transition: background .18s ease, box-shadow .18s ease;
}
.tc-row.focused { background: var(--accent-weak); box-shadow: inset 3px 0 0 var(--accent); }
.tc-main { min-width: 0 }
.tc-name {
  font-size: 13px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
}
.tc-bar {
  height: 4px; border-radius: 2px; margin-top: 5px;
  background: rgba(127, 127, 127, 0.18); overflow: hidden;
}
.tc-bar-fill { height: 100%; border-radius: 2px; background: var(--theme-1, #3b91d8); transition: width 300ms }
.tc-bar-fill.ok { background: var(--success) }
.tc-bar-fill.err { background: var(--danger) }
.tc-meta { font-size: 12px; color: var(--text-3); text-align: right; white-space: nowrap }
.tc-st { font-size: 12px; text-align: right; white-space: nowrap; overflow: hidden; text-overflow: ellipsis }
.tc-st.ok { color: var(--success) }
.tc-st.err { color: var(--danger) }
.tc-st.run { color: var(--theme-1, #3b91d8) }
.tc-st.idle { color: var(--text-3) }
.tc-ops { display: flex; justify-content: flex-end; gap: 2px }
.tc-subline { font-size: 11px; color: var(--text-3); margin-top: 2px }
.tc-addform {
  display: flex; flex-wrap: wrap; gap: 8px; align-items: center;
  padding: 10px 4px; border-bottom: 1px solid var(--stroke);
}
.tc-errmsg { width: 100%; font-size: 12px; color: var(--danger) }
.tc-tabs { display: flex; gap: 2px; margin-left: 12px; background: rgba(127,127,127,.12); border-radius: 8px; padding: 2px; }
.tc-tab { border: 0; background: transparent; color: var(--text-2); font-size: 12.5px; padding: 4px 10px; border-radius: 6px; cursor: pointer; display: inline-flex; align-items: center; gap: 5px; }
.tc-tab.on { background: var(--bg, #fff); color: var(--text-1); font-weight: 600; box-shadow: 0 1px 3px rgba(0,0,0,.12); }
.tc-tab-n { font-size: 10.5px; background: rgba(127,127,127,.18); border-radius: 999px; padding: 0 6px; }
.tc-body.tc-history { padding: 0; overflow: hidden; display: flex; flex-direction: column; }
.tc-history-scroll { flex: 1; min-height: 0; overflow-y: auto; overflow-x: hidden; padding: 0 16px 4px; }
.tc-filters { flex: none; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; padding: 8px 16px 12px; }
.tc-search { flex: 1; min-width: 180px; }
.tc-date { display: flex; align-items: center; gap: 8px; font-size: 12px; font-weight: 600; color: var(--text-2); padding: 12px 4px 4px; }
.tc-date-n { font-weight: 400; font-size: 11px; color: var(--text-3); }
.tc-hist-row { display: flex; gap: 10px; padding: 9px 8px; border-radius: 9px; cursor: pointer; border-bottom: 1px solid var(--stroke); transition: background .15s; }
.tc-hist-row:hover { background: rgba(127,127,127,.08); }
.tc-hist-row.open { background: var(--accent-weak, rgba(76,141,255,.08)); }
.tc-hist-ico { width: 28px; height: 28px; border-radius: 8px; display: flex; align-items: center; justify-content: center; flex: none; background: rgba(76,141,255,.12); color: var(--theme-1, #3b91d8); }
.tc-hist-ico.failed { background: rgba(229,62,62,.12); color: var(--danger, #e53e3e); }
.tc-hist-ico.running { background: rgba(56,161,105,.15); color: var(--success, #38a169); }
.tc-hist-main { flex: 1; min-width: 0; }
.tc-hist-line { display: flex; align-items: center; gap: 6px; }
.tc-hist-act { font-size: 13px; font-weight: 600; }
.tc-hist-time { margin-left: auto; font-size: 11px; color: var(--text-3); white-space: nowrap; }
.tc-badge { font-size: 10px; border-radius: 999px; padding: 1px 6px; }
.tc-badge.ok { background: rgba(56,161,105,.13); color: var(--success, #38a169); }
.tc-badge.fail { background: rgba(229,62,62,.13); color: var(--danger, #e53e3e); }
.tc-badge.run { background: rgba(76,141,255,.15); color: var(--theme-1, #3b91d8); }
.tc-badge.idle { background: rgba(127,127,127,.15); color: var(--text-3); }
.tc-hist-target { font-size: 12px; color: var(--text-2); margin-top: 2px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tc-hist-err { font-size: 12px; color: var(--danger, #e53e3e); margin-top: 2px; }
.tc-hist-detail { margin-top: 8px; padding: 8px 10px; border-radius: 7px; background: rgba(127,127,127,.08); font-size: 12px; color: var(--text-2); line-height: 1.7; word-break: break-all; }
.tc-hist-detail code { font-size: 11px; white-space: pre-wrap; }
.tc-more { display: flex; justify-content: center; padding: 14px; }
.tc-blocked {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center;
  gap: 10px; padding: 40px 24px; text-align: center; color: var(--text-2);
}
.tc-blocked b { font-size: 15px; color: var(--text-1); }
.tc-blocked p { margin: 0; font-size: 12.5px; color: var(--text-3); max-width: 420px; line-height: 1.7; }
.tc-all-row {
  display: grid; grid-template-columns: 110px 1fr 62px 150px 76px; gap: 10px; align-items: center;
  padding: 9px 6px; border-bottom: 1px solid var(--stroke);
}
.tc-all-user { font-size: 12.5px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tc-all-main { min-width: 0; }
.tc-all-name { font-size: 13px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tc-all-progress { display: flex; align-items: center; gap: 6px; font-size: 11px; color: var(--text-3); }
.tc-all-progress .tc-bar { flex: 1; margin-top: 0; }
.tc-all-type { font-size: 11.5px; color: var(--text-2); text-align: right; white-space: nowrap; }
</style>
