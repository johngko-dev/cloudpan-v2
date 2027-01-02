<template>
  <div class="app-root ac-root">
    <div class="app-toolbar ac-top">
      <div class="ac-title"><span class="ac-title-ico">◆</span> 应用中心</div>
      <div class="ac-tabs">
        <button v-if="isAdmin" class="ac-tab" :class="{ on: tab === 'store' }" @click="tab = 'store'">云端商店</button>
        <button class="ac-tab" :class="{ on: tab === 'installed' }" @click="tab = 'installed'">已安装 <span class="ac-count">{{ installedCount }}</span></button>
        <button v-if="isAdmin" class="ac-tab" :class="{ on: tab === 'features' }" @click="tab = 'features'">功能权限</button>
      </div>
      <span style="flex: 1"></span>
      <input v-if="tab !== 'features'" class="input ac-search" placeholder="搜索应用名称或功能…" v-model="kw" />
      <button v-if="isAdmin && tab !== 'features'" class="btn ac-refresh" :disabled="loading" @click="refresh(true)" title="从官方商店重新获取目录">{{ loading ? '同步中…' : '刷新商店' }}</button>
    </div>

    <div v-if="tab === 'store' || tab === 'installed'" class="ac-body">
      <div class="ac-store-banner">
        <div>
          <div class="ac-banner-title">CloudPan 官方应用商店</div>
          <div class="ac-banner-sub">
            核心仅保留文件管理与桌面基础；白板、CAD、浏览器、终端、Office 编辑器等可选应用均由独立签名包按需安装
          </div>
          <div v-if="isAdmin && mobileOnlyCount > 0" class="ac-banner-hint">
            其中 {{ mobileOnlyCount }} 个仅手机端可用（桌面端不显示入口，不计入桌面运行应用）
          </div>
          <div class="ac-banner-url">{{ storeUrl || 'https://yun.johngko.com/appstore/v1' }}</div>
        </div>
        <div class="ac-banner-stats" v-if="isAdmin">
          <div><b>{{ totalCount }}</b><span>商店应用</span></div>
          <div><b>{{ installedCount }}</b><span>已安装</span></div>
          <div><b>{{ uninstalledCount }}</b><span>未安装</span></div>
          <div><b>{{ updateCount }}</b><span>可更新</span></div>
        </div>
        <div class="ac-banner-stats" v-else>
          <div><b>{{ installedCount }}</b><span>已安装可用</span></div>
        </div>
      </div>

      <div v-if="isAdmin && tab === 'store'" class="ac-filters">
        <button v-for="f in filterTabs" :key="f.key" class="ac-filter" :class="{ on: filter === f.key }" @click="filter = f.key">
          {{ f.label }} <span>{{ f.count }}</span>
        </button>
      </div>

      <div v-if="!isAdmin" class="ac-note">普通用户为只读视图：应用由管理员在「云端商店」统一安装、启用并授权，打开时自动创建隔离会话。</div>
      <div v-if="error" class="ac-error">{{ error }} <button class="btn" @click="refresh(true)">重试</button></div>
      <div v-if="loading && !rows.length" class="ac-empty">正在连接官方应用商店…</div>
      <div v-else-if="!filteredRows.length" class="ac-empty">{{ emptyText }}</div>

      <div class="ac-grid" v-else>
        <div v-for="r in filteredRows" :key="r.entry.id" class="ac-card">
          <div class="ac-card-head">
            <div class="ac-ico"><AppIcon :name="r.entry.iconKey || r.entry.id" :size="36" /></div>
            <div class="ac-card-name-wrap">
              <div class="ac-name">
                {{ r.entry.name }}
                <span class="ac-ver">v{{ r.entry.version }}</span>
                <span v-if="isMobileOnly(r.entry.devices)" class="ac-badge mobile" title="仅支持手机竖屏，桌面端不显示入口">仅手机端</span>
                <span v-if="r.entry.privileged" class="ac-badge priv">特权</span>
                <span v-if="(r.entry.priceCents || 0) > 0" class="ac-badge price" title="商业插件：需激活授权后使用">商业版 ¥{{ yuan(r.entry.priceCents) }}</span>
                <span v-if="licenseBadgeText(r)" class="ac-badge" :class="licenseBadgeClass(r)">{{ licenseBadgeText(r) }}</span>
              </div>
              <div class="ac-id">{{ r.entry.id }} · {{ r.entry.hostApi }}</div>
            </div>
            <span class="ac-status" :class="statusClass(r)">{{ statusText(r) }}</span>
          </div>
          <div class="ac-desc">{{ r.entry.summary || 'CloudPan 官方商店应用' }}</div>
          <div class="ac-meta">
            <span>{{ formatSize(r.entry.size) }}</span>
            <span v-if="r.installedVersion">当前 v{{ r.installedVersion }}</span>
            <span v-if="isMobileOnly(r.entry.devices)">仅手机端入口</span>
            <span v-if="r.entry.privileged">高权限需管理员会话</span>
            <span v-else>沙箱运行</span>
          </div>
          <div class="ac-actions" v-if="isAdmin">
            <button v-if="!r.installed" class="btn primary" :disabled="busyId === r.entry.id" @click="doInstall(r)">
              {{ busyId === r.entry.id ? '安装中…' : '安装' }}
            </button>
            <button v-if="(r.entry.priceCents || 0) > 0 && !r.installed" class="btn" @click="buyLicense(r)">购买授权 ¥{{ yuan(r.entry.priceCents) }}</button>
            <template v-if="r.installed">
              <button v-if="r.updateAvailable" class="btn primary" :disabled="busyId === r.entry.id" @click="doInstall(r)">更新到 v{{ r.entry.version }}</button>
              <button v-if="(r.entry.priceCents || 0) > 0" class="btn" :class="{ primary: r.status === 'needs_license' }" :disabled="busyId === r.entry.id" @click="openLicense(r)">
                {{ r.license && (r.license.status === 'valid' || r.license.status === 'grace') ? '授权管理' : '激活授权码' }}
              </button>
              <button v-if="r.entry.configSchema || r.status === 'needs_config' || r.status === 'error'" class="btn" :class="{ primary: r.status === 'needs_config' || r.status === 'error' }" :disabled="busyId === r.entry.id" @click="openConfig(r)">配置</button>
              <button v-if="r.installedVersions.length > 1" class="btn" :disabled="busyId === r.entry.id" @click="doRollback(r)" title="切回上一已安装版本">回滚</button>
              <button class="btn" :disabled="busyId === r.entry.id" @click="doToggle(r)">{{ r.enabled ? '停用' : '启用' }}</button>
              <button class="btn ac-danger" :disabled="busyId === r.entry.id" @click="doUninstall(r)">卸载</button>
            </template>
          </div>
          <div v-else class="ac-actions ac-user-actions">
            <span v-if="r.installed && r.enabled" class="ac-ready">可从桌面或开始菜单打开</span>
            <span v-else class="ac-denied">未安装或未启用</span>
          </div>
        </div>
      </div>
    </div>

    <div v-else class="ac-body">
      <div class="ac-sub">系统功能开关 <span>控制核心入口及各应用的功能权限；关闭后所有入口立即隐藏，数据不会删除</span></div>
      <div class="ac-grid feature-grid">
        <div v-for="a in filteredFeatures" :key="a.key" class="ac-card feature-card" :class="{ off: !a.enabled, locked: a.enabled && !a.allowed }">
          <div class="ac-card-head">
            <div class="ac-ico"><AppIcon :name="a.icon" :size="32" /></div>
            <div class="ac-card-name-wrap">
              <div class="ac-name">{{ a.name }} <span class="ac-ver">v{{ a.version }}</span></div>
              <div class="ac-desc" style="margin-top: 2px">{{ a.desc }}</div>
            </div>
            <div class="ac-switch" :class="{ on: a.enabled && a.allowed }" @click="toggleFeature(a)" :title="featureTitle(a)">
              <span class="knob"></span>
            </div>
          </div>
        </div>
      </div>
      <div v-if="!filteredFeatures.length" class="ac-empty">未找到匹配的功能</div>
    </div>
  </div>

    <div v-if="configApp" class="ac-drawer-mask" @click.self="closeConfig">
      <div class="ac-drawer">
        <div class="ac-drawer-head">
          <div>
            <div class="ac-drawer-title">配置「{{ configApp.entry.name }}」</div>
            <div class="ac-drawer-sub">安装后必须完成配置并通过连接测试，插件才会变为“就绪”并对用户开放入口。密钥不会回显。</div>
          </div>
          <button class="btn" @click="closeConfig">关闭</button>
        </div>
        <div v-if="configLoading" class="ac-empty">正在读取插件配置…</div>
        <div v-else-if="configError" class="ac-error">{{ configError }}</div>
        <div v-else class="ac-drawer-body">
          <div v-if="!cfgFields.length" class="ac-note">该插件无需配置，进程健康检查通过后即可使用。</div>
          <template v-for="f in cfgFields" :key="f.key">
            <div class="ac-field">
              <label class="ac-field-label">{{ f.label || f.key }} <span v-if="f.required" class="ac-req">*</span></label>
              <div v-if="f.help" class="ac-field-help">{{ f.help }}</div>
              <template v-if="f.type === 'list'">
                <div v-for="(row, ri) in (cfgValues[f.key] || [])" :key="ri" class="ac-list-row">
                  <div v-for="sf in f.fields || []" :key="sf.key" class="ac-list-cell">
                    <div class="ac-list-label">{{ sf.label || sf.key }}<span v-if="sf.required"> *</span></div>
                    <input class="input" :type="sf.type === 'password' ? 'password' : 'text'" v-model="row[sf.key]"
                      :placeholder="sf.placeholder || sf.label || sf.key" autocomplete="off" />
                  </div>
                  <button class="btn ac-danger" @click="removeRow(f, Number(ri))">删除</button>
                </div>
                <button class="btn" @click="addRow(f)">+ 添加{{ f.label || '一项' }}</button>
              </template>
              <label v-else-if="f.type === 'switch'" class="ac-switch-row">
                <input type="checkbox" v-model="cfgValues[f.key]" /> <span>已确认并同意启用</span>
              </label>
              <select v-else-if="f.type === 'select'" class="input" v-model="cfgValues[f.key]">
                <option v-for="o in f.options || []" :key="o" :value="o">{{ o }}</option>
              </select>
              <textarea v-else-if="f.type === 'textarea'" class="input ac-textarea" v-model="cfgValues[f.key]" :placeholder="f.placeholder"></textarea>
              <input v-else class="input" :type="f.type === 'password' ? 'password' : (f.type === 'number' ? 'number' : 'text')"
                v-model="cfgValues[f.key]" :placeholder="f.placeholder || f.label" autocomplete="off" />
            </div>
          </template>
          <div v-if="configMessage" class="ac-config-msg" :class="{ err: configMessageErr }">{{ configMessage }}</div>
          <div class="ac-drawer-actions">
            <button class="btn" :disabled="configBusy" @click="testConfig">测试连接</button>
            <button class="btn primary" :disabled="configBusy" @click="saveConfig">{{ configBusy ? '处理中…' : '保存并启用' }}</button>
          </div>
        </div>
      </div>
    </div>

    <!-- 商业插件授权对话框：每个插件独立填写授权码并联网激活 -->
    <div v-if="licApp" class="ac-drawer-mask" @click.self="closeLicense">
      <div class="ac-drawer">
        <div class="ac-drawer-head">
          <div>
            <div class="ac-drawer-title">授权「{{ licApp.entry.name }}」</div>
            <div class="ac-drawer-sub">
              商业插件需激活授权码后使用。激活为联网动作（本机访问官方授权服务器一次），激活后局域网离线环境可长期使用；离线宽限 {{ graceDays }} 天。
            </div>
          </div>
          <button class="btn" @click="closeLicense">关闭</button>
        </div>
        <div class="ac-drawer-body">
          <div v-if="licApp.license && licApp.license.status !== 'unlicensed'" class="ac-license-cur">
            <div>当前状态：<b :class="'lic-' + licApp.license.status">{{ licenseStateText(licApp.license.status) }}</b></div>
            <div v-if="licApp.license.domain">绑定域名：{{ licApp.license.domain }}</div>
            <div v-if="licApp.license.ip">绑定 IP：{{ licApp.license.ip }}</div>
            <div v-if="licApp.license.exp">到期：{{ fmtUnix(licApp.license.exp) }}{{ licApp.license.graceUntil ? `（宽限至 ${fmtUnix(licApp.license.graceUntil)}）` : '' }}</div>
            <div v-if="licApp.license.lastError" class="ac-license-err">最近错误：{{ licApp.license.lastError }}</div>
            <button class="btn ac-danger" :disabled="licBusy" @click="doDeactivate">清除本地授权</button>
          </div>
          <div v-else class="ac-note">尚未激活。请在官方商店购买后，将授权码填入下方并激活。</div>
          <div class="ac-field">
            <label class="ac-field-label">授权码 <span class="ac-req">*</span></label>
            <input class="input" v-model.trim="licCode" placeholder="CPL-XXXX-XXXX-XXXX-XXXX" autocomplete="off" />
          </div>
          <div class="ac-field">
            <label class="ac-field-label">站点域名 <span class="ac-req">*</span></label>
            <input class="input" v-model.trim="licDomain" placeholder="授权绑定的站点域名（默认当前站点）" autocomplete="off" />
            <div class="ac-field-help">授权码购买时绑定的域名必须与之一致；留空默认使用当前站点域名。</div>
          </div>
          <div v-if="licMsg" class="ac-config-msg" :class="{ err: licMsgErr }">{{ licMsg }}</div>
          <div class="ac-drawer-actions">
            <button class="btn" @click="buyLicense(licApp)" title="前往官方购买页">购买授权</button>
            <button class="btn primary" :disabled="licBusy" @click="doActivate">{{ licBusy ? '激活中…' : '联网激活' }}</button>
          </div>
        </div>
      </div>
    </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useSession } from '../stores/session'
import { useAppState } from '../stores/appstate'
import { syncPackages } from '../stores/apps'
import { useToast, useUiDialog } from '../stores/dialog'
import { appStoreApi, appsApi, adminApi, siteLicenseApi, type SysApp, type StoreCatalogRow, type StoreCatalogEntry, type ConfigField, type PluginConfigView } from '../api/modules'
import AppIcon from '../components/AppIcon.vue'
import { deriveCatalogStats, filterCatalogRows, isMobileOnly, type AppStoreFilter } from '../utils/appStoreStatus'

const session = useSession()
const appstate = useAppState()
const toast = useToast()
const uiDialog = useUiDialog()
const isAdmin = computed(() => session.user?.role === 'admin')

const tab = ref<'store' | 'installed' | 'features'>(isAdmin.value ? 'store' : 'installed')
const kw = ref('')
const loading = ref(false)
const error = ref('')
const storeUrl = ref('')
const rows = ref<StoreCatalogRow[]>([])
const features = ref<SysApp[]>([])
const busyId = ref('')
const busyFeature = ref('')
const configApp = ref<StoreCatalogRow | null>(null)
const configLoading = ref(false)
const configError = ref('')
const configMessage = ref('')
const configMessageErr = ref(false)
const configBusy = ref(false)
const cfgFields = ref<ConfigField[]>([])
const cfgValues = ref<Record<string, any>>({})
const filter = ref<AppStoreFilter>('all')

const catalogStats = computed(() => deriveCatalogStats(rows.value))
const installedCount = computed(() => isAdmin.value ? catalogStats.value.installed : appstate.packages.length)
const totalCount = computed(() => isAdmin.value ? catalogStats.value.total : installedCount.value)
const uninstalledCount = computed(() => catalogStats.value.uninstalled)
const updateCount = computed(() => catalogStats.value.updatable)
const attentionCount = computed(() => catalogStats.value.attention)
const mobileOnlyCount = computed(() => catalogStats.value.mobileOnly)
const filterTabs = computed<{ key: AppStoreFilter; label: string; count: number }[]>(() => [
  { key: 'all', label: '全部', count: totalCount.value },
  { key: 'uninstalled', label: '未安装', count: uninstalledCount.value },
  { key: 'attention', label: '需处理', count: attentionCount.value },
  { key: 'updatable', label: '可更新', count: updateCount.value },
  { key: 'mobile', label: '仅手机端', count: mobileOnlyCount.value },
])

const displayRows = computed<StoreCatalogRow[]>(() => {
  if (isAdmin.value) return tab.value === 'installed' ? rows.value.filter(r => r.installed) : rows.value
  return appstate.packages.map((p, i): StoreCatalogRow => ({
    entry: { ...p.manifest, packageUrl: '', size: 0, sha256: '', signature: '' } as StoreCatalogEntry,
    installed: true, installedVersion: p.version, enabled: p.enabled, updateAvailable: false,
    installedVersions: Array.from({ length: i + 1 }, () => p.version)
  }))
})
const filteredRows = computed(() => {
  if (isAdmin.value && tab.value === 'store') return filterCatalogRows(rows.value, filter.value, kw.value)
  return filterCatalogRows(displayRows.value, 'all', kw.value)
})
const emptyText = computed(() => {
  if (isAdmin.value && tab.value === 'store' && !kw.value.trim()) {
    if (filter.value === 'uninstalled' && uninstalledCount.value === 0) return `商店 ${totalCount.value} 个应用均已安装，没有未安装项`
    if (filter.value === 'attention' && attentionCount.value === 0) return '没有已停用、待配置或启动失败的应用'
    if (filter.value === 'updatable' && updateCount.value === 0) return '所有已安装应用都是最新版本'
    if (filter.value === 'mobile' && mobileOnlyCount.value === 0) return '商店中没有仅手机端的应用'
  }
  return '没有找到匹配的应用'
})
const filteredFeatures = computed(() => features.value.filter(a =>
  a.enabled && a.allowed || isAdmin.value
).filter(a => !kw.value || a.name.includes(kw.value) || a.desc.includes(kw.value)))

function statusText(r: StoreCatalogRow) {
  if (!r.installed) return '未安装'
  if (!r.enabled || r.status === 'disabled') return '已停用'
  if (r.status === 'needs_license') return '需授权'
  if (r.status === 'needs_config') return '待配置'
  if (r.status === 'error') return '启动失败'
  if (r.updateAvailable) return '可更新'
  if (r.status === 'ready') return '就绪'
  return '已安装'
}
function statusClass(r: StoreCatalogRow) {
  if (!r.installed) return ''
  if (!r.enabled || r.status === 'disabled') return 'off'
  if (r.status === 'needs_config' || r.status === 'error' || r.status === 'needs_license') return 'warn'
  if (r.updateAvailable) return 'update'
  return 'on'
}

// ---- 商业插件授权（每个插件独立激活） ----
const graceDays = 7
const isOfficial = computed(() => (session.site as any)?.edition === 'official')
const licApp = ref<StoreCatalogRow | null>(null)
const licCode = ref('')
const licDomain = ref('')
const licBusy = ref(false)
const licMsg = ref('')
const licMsgErr = ref(false)

function yuan(cents?: number) { return ((cents || 0) / 100).toFixed(2) }
function fmtUnix(ts?: number) { return ts ? new Date(ts * 1000).toLocaleDateString('zh-CN') : '—' }
function licenseStateText(st: string) {
  if (st === 'valid') return '已授权'
  if (st === 'grace') return '宽限期'
  if (st === 'expired') return '已过期'
  if (st === 'invalid') return '授权无效'
  return '未授权'
}
function licenseBadgeText(r: StoreCatalogRow): string {
  if ((r.entry.priceCents || 0) <= 0) return ''
  const lic = r.license
  if (!lic || lic.status === 'unlicensed') return '需授权'
  if (lic.status === 'valid') return '已授权'
  if (lic.status === 'grace') {
    const left = Math.max(0, Math.ceil(((lic.graceUntil || 0) - Date.now() / 1000) / 86400))
    return `宽限 ${left} 天`
  }
  if (lic.status === 'expired') return '已过期'
  return '授权无效'
}
function licenseBadgeClass(r: StoreCatalogRow): string {
  const st = r.license?.status || 'unlicensed'
  if (st === 'valid') return 'lic-ok'
  if (st === 'grace') return 'lic-warn'
  return 'lic-bad'
}
function buyLicense(r: StoreCatalogRow) {
  const q = 'plugin=' + encodeURIComponent(r.entry.id)
  if (isOfficial.value) {
    window.location.hash = '/buy?' + q
  } else {
    window.open('https://yun.johngko.com/#/buy?' + q, '_blank', 'noopener')
  }
}
function openLicense(r: StoreCatalogRow) {
  licApp.value = r
  licCode.value = ''
  licMsg.value = ''
  licMsgErr.value = false
  const h = window.location.hostname
  licDomain.value = (!h || h === 'localhost' || /^\d+\.\d+\.\d+\.\d+$/.test(h)) ? '' : h
}
function closeLicense() {
  if (licBusy.value) return
  licApp.value = null
}
async function doActivate() {
  if (!licApp.value || licBusy.value) return
  if (!licCode.value) { licMsg.value = '请填写授权码'; licMsgErr.value = true; return }
  licBusy.value = true; licMsg.value = ''; licMsgErr.value = false
  try {
    const res = await siteLicenseApi.activate(licApp.value.entry.id, licCode.value, licDomain.value || undefined)
    licMsg.value = `激活成功：${licenseStateText(res.status)}${res.domain ? '，绑定域名 ' + res.domain : ''}`
    licCode.value = ''
    toast.show(`「${licApp.value.entry.name}」授权激活成功`, 'success')
    await afterChange()
    const fresh = rows.value.find(x => x.entry.id === licApp.value?.entry.id)
    if (fresh) licApp.value = fresh
  } catch (e: any) {
    licMsgErr.value = true
    licMsg.value = e?.message || '激活失败'
  } finally { licBusy.value = false }
}
async function doDeactivate() {
  if (!licApp.value || licBusy.value) return
  const ok = await uiDialog.confirm('清除本地授权', `确定清除「${licApp.value.entry.name}」的本地授权记录吗？清除后该插件将停用，需重新联网激活。`, { okText: '清除', danger: true })
  if (!ok) return
  licBusy.value = true
  try {
    await siteLicenseApi.deactivate(licApp.value.entry.id)
    toast.show('本地授权已清除', 'info')
    await afterChange()
    const fresh = rows.value.find(x => x.entry.id === licApp.value?.entry.id)
    licApp.value = fresh || null
    if (!fresh) licApp.value = null
  } catch (e: any) {
    licMsgErr.value = true
    licMsg.value = e?.message || '清除失败'
  } finally { licBusy.value = false }
}
function formatSize(n: number) {
  if (!n) return '—'
  if (n >= 1024 * 1024) return (n / 1024 / 1024).toFixed(n > 10 * 1024 * 1024 ? 0 : 1) + ' MB'
  return Math.max(1, Math.round(n / 1024)) + ' KB'
}

async function syncRuntime() {
  await appstate.loadPackages()
  syncPackages(appstate.packages)
}

async function refresh(force = false) {
  if (loading.value) return
  loading.value = true; error.value = ''
  try {
    if (isAdmin.value) {
      const cat = await appStoreApi.adminCatalog(force)
      rows.value = cat.apps || []
      storeUrl.value = cat.url || ''
    }
    await syncRuntime()
  } catch (e: any) {
    error.value = e?.message || '获取应用商店目录失败'
  } finally {
    loading.value = false
  }
}

async function afterChange() {
  await refresh(false)
  if (isAdmin.value) {
    try { features.value = await appsApi.list() } catch {}
  }
}

async function doInstall(r: StoreCatalogRow) {
  if (busyId.value) return
  busyId.value = r.entry.id
  try {
    await appStoreApi.install(r.entry.id, r.entry.version)
    toast.show(`${r.installed ? '已更新' : '已安装'}「${r.entry.name}」v${r.entry.version}`, 'success')
    await afterChange()
    const fresh = rows.value.find(x => x.entry.id === r.entry.id)
    if (fresh && (fresh.status === 'needs_config' || fresh.entry.configSchema?.activation === 'config_required')) {
      await openConfig(fresh)
    }
  } catch (e: any) {
    toast.show(e?.message || '安装失败', 'error')
  } finally { busyId.value = '' }
}
async function doRollback(r: StoreCatalogRow) {
  if (busyId.value) return
  busyId.value = r.entry.id
  try {
    const res = await appStoreApi.rollback(r.entry.id)
    toast.show(`「${r.entry.name}」已回滚到 v${(res as any)?.version || '上一版本'}`, 'success')
    await afterChange()
  } catch (e: any) { toast.show(e?.message || '回滚失败', 'error') } finally { busyId.value = '' }
}
async function doToggle(r: StoreCatalogRow) {
  if (busyId.value) return
  busyId.value = r.entry.id
  try {
    await appStoreApi.toggle(r.entry.id, !r.enabled)
    toast.show(r.enabled ? `已停用「${r.entry.name}」` : `已启用「${r.entry.name}」`, 'info')
    await afterChange()
  } catch (e: any) { toast.show(e?.message || '操作失败', 'error') } finally { busyId.value = '' }
}
async function doUninstall(r: StoreCatalogRow) {
  if (busyId.value) return
  const ok = await uiDialog.confirm('卸载应用', `确定卸载「${r.entry.name}」吗？应用文件与历史安装版本将被移除，云盘数据不受影响。`, { okText: '卸载', danger: true })
  if (!ok) return
  busyId.value = r.entry.id
  try {
    await appStoreApi.uninstall(r.entry.id)
    toast.show(`已卸载「${r.entry.name}」`, 'info')
    await afterChange()
  } catch (e: any) { toast.show(e?.message || '卸载失败', 'error') } finally { busyId.value = '' }
}

function ensureValue(f: ConfigField) {
  if (f.type === 'list') {
    if (!Array.isArray(cfgValues.value[f.key])) cfgValues.value[f.key] = []
    for (const row of cfgValues.value[f.key]) ensureRow(row, f.fields || [])
  } else if (cfgValues.value[f.key] === undefined || cfgValues.value[f.key] === null) {
    cfgValues.value[f.key] = f.default ?? (f.type === 'switch' ? false : '')
  }
}
function ensureRow(row: Record<string, any>, fields: ConfigField[]) {
  for (const sf of fields) {
    if (row[sf.key] === undefined || row[sf.key] === null) row[sf.key] = sf.default ?? ''
  }
}
function defaultRow(f: ConfigField) {
  const row: Record<string, any> = {}
  ensureRow(row, f.fields || [])
  return row
}
function addRow(f: ConfigField) {
  if (!Array.isArray(cfgValues.value[f.key])) cfgValues.value[f.key] = []
  cfgValues.value[f.key].push(defaultRow(f))
}
function removeRow(f: ConfigField, idx: number) {
  cfgValues.value[f.key].splice(idx, 1)
}
async function openConfig(r: StoreCatalogRow) {
  configApp.value = r
  configLoading.value = true; configError.value = ''; configMessage.value = ''; configMessageErr.value = false
  try {
    const view: PluginConfigView = await appStoreApi.pluginConfig(r.entry.id)
    cfgFields.value = view.schema?.fields || r.entry.configSchema?.fields || []
    const vals: Record<string, any> = JSON.parse(JSON.stringify(view.values || {}))
    cfgValues.value = vals
    for (const f of cfgFields.value) ensureValue(f)
    if (cfgFields.value.some(f => f.type === 'list') && Object.keys(vals).length === 0) {
      for (const f of cfgFields.value) if (f.type === 'list' && cfgValues.value[f.key].length === 0) addRow(f)
    }
  } catch (e: any) {
    configError.value = e?.message || '读取配置失败'
  } finally { configLoading.value = false }
}
function closeConfig() {
  if (configBusy.value) return
  configApp.value = null
}
async function testConfig() {
  if (!configApp.value || configBusy.value) return
  configBusy.value = true; configMessage.value = ''; configMessageErr.value = false
  try {
    const res = await appStoreApi.pluginConfigTest(configApp.value.entry.id, cfgValues.value)
    configMessage.value = res.message || '连接测试通过'
  } catch (e: any) {
    configMessageErr.value = true; configMessage.value = e?.message || '连接测试失败'
  } finally { configBusy.value = false }
}
async function saveConfig() {
  if (!configApp.value || configBusy.value) return
  configBusy.value = true; configMessage.value = ''; configMessageErr.value = false
  try {
    await appStoreApi.pluginConfigSave(configApp.value.entry.id, cfgValues.value)
    toast.show(`「${configApp.value.entry.name}」配置已保存并通过测试，应用已就绪`, 'success')
    configApp.value = null
    await afterChange()
  } catch (e: any) {
    configMessageErr.value = true; configMessage.value = e?.message || '保存失败'
  } finally { configBusy.value = false }
}

function featureTitle(a: SysApp) {
  if (!a.enabled) return '点击启用'
  if (!a.allowed) return '你的账号无权使用此功能（可在管理控制台为用户组/用户授权）'
  return '点击停用'
}
async function toggleFeature(a: SysApp) {
  if (!isAdmin.value || busyFeature.value) return
  if (a.enabled && !a.allowed) { toast.show('你的账号无权使用此功能', 'error'); return }
  busyFeature.value = a.key
  try {
    await adminApi.appToggle(a.key, !a.enabled)
    a.enabled = !a.enabled
    appstate.set(a.key, a.enabled)
    toast.show(a.enabled ? `已启用「${a.name}」` : `已停用「${a.name}」`, a.enabled ? 'success' : 'info')
  } catch (e: any) { toast.show(e?.message || '操作失败', 'error') } finally { busyFeature.value = '' }
}

onMounted(async () => {
  await appstate.load()
  await syncRuntime()
  try { features.value = await appsApi.list() } catch {}
  await refresh(false)
})
</script>

<style scoped>
.ac-root { display: flex; flex-direction: column; min-height: 0; background: var(--bg, #f6f8fb); }
.ac-top { gap: 10px; flex-wrap: wrap; }
.ac-title { display: flex; align-items: center; gap: 6px; font-size: 14px; font-weight: 700; color: var(--text-1); margin-right: 4px; }
.ac-title-ico { color: #2563eb; font-size: 12px; }
.ac-tabs { display: flex; gap: 4px; background: var(--hover-b, rgba(15,23,42,.06)); padding: 3px; border-radius: 9px; }
.ac-tab { border: 0; background: transparent; padding: 5px 12px; border-radius: 7px; font-size: 12px; color: var(--text-2); cursor: pointer; font-family: inherit; }
.ac-tab.on { background: var(--card, #fff); color: #1d4ed8; font-weight: 600; box-shadow: 0 1px 3px rgba(15,23,42,.12); }
.ac-count { font-size: 10px; background: rgba(37,99,235,.12); color: #2563eb; border-radius: 8px; padding: 0 5px; }
.ac-search { width: 190px; height: 28px; font-size: 12px; }
.ac-refresh { height: 28px; font-size: 12px; padding: 0 10px; }
.ac-body { flex: 1; overflow: auto; padding: 16px 20px 26px; }
.ac-store-banner {
  display: flex; justify-content: space-between; gap: 18px; align-items: center;
  background: linear-gradient(120deg, #0f172a 0%, #1e3a8a 58%, #2563eb 100%);
  color: #fff; border-radius: 14px; padding: 16px 20px; margin-bottom: 14px;
  box-shadow: 0 8px 24px rgba(30,58,138,.18);
}
.ac-banner-title { font-size: 16px; font-weight: 700; letter-spacing: .02em; }
.ac-banner-sub { font-size: 12px; line-height: 1.65; opacity: .86; margin-top: 4px; max-width: 560px; }
.ac-banner-hint { display: inline-block; margin-top: 6px; font-size: 11px; line-height: 1.5; background: rgba(255,255,255,.14); border: 1px solid rgba(255,255,255,.22); border-radius: 6px; padding: 2px 8px; }
.ac-banner-url { display: inline-block; margin-top: 8px; font-size: 11px; font-family: ui-monospace, monospace; background: rgba(255,255,255,.12); padding: 2px 8px; border-radius: 6px; opacity: .92; }
.ac-banner-stats { display: flex; gap: 20px; flex-shrink: 0; }
.ac-banner-stats div { display: flex; flex-direction: column; align-items: center; gap: 2px; }
.ac-banner-stats b { font-size: 22px; font-weight: 700; line-height: 1.1; }
.ac-banner-stats span { font-size: 11px; opacity: .75; }
.ac-note { font-size: 12px; color: #1d4ed8; background: #eff6ff; border: 1px solid #bfdbfe; padding: 8px 12px; border-radius: 8px; margin-bottom: 12px; }
.ac-filters { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 12px; }
.ac-filter { border: 1px solid var(--stroke-b, #e2e8f0); background: var(--card, #fff); color: var(--text-2, #475569); font-size: 12px; font-family: inherit; padding: 4px 10px; border-radius: 999px; cursor: pointer; display: inline-flex; align-items: center; gap: 5px; }
.ac-filter span { font-size: 10px; color: var(--text-3, #64748b); background: var(--hover-b, #f1f5f9); border-radius: 8px; padding: 0 5px; }
.ac-filter:hover { border-color: #bfdbfe; color: #1d4ed8; }
.ac-filter.on { background: #1d4ed8; border-color: #1d4ed8; color: #fff; }
.ac-filter.on span { background: rgba(255,255,255,.2); color: #fff; }
.ac-error { display: flex; align-items: center; gap: 10px; font-size: 12px; color: #b91c1c; background: #fef2f2; border: 1px solid #fecaca; padding: 8px 12px; border-radius: 8px; margin-bottom: 12px; }
.ac-empty { text-align: center; color: var(--text-3); font-size: 13px; padding: 46px 0; }
.ac-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: 12px; }
.ac-card { display: flex; flex-direction: column; gap: 8px; padding: 14px; border-radius: 12px; border: 1px solid var(--stroke-b, #e5e7eb); background: var(--card, #fff); transition: border-color .15s, box-shadow .15s, transform .15s; }
.ac-card:hover { border-color: #bfdbfe; box-shadow: 0 6px 18px rgba(37,99,235,.08); transform: translateY(-1px); }
.ac-card.off { opacity: .66; }
.ac-card.locked { opacity: .72; }
.ac-card-head { display: flex; align-items: flex-start; gap: 10px; }
.ac-ico { width: 42px; height: 42px; border-radius: 10px; background: #f1f5f9; display: grid; place-items: center; flex-shrink: 0; overflow: hidden; }
.ac-card-name-wrap { flex: 1; min-width: 0; }
.ac-name { display: flex; align-items: center; gap: 5px; flex-wrap: wrap; font-size: 13px; font-weight: 600; color: var(--text-1, #0f172a); }
.ac-ver { font-size: 10px; font-weight: 500; color: var(--text-3, #64748b); background: var(--hover-b, #f1f5f9); border-radius: 4px; padding: 1px 5px; }
.ac-id { font-size: 10px; color: var(--text-3, #94a3b8); margin-top: 2px; font-family: ui-monospace, monospace; }
.ac-badge { font-size: 10px; border-radius: 4px; padding: 1px 5px; font-weight: 500; }
.ac-badge.priv { background: #fef3c7; color: #92400e; }
.ac-badge.mobile { background: #ede9fe; color: #5b21b6; }
.ac-status { font-size: 10px; padding: 2px 7px; border-radius: 10px; background: var(--hover-b, #f1f5f9); color: var(--text-2, #475569); white-space: nowrap; }
.ac-status.on { background: #dcfce7; color: #166534; }
.ac-status.update { background: #dbeafe; color: #1d4ed8; }
.ac-status.off { background: #fef3c7; color: #92400e; }
.ac-status.warn { background: #ffedd5; color: #9a3412; }
.ac-drawer-mask { position: absolute; inset: 0; background: rgba(15,23,42,.38); display: flex; justify-content: flex-end; z-index: 50; }
.ac-drawer { width: min(560px, 96%); height: 100%; background: #fff; box-shadow: -8px 0 30px rgba(15,23,42,.18); display: flex; flex-direction: column; }
.ac-drawer-head { display: flex; justify-content: space-between; gap: 12px; padding: 16px 18px; border-bottom: 1px solid #e5e7eb; }
.ac-drawer-title { font-size: 15px; font-weight: 700; color: #0f172a; }
.ac-drawer-sub { font-size: 11px; color: #64748b; margin-top: 4px; line-height: 1.6; }
.ac-drawer-body { padding: 16px 18px 24px; overflow: auto; display: flex; flex-direction: column; gap: 14px; }
.ac-field { display: flex; flex-direction: column; gap: 6px; }
.ac-field-label { font-size: 12px; font-weight: 600; color: #1e293b; }
.ac-field-help { font-size: 11px; color: #64748b; line-height: 1.5; }
.ac-req { color: #dc2626; }
.ac-list-row { display: flex; gap: 8px; align-items: flex-end; padding: 10px; border: 1px solid #e2e8f0; border-radius: 8px; margin-bottom: 8px; background: #f8fafc; }
.ac-list-cell { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.ac-list-label { font-size: 10px; color: #64748b; }
.ac-textarea { min-height: 76px; resize: vertical; }
.ac-switch-row { display: flex; align-items: center; gap: 8px; font-size: 12px; color: #334155; }
.ac-config-msg { font-size: 12px; color: #166534; background: #f0fdf4; border: 1px solid #bbf7d0; border-radius: 8px; padding: 8px 10px; line-height: 1.5; }
.ac-config-msg.err { color: #b91c1c; background: #fef2f2; border-color: #fecaca; }
.ac-drawer-actions { display: flex; justify-content: flex-end; gap: 8px; padding-top: 4px; }
.ac-desc { font-size: 12px; line-height: 1.62; color: var(--text-2, #475569); flex: 1; }
.ac-meta { display: flex; flex-wrap: wrap; gap: 10px; font-size: 10px; color: var(--text-3, #94a3b8); border-top: 1px dashed var(--stroke-b, #e5e7eb); padding-top: 8px; }
.ac-actions { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.ac-actions .btn { height: 26px; padding: 0 10px; font-size: 11px; border-radius: 6px; }
.ac-danger { color: #b91c1c !important; }
.ac-danger:hover { background: #fef2f2 !important; }
.ac-user-actions { font-size: 11px; }
.ac-ready { color: #166534; }
.ac-denied { color: var(--text-3, #64748b); }
.ac-sub { font-size: 13px; font-weight: 600; color: var(--text-2, #334155); margin-bottom: 12px; }
.ac-sub span { font-weight: 400; font-size: 11px; color: var(--text-3, #94a3b8); margin-left: 8px; }
.feature-grid { grid-template-columns: repeat(auto-fill, minmax(285px, 1fr)); }
.feature-card { gap: 0; }
.ac-switch { width: 34px; height: 18px; border-radius: 10px; background: var(--stroke-b, #cbd5e1); position: relative; cursor: pointer; flex-shrink: 0; margin-top: 2px; transition: background .15s; }
.ac-switch.on { background: #2563eb; }
.ac-switch .knob { position: absolute; top: 2px; left: 2px; width: 14px; height: 14px; border-radius: 50%; background: #fff; transition: transform .15s; box-shadow: 0 1px 2px rgba(0,0,0,.2); }
.ac-switch.on .knob { transform: translateX(16px); }
/* 商业插件授权 */
.ac-badge.price { background: #fee2e2; color: #b91c1c; }
.ac-badge.lic-ok { background: #dcfce7; color: #166534; }
.ac-badge.lic-warn { background: #fef3c7; color: #92400e; }
.ac-badge.lic-bad { background: #fee2e2; color: #b91c1c; }
.ac-license-cur { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #334155; background: #f8fafc; border: 1px solid #e2e8f0; border-radius: 8px; padding: 10px 12px; }
.ac-license-cur b.lic-valid { color: #166534; }
.ac-license-cur b.lic-grace { color: #92400e; }
.ac-license-cur b.lic-expired, .ac-license-cur b.lic-invalid { color: #b91c1c; }
.ac-license-err { color: #b91c1c; font-size: 11px; }
</style>
