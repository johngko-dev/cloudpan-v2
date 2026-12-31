// 管理控制台的状态与业务逻辑（单例 composable）。
//
// 设计：ref 定义在模块作用域并具名导出 —— AdminConsole 是单实例应用（stores/apps.ts 未标 multi），
// 因此全站只有一份管理台状态，各页签/对话框组件直接 import 所需成员即可拿到同一批 ref，
// 不需要任何 props/emits 管道。生命周期（首次载入、轮询启停）仍由 AdminConsole.vue 负责。
import { ref, computed } from 'vue'
import { useSession } from '../../stores/session'
import { useAppState } from '../../stores/appstate'
import { useUiDialog, useToast } from '../../stores/dialog'
import {
  adminApi, appsApi,
  type AdminUser, type AdminPolicyRow, type AdminShare, type AdminUserShare, type GroupPolicyQuota, type StoragePathInfo,
  type UserGroup, type SysApp, type TaskItem, type AuditItem, type AdminActivity, type AdminNotification,
  type AccessMatrix, type AccessUserDetail
} from '../../api/modules'
// qrcode 无内置类型；其 @types/qrcode 依赖 @types/node 会污染浏览器端全局类型（setTimeout 等），
// 因此不安装类型包，仅在此局部忽略缺声明报错
// @ts-ignore
import QRCode from 'qrcode'
import { buildSettingsPayload, SECRET_SETTING_KEYS } from './settings_payload'
import { fmt, quotaModeOf, quotaModeToMB, type QuotaMode } from './format'

const session = useSession()
const appstate = useAppState()
const uiDlg = useUiDialog()
const toast = useToast()

// ---- 页签 ----
export const tab = ref('dash')
const edition = computed(() => dash.value?.edition || 'community')
export const isOfficialEdition = computed(() => edition.value === 'official')
export const tabs = computed<{ id: string; name: string; icon: string; badge?: string }[]>(() => {
  const list = [
    { id: 'dash', name: '仪表盘', icon: 'info' },
    { id: 'users', name: '用户管理', icon: 'user' },
    { id: 'groups', name: '用户组', icon: 'lock' },
    { id: 'policies', name: '存储策略', icon: 'drive' },
    { id: 'blobs', name: 'Blob 管理', icon: 'drive' },
    { id: 'shares', name: '分享审计', icon: 'share' },
    { id: 'usershares', name: '共享审计', icon: 'share2' },
    { id: 'tasks', name: '任务监控', icon: 'list' },
    { id: 'settings', name: '站点设置', icon: 'settings' },
    // 官方母程序（yun.johngko.com）不提供系统更新；仅 GitHub 公开免费版显示该系统更新页签
    ...(edition.value === 'official' ? [] : [{ id: 'update', name: '系统更新', icon: 'refresh' }]),
    { id: 'logs', name: '审计日志', icon: 'edit' },
    { id: 'notify', name: '通知记录', icon: 'bell' }
  ]
  return list
})

// ---- 数据（列表类用 api 层的契约类型；表单/三方形状保持宽松，与原实现一致）----
export const dash = ref<any>({})
export const activity = ref<AdminActivity>({ days: [], truncated: false })
export const activityMsg = ref('')
export async function loadActivity() {
  activityMsg.value = ''
  try { activity.value = await adminApi.activity() }
  catch (e: any) {
    activity.value = { days: [], truncated: false }
    activityMsg.value = e?.message || '趋势数据加载失败'
  }
}
export const users = ref<AdminUser[]>([])
export const groups = ref<UserGroup[]>([])
export const policies = ref<AdminPolicyRow[]>([])
export const allShares = ref<AdminShare[]>([])
// 站内用户共享审计（与外链分享审计并列）
export const allUserShares = ref<AdminUserShare[]>([])
export const userShareKw = ref('')
export const tasks = ref<TaskItem[]>([])
export const logs = ref<AuditItem[]>([])
export const logPage = ref(1)
export const logTotal = ref(0)
export const logKw = ref('')
// 通知行沿用宽松类型：后端该端点的 DTO 不含 userId，模板里有 `n.username || n.userId` 兜底
export const notifList = ref<AdminNotification[]>([])
export const notifPage = ref(1)
export const notifTotal = ref(0)
export const notifKw = ref('')
export const notifClearedOnly = ref(false)
export const notifAudience = ref('') // ''=全部 | user=仅本人 | admin=管理员专属
export const settings = ref<Record<string, string>>({})
// 敏感设置只写不回显：仅记录“是否已保存”和用户是否点了清除
export const settingsSecrets = ref<Record<string, boolean>>({})
export const settingsSecretClear = ref<Record<string, boolean>>({})
function applySettingsView(v: { values?: Record<string, string>; secrets?: Record<string, boolean> }) {
  settings.value = { ...(v.values || {}) }
  if (!settings.value.video_transcode) settings.value.video_transcode = 'off'
  settingsSecrets.value = { ...(v.secrets || {}) }
  settingsSecretClear.value = {}
  for (const k of SECRET_SETTING_KEYS) settings.value[k] = ''
}
export function toggleSecretClear(key: string) {
  settingsSecretClear.value = { ...settingsSecretClear.value, [key]: !settingsSecretClear.value[key] }
  if (settingsSecretClear.value[key]) settings.value[key] = ''
}
export function onSecretInput(key: string) {
  if (settings.value[key]) settingsSecretClear.value = { ...settingsSecretClear.value, [key]: false }
}
// 系统功能清单（应用权限 UI 数据源）

export const appDefs = ref<SysApp[]>([])
// v2.6.7 统一权限矩阵：核心功能 + 应用中心插件 + 存储策略 + 用户组/用户有效权限
export const accessMatrix = ref<AccessMatrix>({ core: [], plugins: [], policies: [], groups: [], users: [] })
export async function loadAccessMatrix(): Promise<boolean> {
  try {
    accessMatrix.value = await adminApi.accessMatrix()
    return true
  } catch (e) {
    console.warn('加载权限矩阵失败', e)
    /* 网络异常时不回落到默认全选，保持空矩阵 fail-closed */
    return false
  }
}

// ---- 系统资源监控（3s 轮询，仅仪表盘页激活时）----
export const sys = ref<any>(null)
export const sysMsg = ref('')
let sysTimer: number | undefined
const sysOn = computed(() => appstate.isOn('system_monitor'))
async function loadSys() {
  if (!sysOn.value) { sys.value = null; sysMsg.value = '系统监控已被管理员停用（应用中心可开启）'; return }
  try {
    sys.value = await adminApi.system()
    sysMsg.value = ''
  } catch (e: any) {
    if (e?.code === 403 || /停用/.test(e?.message || '')) { sys.value = null; sysMsg.value = '系统监控已被管理员停用' }
    else sys.value = null
  }
}
export function startSysPoll() {
  stopSysPoll()
  loadSys()
  sysTimer = window.setInterval(loadSys, 3000)
}
export function stopSysPoll() {
  if (sysTimer) { clearInterval(sysTimer); sysTimer = undefined }
}

// ---- 系统更新（仅公开免费版；二进制版下载发布包 / 源码版下载源码包本地重建）----
export const updStatus = ref<any>({ current: '', status: 'idle', progress: 0, received: 0, total: 0, speed: 0, msg: '', error: '', target: '', mode: '' })
export const updInfo = ref<any>({})
export const updHistory = ref<any[]>([])
export const updChecking = ref(false)
let updTimer: number | undefined
const UPD_ACTIVE = ['downloading', 'building', 'applying', 'healthcheck']
export const updBusy = computed(() => UPD_ACTIVE.includes(updStatus.value.status))
export const updMsgText = computed(() => {
  const s = updStatus.value
  if (s.msg) return s.msg
  if (s.status === 'downloading') return '下载中…'
  if (s.status === 'building') return '正在构建源码版（前端 + 后端），构建期间服务仍可访问…'
  if (s.status === 'applying') return '正在停止服务并应用新版本…'
  if (s.status === 'healthcheck') return '正在启动并检查健康状态…'
  return ''
})
export async function loadUpdStatus() {
  try { updStatus.value = await adminApi.updateStatus() } catch { /* ignore */ }
}
export async function loadUpdHistory() {
  try { updHistory.value = await adminApi.updateHistory() } catch { /* ignore */ }
}
export async function checkUpdate() {
  updChecking.value = true
  try {
    updInfo.value = await adminApi.updateCheck()
    if (updBusy.value) startUpdPoll()
  } catch (e: any) {
    toast.error('检查更新失败：' + (e.message || ''))
  } finally {
    updChecking.value = false
  }
}
export async function startUpdate() {
  const modeText = updInfo.value?.mode === 'source' ? '下载源码包并在本机重新构建（保留 env.local 与数据）' : '下载对应平台的二进制发布包'
  if (!(await uiDlg.confirm('开始系统更新', `将${modeText}，校验 SHA256 后停止服务、备份、应用并启动健康检查；失败会自动回滚。更新期间服务会短暂重启，继续？`, { okText: '开始更新' }))) return
  try {
    await adminApi.updateStart()
    await loadUpdStatus()
    startUpdPoll()
  } catch (e: any) {
    toast.error('启动更新失败：' + (e.message || ''))
  }
}
export function startUpdPoll() {
  stopUpdPoll()
  loadUpdStatus()
  updTimer = window.setInterval(async () => {
    await loadUpdStatus()
    const st = updStatus.value.status
    if (!UPD_ACTIVE.includes(st)) {
      stopUpdPoll()
      await loadUpdHistory()
      try { await session.loadSite() } catch { /* ignore */ }
      if (st === 'success') {
        toast.success('系统已更新到 ' + (updStatus.value.target || '新版本'))
        checkUpdate()
      } else if (st === 'rolled_back' || st === 'failed') {
        toast.error(updStatus.value.error || updStatus.value.msg || '更新失败')
      }
    }
  }, 2000)
}
export function stopUpdPoll() {
  if (updTimer) { clearInterval(updTimer); updTimer = undefined }
}
export async function saveUpdSource() {
  try {
    // update_proxy 属敏感设置：留空表示保持原值（不下发），点“清除”才提交空串
    const payload: Record<string, string> = {}
    if (settingsSecretClear.value.update_proxy) payload.update_proxy = ''
    else if ((settings.value.update_proxy || '').trim()) payload.update_proxy = settings.value.update_proxy.trim()
    const view = await adminApi.settingsSet(payload)
    applySettingsView(view)
    toast.success('下载代理设置已保存')
  } catch (e: any) {
    toast.error('保存失败：' + (e.message || ''))
  }
}

// ---- 用户对话框 / 配额 / 权限 ----
export const userShow = ref(false)
export const userForm = ref<any>({})
export const emptyUser = { username: '', password: '', nickname: '', role: 'user', groupId: 0 }
// 用户配额覆盖：-1 随组 / 0 不限量 / >0 专属上限(MB)
export const quotaShow = ref(false)
export const quotaUser = ref<AdminUser | null>(null)
export const quotaMode = ref<QuotaMode>('group')
export const quotaCustom = ref(1024)
export function groupQuotaMB(id?: number) { return groups.value.find(g => g.id === id)?.quotaMB ?? 0 }
export function openQuota(u: AdminUser) {
  quotaUser.value = u
  quotaMode.value = quotaModeOf(u)
  if (u.quotaMB > 0) quotaCustom.value = u.quotaMB
  quotaShow.value = true
}
export async function saveQuota() {
  const u = quotaUser.value
  if (!u) return
  const mb = quotaModeToMB(quotaMode.value, quotaCustom.value)
  try { await adminApi.userUpdate(u.id, { quotaMB: mb }); quotaShow.value = false; toast.success('配额已更新'); await loadAll() } catch (e: any) { toast.error(e.message) }
}
// 用户个人例外：继承用户组 / 管理员单独允许 / 个人禁用（同一应用不可同时允许与禁用）
export const permShow = ref(false)
export const permUser = ref<AdminUser | null>(null)
export const permDetail = ref<AccessUserDetail | null>(null)
export const permGrants = ref<string[]>([])
export const permDenies = ref<string[]>([])
export const permTab = ref<'core' | 'plugin'>('core')
export function openPerms(u: AdminUser) {
  permUser.value = u
  permDetail.value = accessMatrix.value.users.find(x => x.userId === u.id) || null
  permGrants.value = [...(permDetail.value?.grants || [])]
  permDenies.value = [...(permDetail.value?.denies || [])]
  permTab.value = 'core'
  permShow.value = true
  // 打开时拉取最新来源与有效权限
  adminApi.userAccessDetail(u.id).then(d => { permDetail.value = d }).catch(() => {})
}
export function permMode(aid: string): 'inherit' | 'allow' | 'deny' {
  if (permDenies.value.includes(aid)) return 'deny'
  if (permGrants.value.includes(aid)) return 'allow'
  return 'inherit'
}
export function setPerm(aid: string, mode: 'inherit' | 'allow' | 'deny') {
  permGrants.value = permGrants.value.filter(x => x !== aid)
  permDenies.value = permDenies.value.filter(x => x !== aid)
  if (mode === 'allow') permGrants.value = [...permGrants.value, aid]
  if (mode === 'deny') permDenies.value = [...permDenies.value, aid]
}
export const savingPerms = ref(false)
export async function savePerms() {
  const u = permUser.value
  if (!u || savingPerms.value) return
  savingPerms.value = true
  try {
    await adminApi.userAccessSave(u.id, { grants: permGrants.value, denies: permDenies.value })
    permShow.value = false
    toast.success('权限已更新并立即生效')
    await loadAll()
  } catch (e: any) { toast.error(e.message) } finally { savingPerms.value = false }
}

// ---- 存储策略对话框 ----
export const policyShow = ref(false)
export const editPolicy = ref<any>({})
export const emptyPolicy = { type: 'local', name: '', letter: '', rootPath: '', quotaGB: 0 }
export const storageInfo = ref<StoragePathInfo | null>(null)
export const policyPathTouched = ref(false)
export const pOpts = ref<Record<string, string>>({})
export const policySecretSet = ref<string[]>([])
export const authMsg = ref('')

// ---- 页签切换与载入 ----
export function switchTab(id: string) {
  tab.value = id
  if (id === 'tasks') loadTasks()
  if (id === 'notify') loadNotif()
  if (id === 'update') {
    if (isOfficialEdition.value) return
    loadUpdStatus(); loadUpdHistory()
    loadUpdStatus().then(() => { if (UPD_ACTIVE.includes(updStatus.value.status)) startUpdPoll() })
  } else stopUpdPoll()
  if (id === 'dash') startSysPoll(); else stopSysPoll()
}

// 管理列表截断提示：分页拉取超过上限时在 UsersTab/SharesTab/UserSharesTab 顶部显示
export const listTruncNote = ref('')

// 管理列表分页拉全：后端 PageOut 带 total，按页取到取完为止（最多 20 页防大表失控）。
// 修复（2026-12-14）：此前只取第一页（100/200 条）且无提示，超出即静默截断。
async function fetchPaged<T>(fn: (page: number, size: number) => Promise<{ items: T[]; total: number }>, size = 100): Promise<T[]> {
  const out: T[] = []
  for (let p = 1; p <= 20; p++) {
    const d = await fn(p, size)
    out.push(...d.items)
    if (!d.items.length || out.length >= d.total) return out
  }
  listTruncNote.value = `列表过长，仅加载前 ${out.length} 条（可用搜索缩小范围）`
  return out
}

// 单飞合并：保存/操作后多处都会触发 loadAll（9 路并发 GET），
// 远端 DB 慢时连点保存会打出多倍重复请求、界面数据反复回跳——同一时刻只允许一轮
let loadAllInflight: Promise<void> | null = null
export async function loadAll() {
  if (loadAllInflight) return loadAllInflight
  loadAllInflight = (async () => {
    try {
      listTruncNote.value = ''
      dash.value = await adminApi.dashboard()
      await loadActivity()
      users.value = await fetchPaged((p, s) => adminApi.users(p, s))
      groups.value = await adminApi.groups()
      await loadAccessMatrix()
      appDefs.value = await appsApi.list()
      policies.value = await adminApi.policies()
      applySettingsView(await adminApi.settings())
      allShares.value = await fetchPaged((p, s) => adminApi.shares(p, s))
      allUserShares.value = await fetchPaged((p, s) => adminApi.userShares(p, s))
      tasks.value = await adminApi.tasks()
      await loadLogs()
    } catch (e: any) { console.warn(e) }
  })().finally(() => { loadAllInflight = null })
  return loadAllInflight
}
export async function loadTasks() { try { tasks.value = await adminApi.tasks() } catch { /* ignore */ } }
export async function loadLogs() {
  try {
    const d = await adminApi.logs(logPage.value, 20, logKw.value.trim())
    logs.value = d.items
    logTotal.value = d.total
  } catch { /* ignore */ }
}
export async function loadNotif() {
  try {
    const d = await adminApi.notifications(notifPage.value, 20, notifKw.value.trim(), notifClearedOnly.value, notifAudience.value)
    notifList.value = d.items
    notifTotal.value = d.total
  } catch { /* ignore */ }
}
export function exportLogs() {
  window.open(adminApi.logsExport(logKw.value.trim()), '_blank')
}

// id 允许缺省：配额对话框里传的是 quotaUser?.groupId（可能为 undefined），此时返回 undefined 渲染空白
// —— 与拆分前一致（原实现同样如此，只是非严格模式下 TS 不报错）
export function groupName(id?: number) { return groups.value.find(g => g.id === id)?.name || id }

// ---- 用户增删改 ----
export async function createUser() {
  try { await adminApi.userCreate(userForm.value); userShow.value = false; await loadAll() } catch (e: any) { toast.error(e.message) }
}
export async function toggleUser(u: AdminUser) {
  try { await adminApi.userUpdate(u.id, { disabled: !u.disabled }); loadAll() } catch (e: any) { toast.error(e.message) }
}
export async function resetPwd(u: AdminUser) {
  const pwd = await uiDlg.prompt(`重置 ${u.username} 的密码`, '', '重置', { inputType: 'password', message: '请输入新密码（至少 6 位）' })
  if (!pwd) return
  try { await adminApi.userResetPwd(u.id, pwd); toast.success('密码已重置') } catch (e: any) { toast.error(e.message) }
}
export async function delUser(u: AdminUser) {
  if (!(await uiDlg.confirm('删除用户', `确定删除用户 ${u.username}？其登录将立即失效。`, { danger: true, okText: '删除' }))) return
  try { await adminApi.userDelete(u.id); loadAll() } catch (e: any) { toast.error(e.message) }
}


// ---- 用户组对话框（基础信息 + 显式权限矩阵；默认全部不授权）----
export const groupShow = ref(false)
export const editGroup = ref<any>({})
export const groupTab = ref<'basic' | 'access'>('basic')
export const emptyGroup = { name: '', quotaMB: 10240, allowShare: true, allowWebdav: true, allowArchive: true, allowOffline: false, shareAllowDownload: true, readOnly: false, downloadSpeedKB: 0, recycleRetentionDays: 0, keepVersions: 10, versionRetentionDays: 0, isDefault: false, remark: '', core: [], plugins: [], policyIds: [], policyQuotas: [] }
export const savingGroup = ref(false)
export async function saveGroup() {
  if (savingGroup.value) return
  savingGroup.value = true
  try {
    const payload = { ...editGroup.value }
    const saved: any = await adminApi.groupSave(payload)
    const gid = saved?.id || payload.id
    if (gid) {
      const ids = [...(editGroup.value.policyIds || [])].map(Number)
      const quotas: GroupPolicyQuota[] = (editGroup.value.policyQuotas || [])
        .map((q: any) => ({ policyId: Number(q.policyId), mode: q.mode || 'default', bytes: Math.max(0, Math.floor(Number(q.bytes) || 0)) }))
        .filter((q: GroupPolicyQuota) => ids.includes(q.policyId))
      await adminApi.groupAccessSave(gid, {
        core: [...(editGroup.value.core || [])],
        plugins: [...(editGroup.value.plugins || [])],
        policyIds: ids,
        policyQuotas: quotas
      })
    }
    groupShow.value = false
    toast.success('已保存，权限立即生效')
    await loadAll()
  } catch (e: any) { toast.error(e.message) } finally { savingGroup.value = false }
}

// ---- 用户组 ----
export function openNewUser() {
  const defaultGid = groups.value.find(g => g.isDefault)?.id || groups.value[0]?.id || 0
  userForm.value = { ...emptyUser, groupId: defaultGid }
  userShow.value = true
}
export function openNewGroup() {
  editGroup.value = JSON.parse(JSON.stringify({ ...emptyGroup, core: [], plugins: [], policyIds: [], policyQuotas: [] }))
  groupTab.value = 'basic'
  groupShow.value = true
}
// 编辑用深拷贝：权限勾选直接改副本，保存前不影响列表与用户有效权限
export async function openEditGroup(g: UserGroup) {
  // 打开前刷新权限矩阵，确保用户组有效权限、全部插件与存储盘都是最新值；
  // 加载失败时不展示误导性的全 0 对话框。
  if (!(await loadAccessMatrix())) {
    toast.error('权限数据加载失败，请刷新页面后重试')
    return
  }
  const mg = accessMatrix.value.groups.find(x => x.id === g.id)
  editGroup.value = JSON.parse(JSON.stringify({
    ...g,
    core: mg?.core ? [...mg.core] : [],
    plugins: mg?.plugins ? [...mg.plugins] : [],
    policyIds: mg?.policyIds ? [...mg.policyIds] : [],
    policyQuotas: mg?.policyQuotas ? JSON.parse(JSON.stringify(mg.policyQuotas)) : (g.policyQuotas ? JSON.parse(JSON.stringify(g.policyQuotas)) : [])
  }))
  groupTab.value = 'basic'
  groupShow.value = true
}
export function toggleGroupCore(key: string, checked: boolean) {
  const cur = new Set<string>(editGroup.value.core || [])
  if (checked) cur.add(key); else cur.delete(key)
  editGroup.value.core = [...cur]
}
export function toggleGroupPlugin(id: string, checked: boolean) {
  const cur = new Set<string>(editGroup.value.plugins || [])
  if (checked) cur.add(id); else cur.delete(id)
  editGroup.value.plugins = [...cur]
}
export function toggleGroupPolicy(pid: number, checked: boolean) {
  const cur = new Set<number>((editGroup.value.policyIds || []).map(Number))
  if (checked) cur.add(pid); else cur.delete(pid)
  editGroup.value.policyIds = [...cur].sort((a, b) => a - b)
}
export function bulkGroupAccess(kind: 'core' | 'plugin' | 'policy', action: 'all' | 'none') {
  if (kind === 'core') {
    editGroup.value.core = action === 'all' ? accessMatrix.value.core.filter(x => x.enabled).map(x => x.key) : []
  } else if (kind === 'plugin') {
    editGroup.value.plugins = action === 'all' ? accessMatrix.value.plugins.filter(x => x.installed).map(x => x.appId) : []
  } else {
    editGroup.value.policyIds = action === 'all' ? accessMatrix.value.policies.filter(x => x.status !== 'disabled').map(x => x.id) : []
  }
}
// 用户组按存储盘配额：inherit=跟随组默认单盘配额 / unlimited=该盘不限 / limited=该盘自定义 GB
export function groupPolicyQuotaOf(pid: number): GroupPolicyQuota {
  const hit = (editGroup.value.policyQuotas || []).find((q: GroupPolicyQuota) => Number(q.policyId) === Number(pid))
  return hit ? { policyId: Number(pid), mode: hit.mode || 'default', bytes: Number(hit.bytes) || 0 } : { policyId: Number(pid), mode: 'default', bytes: 0 }
}
function upsertGroupPolicyQuota(pid: number, patch: Partial<GroupPolicyQuota>) {
  const cur: GroupPolicyQuota[] = Array.isArray(editGroup.value.policyQuotas) ? [...editGroup.value.policyQuotas] : []
  const idx = cur.findIndex((q: GroupPolicyQuota) => Number(q.policyId) === Number(pid))
  const base = idx >= 0 ? { ...cur[idx] } : { policyId: Number(pid), mode: 'default' as const, bytes: 0 }
  const next = { ...base, ...patch, policyId: Number(pid) }
  if (idx >= 0) cur[idx] = next; else cur.push(next)
  editGroup.value.policyQuotas = cur
}
export function groupPolicyQuotaMode(pid: number): GroupPolicyQuota['mode'] { return groupPolicyQuotaOf(pid).mode }
export function setGroupPolicyQuotaMode(pid: number, mode: string) {
  const m = (mode === 'unlimited' || mode === 'limited') ? mode : 'default'
  const cur = groupPolicyQuotaOf(pid)
  // 切到「本盘自定义上限」时若尚未填过值，默认 1GB，避免界面显示 1 但提交 0 被后端拒绝
  const bytes = m === 'limited' && !(cur.bytes > 0) ? (1 << 30) : cur.bytes
  upsertGroupPolicyQuota(pid, { mode: m as GroupPolicyQuota['mode'], bytes })
}
export function groupPolicyQuotaGB(pid: number): number {
  const q = groupPolicyQuotaOf(pid)
  return q.bytes > 0 ? Number((q.bytes / (1 << 30)).toFixed(4)) : 1
}
export function setGroupPolicyQuotaGB(pid: number, value: number) {
  const gb = Number(value)
  upsertGroupPolicyQuota(pid, { mode: 'limited', bytes: gb > 0 ? Math.round(gb * (1 << 30)) : 0 })
}
export function groupPolicyQuotaSummary(g: { policyQuotas?: GroupPolicyQuota[] }): string {
  const list = (g.policyQuotas || []).filter(q => q.mode !== 'default')
  if (!list.length) return ''
  return list.map(q => {
    const p = policies.value.find((x: any) => Number(x.id) === Number(q.policyId))
    const name = p ? `${p.letter}: ${p.name}` : `#${q.policyId}`
    return `${name} ${q.mode === 'unlimited' ? '不限' : fmtGBOrMB(q.bytes)}`
  }).join('；')
}
function fmtGBOrMB(bytes: number): string {
  if (!bytes || bytes <= 0) return '0'
  if (bytes >= (1 << 30)) return `${Number((bytes / (1 << 30)).toFixed(2))} GB`
  return `${Math.round(bytes / (1 << 20))} MB`
}
export async function delGroup(g: UserGroup) {
  if (!(await uiDlg.confirm('删除用户组', `删除用户组 ${g.name}？`, { danger: true, okText: '删除' }))) return
  try { await adminApi.groupDelete(g.id); loadAll() } catch (e: any) { toast.error(e.message) }
}

// ---- 存储策略 ----
export async function editPolicyRow(p: AdminPolicyRow) {
  editPolicy.value = {
    id: p.id, name: p.name, letter: p.letter, type: p.type, rootPath: p.rootPath,
    quotaGB: p.quotaBytes > 0 ? p.quotaBytes / (1 << 30) : 0
  }
  pOpts.value = { ...(p.options || {}) }
  policySecretSet.value = [...(p.secretOptions || [])]
  policyPathTouched.value = true
  stopQr()
  policyShow.value = true
  if (p.type === 'local') loadPolicyStorageInfo(p.letter)
}
function nextPolicyLetter(): string {
  const used = new Set((policies.value || []).map((p: AdminPolicyRow) => String(p.letter || '').toUpperCase()))
  for (const ch of 'CDEFGHIJKLMNOPQRSTUVWXYZAB') if (!used.has(ch)) return ch
  return 'X'
}
export function policyDefaultRoot(letter: string): string {
  const info = storageInfo.value
  if (!info) return ''
  const safe = String(letter || '').trim().toLowerCase().replace(/[^a-z0-9_-]/g, '').slice(0, 16) || 'c'
  return info.storageRoot.replace(/[\\/]+$/, '') + info.separator + safe
}
export async function loadPolicyStorageInfo(letter: string): Promise<StoragePathInfo | null> {
  try {
    const info = await adminApi.storagePaths(letter || 'C')
    storageInfo.value = info
    if (!editPolicy.value.id && !policyPathTouched.value) editPolicy.value.rootPath = policyDefaultRoot(editPolicy.value.letter || letter)
    return info
  } catch (e: any) {
    storageInfo.value = null
    return null
  }
}
export async function newPolicy() {
  const letter = nextPolicyLetter()
  storageInfo.value = null
  policyPathTouched.value = false
  editPolicy.value = { ...emptyPolicy, letter, rootPath: '' }
  pOpts.value = {}
  policySecretSet.value = []
  stopQr()
  policyShow.value = true
  await loadPolicyStorageInfo(letter)
}
export function onPolicyLetterChange() {
  if (!editPolicy.value.id && !policyPathTouched.value && storageInfo.value) {
    editPolicy.value.rootPath = policyDefaultRoot(editPolicy.value.letter)
  }
}
export function resetPolicyRootToDefault() {
  policyPathTouched.value = false
  if (storageInfo.value) editPolicy.value.rootPath = policyDefaultRoot(editPolicy.value.letter)
}
export async function checkPolicy(p: AdminPolicyRow) {
  try {
    const { get } = await import('../../api/http')
    const st = await get<{ ok: boolean; msg?: string; used?: number; total?: number }>(`/cloud/status?policyId=${p.id}`)
    if (st.ok) {
      // 本地策略无配额信息：直接展示 msg（"本地存储"），避免出现"已用 -"
      const detail = st.used || st.total
        ? `已用 ${fmt(st.used || 0)}${st.total ? ' / 总量 ' + fmt(st.total) : ''}`
        : (st.msg || '正常')
      await uiDlg.alert('测通结果', `连通正常！${detail}`)
    } else await uiDlg.alert('测通失败', st.msg || '未知错误')
  } catch (e: any) { toast.error(e.message) }
}
export async function togglePolicy(p: AdminPolicyRow) {
  try { await adminApi.policyToggle(p.id, p.status === 'disabled' ? 'active' : 'disabled'); loadAll() } catch (e: any) { toast.error(e.message) }
}
export async function delPolicy(p: AdminPolicyRow) {
  if (!(await uiDlg.confirm('卸载存储策略', `卸载存储 ${p.name}？（不会删除磁盘上的文件）`, { danger: true, okText: '卸载' }))) return
  try { await adminApi.policyDelete(p.id); loadAll() } catch (e: any) { toast.error(e.message) }
}
export async function savePolicy(silent = false) {
  const d: any = { ...editPolicy.value, options: pOpts.value }
  if (editPolicy.value.id) await adminApi.policyUpdate(editPolicy.value.id, d)
  else {
    const p = await adminApi.policyCreate(d)
    editPolicy.value.id = p.id
  }
  if (!silent) { closePolicy(); loadAll() }
}
export async function createPolicy() {
  try {
    if (editPolicy.value.type === 'aliyun') {
      const mode = (pOpts.value.auth_mode || ((pOpts.value.client_id && policySecretSet.value.includes('client_secret')) ? 'direct' : 'public')).trim()
      if (mode === 'public') {
        if (!pOpts.value.refresh_token?.trim() && !policySecretSet.value.includes('refresh_token')) {
          toast.error('请填写阿里云盘 refresh_token（可用 AList/OpenList 扫码授权获取）')
          return
        }
      } else {
        if (!pOpts.value.client_id?.trim()) { toast.error('请填写 ClientID'); return }
        if (!pOpts.value.client_secret?.trim() && !policySecretSet.value.includes('client_secret')) { toast.error('请填写 ClientSecret'); return }
        if (!pOpts.value.refresh_token?.trim() && !policySecretSet.value.includes('refresh_token')) { toast.error('请先扫码授权或填写 refresh_token'); return }
      }
    }
    await savePolicy()
  } catch (e: any) { toast.error(e.message) }
}

// ---- 云盘扫码绑定：渲染厂商授权页二维码（带签名 state），轮询 /cloud/status 直到回调完成 ----
export const qrUrl = ref('')
export const qrImg = ref('')
let authPoll: ReturnType<typeof setInterval> | null = null

export async function startAuth(codeMode = false) {
  authMsg.value = ''
  qrImg.value = ''
  stopAuthPoll()
  try {
    const { get, post } = await import('../../api/http')
    if (editPolicy.value.type === 'aliyun') {
      const mode = (pOpts.value.auth_mode || ((pOpts.value.client_id && policySecretSet.value.includes('client_secret')) ? 'direct' : 'public')).trim()
      if (mode !== 'public') {
        if (!pOpts.value.client_id?.trim()) { authMsg.value = '请先填写 ClientID'; return }
        if (!pOpts.value.client_secret?.trim() && !policySecretSet.value.includes('client_secret')) { authMsg.value = '请先填写 ClientSecret'; return }
      }
    }
    await savePolicy(true)
    // codeMode：手机完全不可达本站时的回退——oob 授权页直接显示授权码，人工粘贴
    const r = await get<{ url: string; qrImage?: string; mode: string; state?: string; tip?: string }>(`/cloud/auth-url?policyId=${editPolicy.value.id}${codeMode ? '&mode=code' : ''}`)
    if (!r.url) { authMsg.value = '该类型无需跳转授权'; return }
    if (r.mode === 'qr' && !codeMode) {
      // 扫码绑定：公共授权由后端向 OpenList 申请阿里云盘扫码二维码并轮询（qrImage 为官方二维码图片，直接展示）；
      // 自建应用直连则二维码为厂商授权页地址（redirect 回 /api/cloud/callback），手机扫码→授权→自动回填
      qrUrl.value = r.url
      qrImg.value = r.qrImage || await QRCode.toDataURL(r.url, { width: 180, margin: 1, errorCorrectionLevel: 'M' })
      authMsg.value = r.tip || '正在等待扫码授权… 请用手机系统相机或浏览器扫码打开授权页并确认授权（手机需能访问本站「公开地址」）。'
      pollAuth(r.state || '')
    } else {
      // 回退：授权码粘贴模式（站点公开地址不可达时使用）
      window.open(r.url, '_blank')
      const code = prompt('完成授权登录后，把页面上的授权码(code)粘贴到这里：')
      if (!code) return
      await post('/cloud/exchange', { policyId: editPolicy.value.id, type: editPolicy.value.type, code })
      authMsg.value = '授权成功！'
      await refreshPolicySecrets()
      loadAll()
    }
  } catch (e: any) { authMsg.value = e.message }
}
function pollAuth(state: string) {
  stopAuthPoll()
  if (!state) { authMsg.value = '授权会话创建失败，请重试'; return }
  authPoll = setInterval(async () => {
    try {
      const { get } = await import('../../api/http')
      // 只看本次授权会话状态，不再用旧 token 的 /cloud/status 判定（编辑已有策略会被误判成功）
      const st = await get<{ ok: boolean; pending?: boolean; msg?: string }>(`/cloud/auth-status?policyId=${editPolicy.value.id}&state=${encodeURIComponent(state)}`)
      if (st.ok) {
        stopAuthPoll()
        qrImg.value = ''
        authMsg.value = '授权成功！'
        // 拉取最新脱敏 options 与已设置标记（token 不回显）
        await refreshPolicySecrets()
        toast.success('云盘绑定成功')
        loadAll()
        return
      }
      if (st.pending) {
        if (st.msg) authMsg.value = st.msg
        return
      }
      if (!st.pending) {
        stopAuthPoll()
        authMsg.value = st.msg || '授权失败，请重新发起'
      }
    } catch { /* 轮询中的网络抖动忽略 */ }
  }, 2500)
}
async function refreshPolicySecrets() {
  try {
    const { get } = await import('../../api/http')
    const list = await get<AdminPolicyRow[]>('/admin/policies')
    const p = (list || []).find((x: AdminPolicyRow) => x.id === editPolicy.value.id)
    if (p) {
      pOpts.value = { ...(p.options || {}) }
      policySecretSet.value = [...(p.secretOptions || [])]
    }
  } catch { /* 忽略 */ }
}
export function stopAuthPoll() { if (authPoll) { clearInterval(authPoll); authPoll = null } }
export function stopQr() { stopAuthPoll(); qrImg.value = ''; authMsg.value = '' }
export function closePolicy() { stopQr(); policyShow.value = false }

// ---- 转码探测 / 站点设置 / ONLYOFFICE ----
export const tcProbing = ref(false)
export const tcInfo = ref('')
export async function probeTranscode() {
  tcProbing.value = true
  try {
    const r = await adminApi.transcodeProbe()
    tcInfo.value = r.ffmpeg
      ? `ffmpeg ${r.version}｜可用编码器: ${r.working.length ? r.working.join(', ') : '无'}`
      : '未检测到 ffmpeg'
  } catch (e: any) { tcInfo.value = '检测失败: ' + (e.message || e) }
  finally { tcProbing.value = false }
}
export const smtpTesting = ref(false)
export const smtpTestTo = ref('')
export const smtpTestResult = ref('')
export const smtpTestError = ref(false)
export async function smtpSendTest() {
  smtpTesting.value = true; smtpTestResult.value = ''; smtpTestError.value = false
  try {
    // 先保存当前编辑中的 SMTP 配置再测试，避免“填了但没保存”导致测到旧配置
    const payload = buildSettingsPayload(settings.value, settingsSecretClear.value)
    const view = await adminApi.settingsSet(payload)
    applySettingsView(view)
    const r = await adminApi.smtpTest(smtpTestTo.value.trim())
    smtpTestResult.value = r.message || '测试邮件已发送'
  } catch (e: any) {
    smtpTestError.value = true
    smtpTestResult.value = e.message || '测试邮件发送失败'
  } finally { smtpTesting.value = false }
}
export async function saveSettings() {
  try {
    const payload = buildSettingsPayload(settings.value, settingsSecretClear.value)
    const view = await adminApi.settingsSet(payload)
    applySettingsView(view)
    await session.loadSite()
    toast.success('设置已保存')
  } catch (e: any) { toast.error(e.message) }
}
// ---- 分享 / 站内共享审计 ----
export async function adminDelShare(s: AdminShare) {
  if (!(await uiDlg.confirm('取消分享', `取消分享「${s.name}」？外链将立即失效。`, { danger: true, okText: '取消分享' }))) return
  try { await adminApi.shareDelete(s.id); loadAll() } catch (e: any) { toast.error(e.message) }
}
export async function loadUserShares() {
  try {
    allUserShares.value = await fetchPaged((p, s) => adminApi.userShares(p, s, userShareKw.value.trim()))
  } catch (e: any) { toast.error(e.message) }
}
export async function adminDelUserShare(s: AdminUserShare) {
  if (!(await uiDlg.confirm('取消共享', `取消共享「${s.name}」给 ${s.targetName}？对方将立即无法再访问该目录。`, { danger: true, okText: '取消共享' }))) return
  try { await adminApi.userShareDelete(s.id); loadUserShares() } catch (e: any) { toast.error(e.message) }
}

/** 管理台每次挂载前清空上一会话的全站数据，避免同浏览器切换账号时残留任何管理台列表。 */
export function resetAdminData() {
  tab.value = 'dash'
  dash.value = {}
  activity.value = { days: [], truncated: false }
  activityMsg.value = ''
  users.value = []
  groups.value = []
  policies.value = []
  allShares.value = []
  allUserShares.value = []
  userShareKw.value = ''
  tasks.value = []
  logs.value = []
  logPage.value = 1
  logTotal.value = 0
  logKw.value = ''
  notifList.value = []
  notifPage.value = 1
  notifTotal.value = 0
  notifKw.value = ''
  notifClearedOnly.value = false
  notifAudience.value = ''
  settings.value = {}
  settingsSecrets.value = {}
  settingsSecretClear.value = {}
  appDefs.value = []
  accessMatrix.value = { core: [], plugins: [], policies: [], groups: [], users: [] }
  sys.value = null
  sysMsg.value = ''
  updStatus.value = { current: '', status: 'idle', progress: 0, received: 0, total: 0, speed: 0, msg: '', error: '', target: '', mode: '' }
  updInfo.value = {}
  updHistory.value = []
  listTruncNote.value = ''
  storageInfo.value = null
  qrUrl.value = ''
  qrImg.value = ''
  tcInfo.value = ''
  userShow.value = false
  quotaShow.value = false
  quotaUser.value = null
  permShow.value = false
  permUser.value = null
  permDetail.value = null
  policyShow.value = false
  groupShow.value = false
}

