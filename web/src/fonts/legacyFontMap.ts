// 旧项目 / 插件文本属性中常见的系统字体栈与内置字体的映射。
// 新项目统一使用内置 `CP <id>` 字体族；旧数据读取时仍能正常渲染并平滑升级。
export const LEGACY_FONT_MAP: Record<string, string> = {
  'microsoft yahei': 'noto-sans-sc-400',
  'microsoft yahei ui': 'noto-sans-sc-400',
  '微软雅黑': 'noto-sans-sc-400',
  'pingfang sc': 'noto-sans-sc-400',
  '苹方': 'noto-sans-sc-400',
  'heiti sc': 'noto-sans-sc-400',
  'simhei': 'noto-sans-sc-400',
  '黑体': 'noto-sans-sc-400',
  'segoe ui': 'noto-sans-sc-400',
  'segoe ui variable text': 'noto-sans-sc-400',
  'system-ui': 'noto-sans-sc-400',
  'sans-serif': 'noto-sans-sc-400',
  'arial': 'noto-sans-sc-400',
  'helvetica': 'noto-sans-sc-400',
  'helvetica neue': 'noto-sans-sc-400',
  'roboto': 'font-roboto',
  'inter': 'font-inter',
  'serif': 'noto-serif-sc-400',
  'times new roman': 'noto-serif-sc-400',
  'simsun': 'noto-serif-sc-400',
  'songti sc': 'noto-serif-sc-400',
  '宋体': 'noto-serif-sc-400',
  'fangsong': 'noto-serif-sc-400',
  '仿宋': 'noto-serif-sc-400',
  'kaiti': 'lxgw-wenkai-400',
  'kaiti sc': 'lxgw-wenkai-400',
  'stkaiti': 'lxgw-wenkai-400',
  '楷体': 'lxgw-wenkai-400',
  'monospace': 'font-jetbrains-mono',
  'consolas': 'font-jetbrains-mono',
  'menlo': 'font-jetbrains-mono',
  'courier new': 'font-courier-prime',
  'courier': 'font-courier-prime'
}

// 旧版 /fonts/index.json 中已经改名或不再存在的 value
export const LEGACY_FONT_VALUE_MAP: Record<string, string> = {
  'zcool-kuaile-regular': 'zcool-kuaile-400',
  'zcool-xiaowei-regular': 'zcool-xiaowei-400'
}

export function legacyFontId(token: string): string {
  const t = String(token || '').trim()
  if (!t) return ''
  return LEGACY_FONT_VALUE_MAP[t] || LEGACY_FONT_VALUE_MAP[t.toLowerCase()] || LEGACY_FONT_MAP[t.toLowerCase()] || ''
}