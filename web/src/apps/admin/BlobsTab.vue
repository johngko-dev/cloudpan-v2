<template>
  <!-- 存储内核 / Blob 管理：本地策略内容寻址去重对象总览、引用追踪、一致性校验与手动 GC -->
  <div class="blob-head">
    <div class="blob-head-text">
      <h2 class="blob-h2">存储内核 · Blob 管理</h2>
      <div class="blob-sub">本地策略采用「元数据文件树 + 不可变 SHA-256 对象」：同内容全站只存一份物理副本，同一内容再次上传（含同盘其他用户）会直接秒传并只新增逻辑引用，各用户/版本仍按引用台账独立计逻辑配额。云盘策略不适用本页。</div>
    </div>
    <button class="btn blob-refresh" :disabled="loading" @click="refreshAll"><AppIcon name="refresh" :size="14" />刷新</button>
  </div>

  <div v-if="errMsg" class="ac-card blob-error">
    <span>{{ errMsg }}</span>
    <button class="btn" @click="refreshAll">重试</button>
  </div>

  <template v-if="overview">
    <!-- 统计总览 -->
    <div class="blob-stats">
      <div class="ac-card ac-stat">
        <div class="ac-stat-num" :title="fmtBytes(overview.physicalBytes)">{{ fmtBytes(overview.physicalBytes) }}</div>
        <div class="ac-stat-lbl">本地物理占用</div>
        <div class="blob-stat-sub">去重后 · 对象本体 {{ fmtBytes(overview.objectBytes) }} · 暂存 {{ fmtBytes(overview.stagingBytes) }}</div>
      </div>
      <div class="ac-card ac-stat">
        <div class="ac-stat-num" :title="fmtBytes(overview.logicalRefBytes)">{{ fmtBytes(overview.logicalRefBytes) }}</div>
        <div class="ac-stat-lbl">引用逻辑总量</div>
        <div class="blob-stat-sub">含回收站/历史版本 · {{ overview.refCount }} 条引用</div>
      </div>
      <div class="ac-card ac-stat">
        <div class="ac-stat-num blob-green" :title="fmtBytes(overview.dedupSavedBytes)">{{ fmtBytes(overview.dedupSavedBytes) }}</div>
        <div class="ac-stat-lbl">去重节省</div>
        <div class="blob-stat-sub">去重率 {{ overview.dedupRate.toFixed(1) }}%（相对引用逻辑量）</div>
      </div>
      <div class="ac-card ac-stat">
        <div class="ac-stat-num">{{ overview.activeCount }}</div>
        <div class="ac-stat-lbl">活跃对象</div>
        <div class="blob-stat-sub">共 {{ overview.objectCount }} 个对象 · 至少有 1 条引用</div>
      </div>
      <div class="ac-card ac-stat">
        <div class="ac-stat-num" :class="{ 'blob-warn': overview.pendingCount > 0 }">{{ overview.pendingCount }}</div>
        <div class="ac-stat-lbl">待回收对象</div>
        <div class="blob-stat-sub">零引用 {{ overview.zeroRefCount }} 个 · {{ fmtBytes(overview.zeroRefBytes) }}</div>
      </div>
    </div>

    <!-- 本地策略维度 -->
    <div class="ac-card blob-section">
      <div class="blob-sec-head">
        <div>
          <div class="ac-row-title">本地策略对象分布</div>
          <div class="blob-sec-sub">物理占用与仪表盘口径一致（含上传暂存）；引用逻辑量包含回收站与历史版本引用。</div>
        </div>
      </div>
      <div class="blob-table-wrap">
        <table class="ac-table blob-nowrap-table blob-policy-table">
          <thead>
            <tr>
              <th>本地策略</th><th>对象/引用</th><th>物理占用（含暂存）</th><th>引用逻辑 / 去重节省</th>
              <th>活跃/待回收/零引用</th><th style="width: 64px">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="p in overview.localPolicies" :key="p.policyId" :class="{ 'blob-row-active': filterPolicy === p.policyId }">
              <td>
                <div class="blob-policy-name" :title="p.rootPath">
                  <span class="blob-letter">{{ p.letter || p.name.slice(0, 1).toUpperCase() }}</span>
                  <span class="ac-strong">{{ p.name }}</span>
                </div>
              </td>
              <td>{{ p.objectCount }} / {{ p.refCount }}</td>
              <td :title="fmtBytes(p.physicalBytes)">
                {{ fmtBytes(p.physicalBytes) }}
                <div v-if="p.stagingBytes > 0" class="blob-muted">含暂存 {{ fmtBytes(p.stagingBytes) }}</div>
              </td>
              <td :title="`引用逻辑 ${fmtBytes(p.logicalRefBytes)} · 去重节省 ${fmtBytes(p.dedupSavedBytes)}`">
                {{ fmtBytes(p.logicalRefBytes) }}
                <div class="blob-muted">节省 {{ fmtBytes(p.dedupSavedBytes) }}</div>
              </td>
              <td>{{ p.activeCount }} / {{ p.pendingCount }} / {{ p.zeroRefCount }}</td>
              <td>
                <button class="btn" style="padding: 4px 8px" @click="applyPolicyFilter(p.policyId)">筛选</button>
              </td>
            </tr>
            <tr v-if="!overview.localPolicies.length">
              <td colspan="6" class="blob-empty">尚未挂载本地存储策略。挂载本地磁盘后，去重对象会显示在这里。</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- 对象列表与筛选/维护 -->
    <div class="ac-card blob-section">
      <div class="blob-toolbar">
        <div class="blob-filters">
          <select v-model.number="filterPolicy" class="blob-input" @change="onFilterChange">
            <option :value="0">全部本地策略</option>
            <option v-for="p in overview.localPolicies" :key="p.policyId" :value="p.policyId">{{ p.letter }} · {{ p.name }}</option>
          </select>
          <select v-model="filterState" class="blob-input" @change="onFilterChange">
            <option value="">全部状态</option>
            <option value="active">活跃（有引用）</option>
            <option value="gc_pending">待回收（宽限期）</option>
            <option value="zero_ref">零引用</option>
          </select>
          <input v-model="keyword" class="blob-input blob-keyword" placeholder="按对象哈希搜索（支持前缀/片段）" @keyup.enter="search" />
          <button class="btn" @click="search">查询</button>
          <button class="btn" @click="resetFilters">重置</button>
        </div>
        <div class="blob-ops">
          <button class="btn" :disabled="verifying || gcBusy" @click="runVerify">
            <AppIcon name="refresh" :size="14" />{{ verifying ? '校验中…' : '校验一致性' }}
          </button>
          <button class="btn" :disabled="gcBusy" @click="runGC('due')" title="仅清理已超过 24 小时宽限期的待回收对象">到期 GC</button>
          <button class="btn danger" :disabled="gcBusy" @click="runGC('zero')" title="立即删除所有零引用对象（包括宽限期内的对象）">立即清理零引用</button>
        </div>
      </div>
      <div class="blob-sec-sub blob-scope-note">
        当前范围：<b>{{ filterPolicy ? selectedPolicyLabel : '全部本地策略' }}</b>。GC 只删除没有任何文件或历史版本引用的对象，仍被引用的共享对象不会被删除。
      </div>

      <!-- 校验报告 -->
      <div v-if="verify" class="blob-verify" :class="{ 'has-issues': verify.total > 0 }">
        <div class="blob-verify-head">
          <div>
            <b v-if="verify.total === 0">一致性校验通过，未发现问题</b>
            <b v-else>一致性校验发现 {{ verify.total }} 个问题</b>
            <span class="blob-muted"> 扫描 {{ verify.policies }} 个本地策略 · {{ fmtTime(verify.scannedAt) }}<template v-if="verify.truncated"> · 仅展示前 {{ verify.issues.length }} 条</template></span>
          </div>
          <button class="btn" style="padding: 3px 9px" @click="verify = null">关闭</button>
        </div>
        <div v-if="verify.total > 0" class="blob-table-wrap" style="margin-top: 10px">
          <table class="ac-table">
            <thead><tr><th>问题类型</th><th>策略</th><th>对象哈希</th><th>说明</th></tr></thead>
            <tbody>
              <tr v-for="(issue, idx) in verify.issues" :key="idx">
                <td><span class="ac-tag blob-issue-tag">{{ issueLabel(issue.type) }}</span></td>
                <td>{{ issue.policyName }}</td>
                <td class="blob-mono" :title="issue.hash">{{ shortHash(issue.hash) }}</td>
                <td>{{ issue.detail }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="verify.total > 0" class="blob-muted" style="margin-top: 8px">
          校验只读，不会自动修改任何数据。引用计数漂移或状态异常可继续观察；孤立引用说明台账指向的文件节点或历史版本已不存在，需核查后再清理引用记录；物理文件缺失需从备份恢复，孤立物理文件可在确认无业务价值后人工清理。
        </div>
      </div>

      <div class="blob-list-head">
        <div class="ac-row-title">Blob 对象 <span class="blob-muted">共 {{ total }} 个</span></div>
        <div class="blob-muted" v-if="listLoading">加载中…</div>
      </div>
      <div class="blob-table-wrap">
        <table class="ac-table blob-nowrap-table blob-list-table">
          <thead>
            <tr>
              <th>对象哈希 / 最近变更</th><th>策略</th><th>大小</th><th>引用（节点/版本）</th>
              <th>用户</th><th>状态</th><th style="width: 64px">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="obj in items" :key="obj.policyId + ':' + obj.hash" :class="{ 'blob-row-active': detail && detail.policyId === obj.policyId && detail.hash === obj.hash }">
              <td>
                <span class="blob-mono" :title="obj.hash">{{ shortHash(obj.hash) }}</span>
                <div class="blob-muted">{{ fmtShortTime(obj.updatedAt) }}</div>
              </td>
              <td><span class="blob-letter small">{{ obj.letter }}</span>{{ obj.policyName }}</td>
              <td>{{ fmtBytes(obj.size) }}</td>
              <td>
                <b>{{ obj.refCount }}</b> <span class="blob-muted">（{{ obj.nodeRefs }}/{{ obj.versionRefs }}）</span>
                <div v-if="obj.storedRefCount !== obj.refCount" class="blob-warn-text">账本记 {{ obj.storedRefCount }}，需校验</div>
              </td>
              <td>{{ obj.ownerCount }}</td>
              <td>
                <span class="blob-state" :class="obj.state === 'active' ? 'ok' : 'pending'">{{ stateLabel(obj.state) }}</span>
                <div v-if="obj.state !== 'active' && obj.gcAfter" class="blob-muted">到期 {{ fmtShortTime(obj.gcAfter) }}</div>
              </td>
              <td>
                <button class="btn" style="padding: 4px 8px" :disabled="detailLoading" @click="openDetail(obj)">详情</button>
              </td>
            </tr>
            <tr v-if="!items.length && !listLoading">
              <td colspan="7" class="blob-empty">
                {{ overview.objectCount === 0 ? '当前没有 Blob 对象。上传本地磁盘文件后，这里会出现按内容去重的对象记录。' : '当前筛选条件下没有对象。' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="blob-pager" v-if="total > size">
        <button class="btn" :disabled="page <= 1 || listLoading" @click="goPage(page - 1)">上一页</button>
        <span>第 {{ page }} / {{ pageCount }} 页 · 每页 {{ size }} 条</span>
        <button class="btn" :disabled="page >= pageCount || listLoading" @click="goPage(page + 1)">下一页</button>
      </div>
    </div>

    <!-- 单个 Blob 引用详情 -->
    <div v-if="detail || detailLoading" class="ac-card blob-section blob-detail">
      <div class="blob-sec-head">
        <div>
          <div class="ac-row-title">Blob 引用详情</div>
          <div v-if="detail" class="blob-mono blob-muted blob-break">{{ detail.hash }}</div>
        </div>
        <button class="btn" @click="closeDetail">关闭</button>
      </div>
      <div v-if="detailLoading" class="blob-empty">正在读取引用来源…</div>
      <template v-else-if="detail">
        <div class="blob-detail-grid">
          <div class="blob-detail-kv"><span>策略</span><b>{{ detail.letter }} · {{ detail.policyName }}</b></div>
          <div class="blob-detail-kv"><span>对象大小</span><b>{{ fmtBytes(detail.size) }} <small class="blob-muted">（{{ detail.size }} 字节）</small></b></div>
          <div class="blob-detail-kv"><span>对象状态</span><b><span class="blob-state" :class="detail.state === 'active' ? 'ok' : 'pending'">{{ stateLabel(detail.state) }}</span></b></div>
          <div class="blob-detail-kv"><span>GC 到期时间</span><b>{{ detail.gcAfter ? fmtTime(detail.gcAfter) : '—' }}</b></div>
          <div class="blob-detail-kv">
            <span>物理文件</span>
            <b :class="!detail.physicalExists || detail.sizeMismatch ? 'blob-warn-text' : 'blob-green'">
              <template v-if="!detail.physicalExists">缺失（对象记录存在但磁盘无文件）</template>
              <template v-else-if="detail.sizeMismatch">大小不一致（实际 {{ fmtBytes(detail.physicalSize) }}，记录 {{ fmtBytes(detail.size) }}）</template>
              <template v-else>正常（{{ fmtBytes(detail.physicalSize) }}）</template>
            </b>
          </div>
          <div class="blob-detail-kv">
            <span>引用台账</span>
            <b :class="detail.refCountMismatch ? 'blob-warn-text' : 'blob-green'">
              {{ detail.refCountMismatch ? `不一致（缓存 ${detail.storedRefCount}，实际 ${detail.actualRefCount}）` : `一致（${detail.actualRefCount} 条引用）` }}
            </b>
          </div>
        </div>
        <div class="blob-table-wrap" style="margin-top: 12px">
          <table class="ac-table blob-detail-table">
            <thead>
              <tr><th>引用类型</th><th>所属用户</th><th>文件路径</th><th>版本</th><th>大小</th><th>状态</th><th>引用时间</th></tr>
            </thead>
            <tbody>
              <tr v-for="(r, idx) in detail.refs" :key="idx">
                <td>{{ r.refType === 'node' ? '当前文件节点' : r.refType === 'version' ? '历史版本' : r.refType }}</td>
                <td>{{ r.owner || `#${r.ownerId}` }}</td>
                <td class="blob-break">
                  <span v-if="r.owner" class="blob-muted">{{ r.owner }}:</span>{{ r.path || '—' }}
                  <span v-if="r.trashed" class="ac-tag blob-issue-tag" style="margin-left: 6px">回收站中</span>
                </td>
                <td>{{ r.version ? 'v' + r.version : '—' }}</td>
                <td>{{ fmtBytes(r.size) }}</td>
                <td>
                  <span v-if="!r.exists" class="blob-warn-text">{{ r.note || '记录缺失' }}</span>
                  <span v-else-if="r.trashed">已移入回收站，仍占用引用</span>
                  <span v-else class="blob-green">有效</span>
                </td>
                <td>{{ fmtTime(r.createdAt) }}</td>
              </tr>
              <tr v-if="!detail.refs.length">
                <td colspan="7" class="blob-empty">没有任何引用。该对象处于零引用状态，会由到期 GC 或「立即清理零引用」回收。</td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </div>
  </template>

  <div v-else-if="loading" class="ac-card blob-empty">正在读取 Blob 存储内核数据…</div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppIcon from '../../components/AppIcon.vue'
import { adminApi, type BlobDetail, type BlobObjectRow, type BlobOverview, type BlobVerifyReport } from '../../api/modules'
import { useUiDialog, useToast } from '../../stores/dialog'
import { fmtBytes } from './format'

const uiDlg = useUiDialog()
const toast = useToast()

const overview = ref<BlobOverview | null>(null)
const loading = ref(true)
const errMsg = ref('')
const filterPolicy = ref(0)
const filterState = ref('')
const keyword = ref('')
const appliedKeyword = ref('')
const page = ref(1)
const size = 20
const total = ref(0)
const items = ref<BlobObjectRow[]>([])
const listLoading = ref(false)
const detail = ref<BlobDetail | null>(null)
const detailLoading = ref(false)
const verify = ref<BlobVerifyReport | null>(null)
const verifying = ref(false)
const gcBusy = ref(false)

const pageCount = computed(() => Math.max(1, Math.ceil(total.value / size)))
const selectedPolicyLabel = computed(() => {
  const p = overview.value?.localPolicies.find(x => x.policyId === filterPolicy.value)
  return p ? `${p.letter} · ${p.name}` : `策略 #${filterPolicy.value}`
})

const ISSUE_LABELS: Record<string, string> = {
  ref_count_mismatch: '引用计数漂移',
  zero_ref_active: '零引用仍为活跃',
  gc_pending_referenced: '有引用却标记待回收',
  missing_physical_file: '物理文件缺失',
  physical_size_mismatch: '物理文件大小不符',
  missing_object_row: '引用指向缺失对象',
  orphan_ref: '孤立引用',
  orphan_physical_file: '孤立物理文件'
}
function issueLabel(t: string) { return ISSUE_LABELS[t] || t }
function stateLabel(s: string) { return s === 'active' ? '活跃' : s === 'gc_pending' ? '待回收' : s }
function shortHash(h: string) { return h && h.length > 20 ? `${h.slice(0, 14)}…${h.slice(-6)}` : h }
function fmtTime(iso?: string) {
  if (!iso || iso.startsWith('0001-')) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { hour12: false })
}
function fmtShortTime(iso?: string) {
  if (!iso || iso.startsWith('0001-')) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
}

async function loadOverview() {
  errMsg.value = ''
  try {
    overview.value = await adminApi.blobOverview()
    if (filterPolicy.value && !overview.value.localPolicies.some(p => p.policyId === filterPolicy.value)) {
      filterPolicy.value = 0
      page.value = 1
    }
  } catch (e: any) {
    errMsg.value = '加载 Blob 总览失败：' + (e?.message || '未知错误')
  }
}

async function loadList() {
  listLoading.value = true
  try {
    const res = await adminApi.blobList({
      policyId: filterPolicy.value || undefined,
      state: filterState.value || undefined,
      keyword: appliedKeyword.value || undefined,
      page: page.value,
      size
    })
    total.value = res.total
    items.value = res.items || []
    if (page.value > pageCount.value && pageCount.value >= 1) {
      page.value = pageCount.value
      await loadList()
    }
  } catch (e: any) {
    toast.error('加载 Blob 对象失败：' + (e?.message || '未知错误'))
    items.value = []
    total.value = 0
  } finally {
    listLoading.value = false
  }
}

async function refreshAll() {
  loading.value = true
  await loadOverview()
  if (overview.value) await loadList()
  loading.value = false
}

function onFilterChange() {
  page.value = 1
  detail.value = null
  verify.value = null
  loadList()
}
function applyPolicyFilter(id: number) {
  filterPolicy.value = id
  page.value = 1
  detail.value = null
  verify.value = null
  loadList()
}
function search() {
  appliedKeyword.value = keyword.value.trim()
  page.value = 1
  detail.value = null
  verify.value = null
  loadList()
}
function resetFilters() {
  filterPolicy.value = 0
  filterState.value = ''
  keyword.value = ''
  appliedKeyword.value = ''
  page.value = 1
  detail.value = null
  verify.value = null
  loadList()
}
function goPage(p: number) {
  if (p < 1 || p > pageCount.value) return
  page.value = p
  loadList()
}

async function openDetail(row: BlobObjectRow) {
  detailLoading.value = true
  detail.value = null
  try {
    detail.value = await adminApi.blobDetail(row.policyId, row.hash)
  } catch (e: any) {
    toast.error('读取引用详情失败：' + (e?.message || '未知错误'))
  } finally {
    detailLoading.value = false
  }
}
function closeDetail() {
  detail.value = null
  detailLoading.value = false
}

async function runVerify() {
  verifying.value = true
  try {
    verify.value = await adminApi.blobVerify(filterPolicy.value || undefined)
    if (verify.value.total === 0) toast.success('校验完成：未发现问题')
    else toast.show(`校验完成：发现 ${verify.value.total} 个问题`, 'info')
  } catch (e: any) {
    toast.error('一致性校验失败：' + (e?.message || '未知错误'))
  } finally {
    verifying.value = false
  }
}

async function runGC(mode: 'due' | 'zero') {
  const scope = filterPolicy.value ? selectedPolicyLabel.value : '全部本地策略'
  const title = mode === 'due' ? '执行到期 GC' : '立即清理零引用对象'
  const msg = mode === 'due'
    ? `范围：${scope}。将清理状态为「待回收」且已超过 24 小时宽限期的零引用对象。仍有任何文件或历史版本引用的共享对象不会被删除。确定继续？`
    : `范围：${scope}。将立即删除所有引用数为 0 的对象（包括仍在 24 小时宽限期内的待回收对象），删除后无法恢复。仍有文件或历史版本引用的共享对象不会被删除。确定继续？`
  if (!(await uiDlg.confirm(title, msg, { danger: mode === 'zero', okText: mode === 'due' ? '执行到期 GC' : '立即清理' }))) return
  gcBusy.value = true
  try {
    const r = await adminApi.blobGC(mode, filterPolicy.value || undefined)
    if (r.objects > 0) toast.success(`已清理 ${r.objects} 个对象，释放 ${fmtBytes(r.freedBytes)}`)
    else toast.show('没有需要清理的对象', 'info')
    detail.value = null
    verify.value = null
    await Promise.all([loadOverview(), loadList()])
  } catch (e: any) {
    toast.error('GC 执行失败：' + (e?.message || '未知错误'))
  } finally {
    gcBusy.value = false
  }
}

onMounted(refreshAll)
</script>

<style scoped>
.blob-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 14px; margin-bottom: 16px; }
.blob-head-text { min-width: 0; }
.blob-h2 { font-size: 20px; font-weight: 600; margin: 0 0 7px; line-height: 1.3; }
.blob-refresh { flex: none; white-space: nowrap; }
.blob-sub { font-size: 12px; color: var(--text-3); line-height: 1.65; max-width: 780px; }
.blob-error { padding: 12px 16px; margin-bottom: 14px; display: flex; align-items: center; justify-content: space-between; color: var(--danger, #d33); font-size: 13px; }
.blob-stats { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; margin-bottom: 14px; }
.blob-stats .ac-stat { min-width: 0; padding: 15px 14px; }
.blob-stats .ac-stat-num { font-size: 22px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; font-variant-numeric: tabular-nums; }
.blob-stat-sub { font-size: 11px; color: var(--text-3); margin-top: 4px; line-height: 1.55; overflow-wrap: anywhere; }
@media (max-width: 1080px) { .blob-stats { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 700px) { .blob-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.blob-section { padding: 16px 18px; margin-bottom: 14px; }
.blob-nowrap-table th, .blob-nowrap-table td { white-space: nowrap; }
.blob-policy-table { min-width: 620px; }
.blob-policy-table th, .blob-policy-table td { padding: 9px 8px; }
.blob-policy-name { display: flex; align-items: center; }
.blob-list-table { min-width: 650px; }
.blob-list-table th, .blob-list-table td { padding: 9px 8px; }
.blob-detail-table { min-width: 820px; }
.blob-path { max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-left: 28px; }
.blob-sec-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; margin-bottom: 10px; }
.blob-sec-sub { font-size: 12px; color: var(--text-3); line-height: 1.65; margin-top: 4px; }
.blob-table-wrap { overflow-x: auto; margin: 0 -18px; padding: 0 18px; }
.blob-table-wrap .ac-table { min-width: 700px; }
.blob-mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11.5px; }
.blob-break { word-break: break-all; }
.blob-muted { color: var(--text-3); font-size: 11.5px; font-weight: 400; }
.blob-green { color: var(--success, #16a34a); }
.blob-warn { color: var(--warning, #d97706); }
.blob-warn-text { color: var(--warning, #d97706); font-size: 11px; margin-top: 2px; }
.blob-issue-tag { background: rgba(217, 119, 6, 0.14); color: var(--warning, #b45309); }
.blob-letter { display: inline-flex; align-items: center; justify-content: center; width: 22px; height: 22px; border-radius: 6px; margin-right: 6px; font-size: 12px; font-weight: 700; color: #fff; background: linear-gradient(135deg, var(--theme-1), var(--theme-2)); flex: none; }
.blob-letter.small { width: 18px; height: 18px; font-size: 10.5px; border-radius: 5px; margin-right: 5px; }
.blob-row-active td { background: var(--accent-weak) !important; }
.blob-empty { text-align: center; padding: 28px 16px; color: var(--text-3); font-size: 13px; }
.blob-toolbar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px; }
.blob-filters, .blob-ops { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.blob-input { background: var(--card); color: var(--text); border: 1px solid var(--stroke-b); border-radius: 7px; padding: 6px 9px; font-size: 12.5px; outline: none; }
.blob-input:focus { border-color: var(--theme-2); }
.blob-keyword { width: 230px; }
.blob-scope-note { margin: 10px 0 12px; }
.blob-verify { border: 1px solid var(--stroke-b); border-radius: 10px; padding: 12px 14px; margin: 10px 0 14px; background: var(--hover-b); }
.blob-verify.has-issues { border-color: rgba(217, 119, 6, 0.45); background: rgba(217, 119, 6, 0.07); }
.blob-verify-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 13px; }
.blob-list-head { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; margin: 4px 0 6px; }
.blob-state { display: inline-block; padding: 2px 8px; border-radius: 9px; font-size: 11.5px; white-space: nowrap; }
.blob-state.ok { background: rgba(22, 163, 74, 0.13); color: var(--success, #15803d); }
.blob-state.pending { background: rgba(217, 119, 6, 0.15); color: var(--warning, #b45309); }
.blob-pager { display: flex; align-items: center; justify-content: center; gap: 14px; padding-top: 12px; font-size: 12.5px; color: var(--text-3); }
.blob-detail { border-color: var(--theme-2); }
.blob-detail-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px 18px; margin-top: 10px; }
@media (max-width: 820px) { .blob-detail-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.blob-detail-kv { display: flex; flex-direction: column; gap: 3px; font-size: 12.5px; }
.blob-detail-kv > span { color: var(--text-3); font-size: 11.5px; }
.blob-detail-kv b { font-weight: 600; word-break: break-word; }
</style>