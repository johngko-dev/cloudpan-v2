export type FileKind = 'folder' | 'image' | 'video' | 'audio' | 'pdf' | 'text' | 'office' | 'archive' | 'other'

export const IMAGE_EXTS = ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'svg', 'ico', 'heic', 'heif', 'avif']
export const VIDEO_EXTS = ['mp4', 'webm', 'mkv', 'mov', 'm4v', '3gp', 'ts', 'avi', 'flv', 'wmv']
export const AUDIO_EXTS = ['mp3', 'flac', 'wav', 'aac', 'ogg', 'm4a', 'opus', 'ape']
export const TEXT_EXTS = ['txt', 'md', 'markdown', 'log', 'json', 'xml', 'yml', 'yaml', 'ini', 'conf', 'csv', 'tsv', 'kt', 'kts', 'java', 'go', 'ts', 'tsx', 'js', 'jsx', 'css', 'scss', 'html', 'htm', 'vue', 'py', 'sh', 'bat', 'ps1', 'sql', 'c', 'cpp', 'h', 'rs', 'toml', 'srt', 'vtt', 'properties', 'gradle']
export const OFFICE_EXTS = ['doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx', 'odt', 'ods', 'odp', 'wps', 'et', 'dps']
export const ARCHIVE_EXTS = ['zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'bz2', 'xz', 'iso']

export function extOf(name: string, ext?: string): string {
  return extLower(name, ext)
}

export function extLower(name: string, ext?: string): string {
  return (ext || (name.includes('.') ? name.slice(name.lastIndexOf('.') + 1) : '')).toLowerCase()
}

export function kindOf(item: { name: string; isDir?: boolean; ext?: string }): FileKind {
  if (item.isDir) return 'folder'
  const e = extLower(item.name, item.ext)
  if (IMAGE_EXTS.includes(e)) return 'image'
  if (VIDEO_EXTS.includes(e)) return 'video'
  if (AUDIO_EXTS.includes(e)) return 'audio'
  if (e === 'pdf') return 'pdf'
  if (TEXT_EXTS.includes(e) || !e) return 'text'
  if (OFFICE_EXTS.includes(e)) return 'office'
  if (ARCHIVE_EXTS.includes(e)) return 'archive'
  return 'other'
}

export interface KindMeta { label: string; icon: string; bg: string; fg: string }

export function kindMeta(kind: FileKind): KindMeta {
  switch (kind) {
    case 'folder': return { label: '文件夹', icon: 'folder', bg: 'linear-gradient(145deg,#ffd35c,#ffad22)', fg: '#7a4a00' }
    case 'image': return { label: '图片', icon: 'image', bg: 'linear-gradient(145deg,#65c7ff,#3c7dff)', fg: '#fff' }
    case 'video': return { label: '视频', icon: 'video', bg: 'linear-gradient(145deg,#b48cff,#7a55ea)', fg: '#fff' }
    case 'audio': return { label: '音频', icon: 'music', bg: 'linear-gradient(145deg,#ff9b8e,#ef5f73)', fg: '#fff' }
    case 'pdf': return { label: 'PDF', icon: 'pdfreader', bg: 'linear-gradient(145deg,#ff7b7b,#e14444)', fg: '#fff' }
    case 'text': return { label: '文本', icon: 'txt', bg: 'linear-gradient(145deg,#7fd8b6,#31a87e)', fg: '#fff' }
    case 'office': return { label: 'Office', icon: 'office', bg: 'linear-gradient(145deg,#6ea8ff,#3c6ee8)', fg: '#fff' }
    case 'archive': return { label: '压缩包', icon: 'archive', bg: 'linear-gradient(145deg,#ffc36a,#e8902e)', fg: '#7a3e00' }
    default: return { label: '文件', icon: 'file', bg: 'linear-gradient(145deg,#a8b6d4,#71809e)', fg: '#fff' }
  }
}

export function fileGlyph(item: { name: string; ext?: string }): string {
  const e = extLower(item.name, item.ext)
  return e ? e.slice(0, 4).toUpperCase() : 'FILE'
}

export function formatBytes(n: number | undefined | null): string {
  if (n == null || !Number.isFinite(n) || n < 0) return '—'
  if (n < 1024) return `${n} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let v = n / 1024
  let i = 0
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++ }
  return `${v >= 100 ? v.toFixed(0) : v >= 10 ? v.toFixed(1) : v.toFixed(2)} ${units[i]}`
}

export function formatTime(ts: number | string | undefined | null): string {
  if (!ts) return ''
  const d = new Date(typeof ts === 'number' ? (ts < 1e12 ? ts * 1000 : ts) : ts)
  if (Number.isNaN(d.getTime())) return ''
  const now = new Date()
  const sameDay = d.toDateString() === now.toDateString()
  const hhmm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (sameDay) return `今天 ${hhmm}`
  if (d.getFullYear() === now.getFullYear()) return `${d.getMonth() + 1}月${d.getDate()}日 ${hhmm}`
  return `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`
}

export function parentPath(path: string): string {
  if (!path || path === '/') return '/'
  const i = path.lastIndexOf('/')
  return i <= 0 ? '/' : path.slice(0, i)
}

export function joinPath(parent: string, name: string): string {
  if (!parent || parent === '/') return '/' + name
  return parent.replace(/\/+$/, '') + '/' + name
}

export function pathName(path: string): string {
  if (!path || path === '/') return '/'
  return path.substring(path.lastIndexOf('/') + 1) || '/'
}