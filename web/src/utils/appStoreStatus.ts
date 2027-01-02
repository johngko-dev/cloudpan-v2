import type { StoreCatalogRow } from '../api/modules'

export type AppStoreFilter = 'all' | 'uninstalled' | 'attention' | 'updatable' | 'mobile'

export interface AppStoreStats {
  total: number
  installed: number
  uninstalled: number
  updatable: number
  attention: number
  mobileOnly: number
}

/** 规范化设备声明：空值默认 desktop，去重并保持原顺序（与后端 NormalizeDevices 一致）。 */
export function normalizeDevices(devices?: string[] | null): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of devices || []) {
    const d = String(raw || '').trim().toLowerCase()
    if (d !== 'desktop' && d !== 'mobile') continue
    if (seen.has(d)) continue
    seen.add(d)
    out.push(d)
  }
  return out.length ? out : ['desktop']
}

export function supportsDesktop(devices?: string[] | null): boolean {
  return normalizeDevices(devices).includes('desktop')
}

export function supportsMobile(devices?: string[] | null): boolean {
  return normalizeDevices(devices).includes('mobile')
}

/** 仅手机端可用（声明了 mobile 且不含 desktop）。 */
export function isMobileOnly(devices?: string[] | null): boolean {
  return supportsMobile(devices) && !supportsDesktop(devices)
}

/** 已安装但处于停用、待配置、需授权或启动失败状态，需要管理员处理。 */
export function needsAttention(row: StoreCatalogRow): boolean {
  if (!row.installed) return false
  return !row.enabled || row.status === 'disabled' || row.status === 'needs_config' || row.status === 'error' || row.status === 'needs_license'
}

export function deriveCatalogStats(rows: StoreCatalogRow[]): AppStoreStats {
  const stats: AppStoreStats = { total: rows.length, installed: 0, uninstalled: 0, updatable: 0, attention: 0, mobileOnly: 0 }
  for (const row of rows) {
    if (row.installed) stats.installed++
    else stats.uninstalled++
    if (row.updateAvailable) stats.updatable++
    if (needsAttention(row)) stats.attention++
    if (isMobileOnly(row.entry.devices)) stats.mobileOnly++
  }
  return stats
}

export function matchesCatalogKeyword(row: StoreCatalogRow, keyword: string): boolean {
  const q = keyword.trim().toLowerCase()
  if (!q) return true
  return row.entry.name.toLowerCase().includes(q)
    || row.entry.id.toLowerCase().includes(q)
    || (row.entry.summary || '').toLowerCase().includes(q)
}

export function matchesCatalogFilter(row: StoreCatalogRow, filter: AppStoreFilter): boolean {
  switch (filter) {
    case 'uninstalled':
      return !row.installed
    case 'attention':
      return needsAttention(row)
    case 'updatable':
      return !!row.updateAvailable
    case 'mobile':
      return isMobileOnly(row.entry.devices)
    default:
      return true
  }
}

export function filterCatalogRows(rows: StoreCatalogRow[], filter: AppStoreFilter, keyword = ''): StoreCatalogRow[] {
  return rows.filter(row => matchesCatalogFilter(row, filter) && matchesCatalogKeyword(row, keyword))
}