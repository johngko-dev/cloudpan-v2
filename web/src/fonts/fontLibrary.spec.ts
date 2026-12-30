import { describe, expect, it } from 'vitest'
import manifestJson from '../../public/fonts/index.json'
import {
  DEFAULT_FONT_ID, fontCssStack, normalizeFontId, quoteFontFamily, resolveFontEntryFromManifest,
  type FontManifest
} from './fontLibrary'

const manifest = manifestJson as unknown as FontManifest

describe('内置字体库清单', () => {
  it('包含目标规模的中文、西文、自研与衍生字体', () => {
    expect(manifest.fonts.length).toBeGreaterThanOrEqual(100)
    expect(manifest.counts.chinese).toBeGreaterThanOrEqual(30)
    expect(manifest.counts.latin).toBeGreaterThanOrEqual(60)
    expect(manifest.counts.selfDeveloped).toBeGreaterThanOrEqual(10)
    expect(manifest.counts.derived).toBeGreaterThanOrEqual(3)
    expect(manifest.defaultFont).toBe(DEFAULT_FONT_ID)
  })

  it('每条字体都登记了离线 URL、授权、来源、大小与 SHA-256', () => {
    for (const f of manifest.fonts) {
      expect(f.url.startsWith('/fonts/'), f.id).toBe(true)
      expect(f.size).toBeGreaterThan(0)
      expect(f.sha256).toMatch(/^[a-f0-9]{64}$/)
      expect(f.license === 'OFL-1.1' || f.license === 'CloudPan-Self-1.0', `${f.id} license`).toBe(true)
      expect(f.source.length, `${f.id} source`).toBeGreaterThan(0)
    }
  })

  it('不包含授权不明的旧中文 TTF 或缺失的 vendor 字体引用', () => {
    const ids = new Set(manifest.fonts.map(f => f.id))
    expect(ids.has('deyi-hei')).toBe(false)
    expect(ids.has('zcool-kuaile-regular')).toBe(false)
    expect(manifest.fonts.some(f => f.url.includes('/vendor/'))).toBe(false)
    expect(manifest.fonts.every(f => f.url.startsWith('/fonts/'))).toBe(true)
  })
})

describe('字体解析与旧数据兼容', () => {
  it('按 id、旧 value、中文名、英文名解析到内置条目', () => {
    expect(resolveFontEntryFromManifest(manifest, 'noto-sans-sc-400').id).toBe('noto-sans-sc-400')
    expect(resolveFontEntryFromManifest(manifest, 'CP font-inter').id).toBe('font-inter')
    expect(resolveFontEntryFromManifest(manifest, 'inter').id).toBe('font-inter')
    expect(resolveFontEntryFromManifest(manifest, '站酷快乐体').id).toBe('zcool-kuaile-400')
    expect(resolveFontEntryFromManifest(manifest, 'Dancing Script').id).toBe('font-dancing-script')
  })

  it('旧系统字体栈映射到内置默认/对应字体', () => {
    expect(resolveFontEntryFromManifest(manifest, '"Microsoft YaHei","PingFang SC","Segoe UI",sans-serif').id).toBe('noto-sans-sc-400')
    expect(resolveFontEntryFromManifest(manifest, 'SimSun').id).toBe('noto-serif-sc-400')
    expect(resolveFontEntryFromManifest(manifest, 'KaiTi').id).toBe('lxgw-wenkai-400')
    expect(resolveFontEntryFromManifest(manifest, 'monospace').id).toBe('font-jetbrains-mono')
    expect(resolveFontEntryFromManifest(manifest, '').id).toBe(DEFAULT_FONT_ID)
    expect(normalizeFontId('Microsoft YaHei', manifest)).toBe('noto-sans-sc-400')
    expect(normalizeFontId('font-inter', manifest)).toBe('font-inter')
  })

  it('生成带双引号转义与默认字体回退的 CSS 字体栈', () => {
    const stack = fontCssStack('zcool-kuaile-400', manifest)
    expect(stack).toContain(quoteFontFamily('CP zcool-kuaile-400'))
    expect(stack).toContain(quoteFontFamily('CP noto-sans-sc-400'))
    expect(stack.endsWith(', sans-serif')).toBe(true)
    expect(fontCssStack('Microsoft YaHei', manifest)).toBe('"CP noto-sans-sc-400", sans-serif')
  })
})