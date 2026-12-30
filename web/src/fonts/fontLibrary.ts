// CloudPan 统一内置字体库：加载核心离线字体清单、懒加载 FontFace、提供 REST/RPC 读取。
// 所有资源均由核心 /fonts/ 同源静态目录提供，不依赖 Google Fonts / CDN，断网可用。
import { LEGACY_FONT_MAP, legacyFontId } from './legacyFontMap'

export interface FontEntry {
  id: string
  value: string
  alias: string
  en: string
  family: string
  lang: 'zh' | 'en' | string
  group: 'zh' | 'latin' | string
  category: string
  weight: number
  style: 'normal' | 'italic' | string
  url: string
  size: number
  sha256: string
  license: string
  source: string
  copyright: string
  internalFamily?: string
  charCount?: number
  coverage?: string
  default?: boolean
  derivedFrom?: string
}

export interface FontManifest {
  version: string
  generatedAt: string
  defaultFont: string
  fallbackFont: string
  counts: { total: number; chinese: number; latin: number; selfDeveloped: number; derived: number; pixel?: number }
  categories: { id: string; label: string }[]
  fonts: FontEntry[]
}

export const DEFAULT_FONT_ID = 'noto-sans-sc-400'
export const DEFAULT_FONT_FAMILY = `CP ${DEFAULT_FONT_ID}`
export const FONT_MANIFEST_URL = '/fonts/index.json'
export const FONT_CATEGORY_LABELS: Record<string, string> = {
  common: '常用', sans: '黑体', serif: '宋体', kai: '楷体', rounded: '圆体',
  display: '标题展示', calligraphy: '书法', handwriting: '手写', pixel: '像素',
  derived: '衍生', latin: '西文', mono: '等宽', self: '自研'
}

let manifestPromise: Promise<FontManifest> | null = null
let manifestCache: FontManifest | null = null
const fontLoadPromises = new Map<string, Promise<FontFace>>()
const fontBytesCache = new Map<string, Promise<ArrayBuffer>>()
const loadedFontIds = new Set<string>()
const listeners = new Set<(id: string) => void>()

function baseManifest(): FontManifest {
  return {
    version: 'fallback', generatedAt: '', defaultFont: DEFAULT_FONT_ID, fallbackFont: DEFAULT_FONT_ID,
    counts: { total: 0, chinese: 0, latin: 0, selfDeveloped: 0, derived: 0 },
    categories: Object.entries(FONT_CATEGORY_LABELS).map(([id, label]) => ({ id, label })),
    fonts: []
  }
}

export function getCachedManifest(): FontManifest | null {
  return manifestCache
}

export async function loadFontManifest(force = false): Promise<FontManifest> {
  if (manifestCache && !force) return manifestCache
  if (!manifestPromise || force) {
    manifestPromise = (async () => {
      const res = await fetch(FONT_MANIFEST_URL, { cache: 'force-cache' })
      if (!res.ok) throw new Error(`字体清单加载失败 (${res.status})`)
      const data = await res.json() as FontManifest
      if (!data || !Array.isArray(data.fonts)) throw new Error('字体清单格式错误')
      for (const f of data.fonts) {
        if (!f.id || !f.family || !f.url) throw new Error('字体清单条目缺少 id/family/url')
      }
      manifestCache = data
      return data
    })().catch(err => {
      manifestPromise = null
      // 清单网络异常时仍返回空清单的兜底对象，不阻断绘制
      console.warn('[fonts] manifest load failed:', err)
      return baseManifest()
    })
  }
  return manifestPromise
}

/** 根据 id / 旧 value / 中文名 / 英文名 / 旧系统字体名 解析字体条目 */
export async function resolveFontEntry(value?: string | null): Promise<FontEntry> {
  const manifest = await loadFontManifest()
  return resolveFontEntryFromManifest(manifest, value)
}

/** 纯函数版本：便于单元测试与同步解析（需传入已加载的清单） */
export function resolveFontEntryFromManifest(manifest: FontManifest, value?: string | null): FontEntry {
  const fonts = manifest.fonts || []
  const find = (id: string) => fonts.find(f => f.id === id)
  const fallback = find(manifest.defaultFont || DEFAULT_FONT_ID) || find(DEFAULT_FONT_ID) || fonts[0]
  const raw = String(value ?? '').trim()
  if (!raw) return fallback || {
    id: DEFAULT_FONT_ID, value: DEFAULT_FONT_ID, alias: '思源黑体', en: 'Noto Sans SC',
    family: DEFAULT_FONT_FAMILY, lang: 'zh', group: 'zh', category: 'sans', weight: 400,
    style: 'normal', url: '/fonts/cjk/noto-sans-sc-chinese-simplified-400.woff2', size: 0,
    sha256: '', license: 'OFL-1.1', source: '', copyright: ''
  }
  const firstToken = raw.split(',')[0].trim().replace(/^['"]|['"]$/g, '')
  const candidates = [raw, raw.replace(/^["']|["']$/g, ''), firstToken]
  for (const token of candidates) {
    if (!token) continue
    const cp = token.startsWith('CP ') ? token.slice(3) : token
    const direct = find(token) || find(cp) || find(`font-${token}`)
    if (direct) return direct
    const legacyId = legacyFontId(token) || LEGACY_FONT_MAP[token.toLowerCase()]
    if (legacyId) {
      const hit = find(legacyId)
      if (hit) return hit
    }
    const byName = fonts.find(f => f.alias === token || f.en.toLowerCase() === token.toLowerCase() || f.alias.toLowerCase() === token.toLowerCase())
    if (byName) return byName
  }
  return fallback
}

export function quoteFontFamily(family: string): string {
  return `"${family.replace(/"/g, '')}"`
}

/** 生成 canvas / CSS 通用字体栈；未选择或旧系统字体自动映射到内置默认字体 */
export function fontCssStack(entryOrValue?: string | null, manifest?: FontManifest | null): string {
  let entry: FontEntry | null = null
  if (manifest) entry = resolveFontEntryFromManifest(manifest, entryOrValue)
  else if (manifestCache) entry = resolveFontEntryFromManifest(manifestCache, entryOrValue)
  const family = quoteFontFamily(entry?.family || DEFAULT_FONT_FAMILY)
  const fallbackId = entry && entry.id !== DEFAULT_FONT_ID ? DEFAULT_FONT_ID : null
  const fallback = fallbackId ? `, ${quoteFontFamily(`CP ${fallbackId}`)}` : ''
  return `${family}${fallback}, sans-serif`
}

export function normalizeFontId(value?: string | null, manifest?: FontManifest | null): string {
  if (manifest) return resolveFontEntryFromManifest(manifest, value).id
  if (manifestCache) return resolveFontEntryFromManifest(manifestCache, value).id
  const raw0 = String(value ?? '').trim()
  if (raw0 && raw0 !== 'inter' && raw0 !== 'roboto' && legacyFontId(raw0.split(',')[0].trim().replace(/^['"]|['"]$/g, ''))) {
    return legacyFontId(raw0.split(',')[0].trim().replace(/^['"]|['"]$/g, '')) || DEFAULT_FONT_ID
  }
  const raw = raw0
  if (!raw) return DEFAULT_FONT_ID
  const token = raw.split(',')[0].trim().replace(/^['"]|['"]$/g, '')
  const mapped = legacyFontId(token)
  if (mapped) return mapped
  if (token.startsWith('CP ')) return token.slice(3)
  if (token === 'inter' || token === 'roboto') return `font-${token}`
  return token || DEFAULT_FONT_ID
}

export function getFontLoadPromise(id: string): Promise<FontFace> | undefined {
  return fontLoadPromises.get(id)
}

export function isFontLoaded(id: string): boolean {
  return loadedFontIds.has(id)
}

export function onFontLoaded(cb: (id: string) => void): () => void {
  listeners.add(cb)
  return () => listeners.delete(cb)
}

export async function getFontBytes(entryOrId: FontEntry | string): Promise<ArrayBuffer> {
  const manifest = await loadFontManifest()
  const entry = typeof entryOrId === 'string' ? resolveFontEntryFromManifest(manifest, entryOrId) : entryOrId
  let promise = fontBytesCache.get(entry.id)
  if (!promise) {
    promise = (async () => {
      const res = await fetch(entry.url, { cache: 'force-cache' })
      if (!res.ok) throw new Error(`字体文件加载失败：${entry.alias} (${res.status})`)
      return await res.arrayBuffer()
    })().catch(err => {
      fontBytesCache.delete(entry.id)
      throw err
    })
    fontBytesCache.set(entry.id, promise)
  }
  return promise
}

/** 懒加载并注册 FontFace；重复调用复用同一个 Promise */
export async function ensureFontLoaded(entryOrValue: string): Promise<FontEntry> {
  const manifest = await loadFontManifest()
  const entry = resolveFontEntryFromManifest(manifest, entryOrValue)
  let promise = fontLoadPromises.get(entry.id)
  if (!promise) {
    promise = (async () => {
      const bytes = await getFontBytes(entry)
      if (typeof FontFace === 'undefined' || typeof document === 'undefined') {
        throw new Error('当前环境不支持 FontFace')
      }
      const face = new FontFace(entry.family, bytes.slice(0), {
        weight: String(entry.weight || 400),
        style: entry.style || 'normal',
        display: 'swap'
      })
      await face.load()
      document.fonts.add(face)
      return face
    })().catch(err => {
      fontLoadPromises.delete(entry.id)
      throw err
    })
    fontLoadPromises.set(entry.id, promise)
  }
  try {
    const face = await promise
    if (!loadedFontIds.has(entry.id)) {
      loadedFontIds.add(entry.id)
      listeners.forEach(cb => { try { cb(entry.id) } catch { /* ignore */ } })
    }
    return entry
  } catch (err) {
    // 失败回退默认字体，不阻断业务绘制
    if (entry.id !== manifest.defaultFont) {
      try {
        await ensureFontLoaded(manifest.defaultFont)
      } catch { /* ignore */ }
    }
    return entry
  }
}

export async function preloadDefaultFont(): Promise<void> {
  const manifest = await loadFontManifest()
  await ensureFontLoaded(manifest.defaultFont || DEFAULT_FONT_ID)
}

/** 主进程 RPC：返回字体清单元数据（不含二进制） */
export async function rpcListFonts(): Promise<FontManifest> {
  const manifest = await loadFontManifest(true)
  return {
    ...manifest,
    fonts: manifest.fonts.map(f => ({ ...f }))
  }
}

/** 主进程 RPC：按字体 id 或旧值读取字体二进制（返回独立 ArrayBuffer 副本，避免被 transfer 后污染缓存） */
export async function rpcReadFont(value: string): Promise<ArrayBuffer> {
  const manifest = await loadFontManifest()
  const entry = resolveFontEntryFromManifest(manifest, value)
  const bytes = await getFontBytes(entry)
  return bytes.slice(0)
}

export function getFontById(id: string): FontEntry | undefined {
  return manifestCache?.fonts.find(f => f.id === id)
}

export function displayFontFamily(entry?: FontEntry | null): string {
  if (!entry) return `${quoteFontFamily(DEFAULT_FONT_FAMILY)}, sans-serif`
  return `${quoteFontFamily(entry.family)}, ${quoteFontFamily(DEFAULT_FONT_FAMILY)}, sans-serif`
}