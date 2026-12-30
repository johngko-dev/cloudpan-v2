import { describe, expect, it } from 'vitest'
import type { StoreCatalogRow } from '../api/modules'
import {
  deriveCatalogStats,
  filterCatalogRows,
  isMobileOnly,
  needsAttention,
  normalizeDevices,
  supportsDesktop,
} from './appStoreStatus'

function row(id: string, patch: Partial<StoreCatalogRow> = {}, devices?: string[]): StoreCatalogRow {
  const { entry: entryPatch, ...rest } = patch
  const installed = rest.installed ?? true
  return {
    entry: {
      schemaVersion: 1,
      id,
      name: id,
      summary: '',
      version: '1.0.0',
      hostApi: '^1.0',
      runtime: 'binary',
      entry: 'index.html',
      window: { width: 800, height: 600 },
      permissions: [],
      devices,
      ...(entryPatch || {}),
    } as StoreCatalogRow['entry'],
    installed,
    installedVersion: installed ? '1.0.0' : '',
    enabled: true,
    status: installed ? 'ready' : 'not_installed',
    updateAvailable: false,
    installedVersions: installed ? ['1.0.0'] : [],
    ...rest,
  }
}

describe('appStoreStatus', () => {
  it('设备声明缺省按桌面处理，仅声明 mobile 才算仅手机端', () => {
    expect(normalizeDevices(undefined)).toEqual(['desktop'])
    expect(normalizeDevices([])).toEqual(['desktop'])
    expect(normalizeDevices(['MOBILE', 'mobile'])).toEqual(['mobile'])
    expect(normalizeDevices(['desktop', 'mobile'])).toEqual(['desktop', 'mobile'])

    expect(supportsDesktop(undefined)).toBe(true)
    expect(supportsDesktop(['mobile'])).toBe(false)
    expect(isMobileOnly(undefined)).toBe(false)
    expect(isMobileOnly(['desktop', 'mobile'])).toBe(false)
    expect(isMobileOnly(['mobile'])).toBe(true)
  })

  it('29 个目录应用全部已安装、其中 1 个仅手机端时，未安装为 0', () => {
    const rows = Array.from({ length: 28 }, (_, i) => row(`desktop-${i}`))
    rows.push(row('docscan', { entry: { name: '文档扫描' } as StoreCatalogRow['entry'] }, ['mobile']))

    const stats = deriveCatalogStats(rows)
    expect(stats).toMatchObject({ total: 29, installed: 29, uninstalled: 0, attention: 0, mobileOnly: 1 })
    expect(stats.installed - stats.mobileOnly).toBe(28)
    expect(filterCatalogRows(rows, 'mobile').map(r => r.entry.id)).toEqual(['docscan'])
    expect(filterCatalogRows(rows, 'uninstalled')).toEqual([])
  })

  it('确有未安装应用时可被未安装筛选与关键字命中', () => {
    const rows = Array.from({ length: 28 }, (_, i) => row(`installed-${i}`))
    rows.push(row('docscan', { installed: false, enabled: false, entry: { name: '文档扫描', summary: '手机扫描并合并 PDF' } as StoreCatalogRow['entry'] }, ['mobile']))

    const stats = deriveCatalogStats(rows)
    expect(stats.installed).toBe(28)
    expect(stats.uninstalled).toBe(1)
    expect(filterCatalogRows(rows, 'uninstalled').map(r => r.entry.id)).toEqual(['docscan'])
    expect(filterCatalogRows(rows, 'all', 'pdf').map(r => r.entry.id)).toEqual(['docscan'])
    expect(filterCatalogRows(rows, 'uninstalled', '不存在的关键字')).toEqual([])
  })

  it('停用、待配置、启动失败计入需处理，未安装不算需处理', () => {
    const rows = [
      row('disabled', { enabled: false, status: 'disabled' }),
      row('needs-config', { status: 'needs_config' }),
      row('failed', { status: 'error' }),
      row('ready', { status: 'ready' }),
      row('missing', { installed: false, enabled: false, status: 'not_installed' }),
    ]
    expect(deriveCatalogStats(rows)).toMatchObject({ installed: 4, uninstalled: 1, attention: 3 })
    expect(needsAttention(rows[4])).toBe(false)
    expect(filterCatalogRows(rows, 'attention').map(r => r.entry.id)).toEqual(['disabled', 'needs-config', 'failed'])
  })

  it('可更新计数与筛选只包含 updateAvailable 的已安装应用', () => {
    const rows = [
      row('a', { updateAvailable: true }),
      row('b', { updateAvailable: false }),
      row('c', { installed: false, installedVersion: '', updateAvailable: false }),
    ]
    expect(deriveCatalogStats(rows)).toMatchObject({ total: 3, installed: 2, uninstalled: 1, updatable: 1 })
    expect(filterCatalogRows(rows, 'updatable').map(r => r.entry.id)).toEqual(['a'])
  })

  it('关键字匹配名称、ID 与简介并忽略大小写', () => {
    const rows = [
      row('docscan', { entry: { name: '文档扫描', summary: '多页合并 PDF' } as StoreCatalogRow['entry'] }),
      row('YunMu', { entry: { name: '云幕剪辑', summary: '视频剪辑 Workbench' } as StoreCatalogRow['entry'] }),
    ]
    expect(filterCatalogRows(rows, 'all', 'YUNMU').map(r => r.entry.id)).toEqual(['YunMu'])
    expect(filterCatalogRows(rows, 'all', 'pdf').map(r => r.entry.id)).toEqual(['docscan'])
    expect(filterCatalogRows(rows, 'all', '文档').map(r => r.entry.id)).toEqual(['docscan'])
  })
})