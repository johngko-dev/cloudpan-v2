// 天气共享工具：城市表 + WMO 码映射 + 风向（从 WxCard 抽出，桌面卡/日历天气条/小组件共用）
// 2026-12-22 起新增「IP 定位天气」支撑：目标坐标类型 + Open-Meteo 多坐标 URL 构造 +
// 响应归一化 + 单块解析（纯函数，配 weather.spec.ts 单测；store 只做编排）。
export interface City { name: string; lat: number; lon: number }

export const CITIES: City[] = [
  { name: '北京', lat: 39.9042, lon: 116.4074 },
  { name: '上海', lat: 31.2304, lon: 121.4737 },
  { name: '广州', lat: 23.1291, lon: 113.2644 },
  { name: '深圳', lat: 22.5431, lon: 114.0579 },
  { name: '成都', lat: 30.5728, lon: 104.0668 },
  { name: '杭州', lat: 30.2741, lon: 120.1551 },
  { name: '西安', lat: 34.3416, lon: 108.9398 },
  { name: '哈尔滨', lat: 45.8038, lon: 126.535 }
]

// WMO 天气码 → 中文（Open-Meteo weather_code）
export const WMO: Record<number, string> = { 0: '晴', 1: '大致晴', 2: '多云', 3: '阴', 45: '雾', 48: '雾凇', 51: '毛毛雨', 53: '毛毛雨', 55: '毛毛雨', 61: '小雨', 63: '中雨', 65: '大雨', 66: '冻雨', 67: '冻雨', 71: '小雪', 73: '中雪', 75: '大雪', 77: '雪粒', 80: '阵雨', 81: '阵雨', 82: '强阵雨', 85: '阵雪', 86: '阵雪', 95: '雷雨', 96: '雷雨冰雹', 99: '雷雨冰雹' }

export function wmoIcon(code: number, hour?: number): string {
  const night = hour != null && (hour < 6 || hour >= 19)
  if (code === 0) return night ? '🌙' : '☀️'
  if (code <= 2) return code === 1 ? '🌤️' : '⛅'
  if (code === 3) return '☁️'
  if (code >= 45 && code <= 48) return '🌫️'
  if (code >= 71 && code <= 77) return '🌨️'
  if (code >= 80 && code <= 86) return '🌦️'
  if (code >= 95) return '⛈️'
  return '🌧️'
}

export const WIND8 = ['北', '东北', '东', '东南', '南', '西南', '西', '西北']

export function windDir(deg: number): string {
  return WIND8[Math.round(deg / 45) % 8]
}

// ---- IP 定位天气（2026-12-22）----

/** 定位目标（服务端 /api/weather/locate 返回的城市，或手动选择的 CITIES 条目） */
export interface WxTarget { name: string; lat: number; lon: number }

export interface WxCurrent {
  temp: number; feels: number; desc: string; icon: string
  wind: number; windDir: string; humidity: number
  aqi: number // -1 = 不可用（UI 隐藏徽章）
  high: number | null; low: number | null
}
export interface WxHour { t: string; d: number; icon: string }
export interface WxDay { date: string; label: string; icon: string; p: number | null; lo: number; hi: number }
export interface PlaceWeather {
  key: string // 坐标指纹（lat,lon），列表渲染的 key
  name: string
  lat: number; lon: number
  current: WxCurrent
  hours: WxHour[]
  days: WxDay[]
}
/** 定位信息（store.locInfo）：fallback=true 表示 auto 模式未能定位、已降级为手动城市 */
export interface LocInfo { mode: 'city' | 'country' | 'unknown'; countryName?: string; fallback?: boolean }

/** Open-Meteo 预报端点：多坐标 = 逗号分隔一次请求（响应为数组），单坐标为对象。
 *  只声明用到的字段；同域名已被 CSP connect-src 放行，多城模式 CSP 零改动。 */
export function buildForecastUrl(targets: WxTarget[]): string {
  const lats = targets.map(t => t.lat).join(',')
  const lons = targets.map(t => t.lon).join(',')
  return `https://api.open-meteo.com/v1/forecast?latitude=${lats}&longitude=${lons}&timezone=auto`
    + '&current=temperature_2m,apparent_temperature,weather_code,wind_speed_10m,wind_direction_10m,relative_humidity_2m'
    + '&hourly=temperature_2m,weather_code&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max&forecast_days=15'
}

/** 空气质量端点（单坐标；仅城市模式拉取，失败只隐藏徽章） */
export function buildAqiUrl(t: WxTarget): string {
  return `https://air-quality-api.open-meteo.com/v1/air-quality?latitude=${t.lat}&longitude=${t.lon}&current=us_aqi`
}

/** 多坐标响应为数组、单坐标为对象——归一化为数组（每坐标一块，与 targets 对齐） */
export function normalizeForecastResponse(j: unknown): any[] {
  return Array.isArray(j) ? j : [j]
}

/** 解析单个 Open-Meteo 响应块 → PlaceWeather。
 *  外层字段可选（接口可能整块缺省），内层数组必给；缺省一律有兜底值。 */
export function parseForecast(j: any, target: WxTarget): PlaceWeather {
  const cur: any = j?.current ?? {}
  const code = Number(cur.weather_code ?? -1)
  // 逐时：从当前整点起取 8 格
  const hNow = new Date().getHours()
  const hourly = j?.hourly
  const hTimes: string[] = hourly?.time || []
  const start = hTimes.findIndex(t => Number((t.split('T')[1] || '0:0').split(':')[0]) >= hNow)
  const hs: WxHour[] = []
  for (let i = Math.max(0, start); i < Math.max(0, start) + 8 && i < hTimes.length; i++) {
    const hh = Number((hTimes[i].split('T')[1] || '0:0').split(':')[0])
    hs.push({ t: String(hh).padStart(2, '0') + ':00', d: Math.round(Number(hourly?.temperature_2m[i] ?? 0)), icon: wmoIcon(Number(hourly?.weather_code[i] ?? -1), hh) })
  }
  // 15 天：今天/明天/周X
  const ds: WxDay[] = []
  const daily = j?.daily
  const dTimes: string[] = daily?.time || []
  for (let i = 0; i < dTimes.length; i++) {
    const dt = new Date(dTimes[i] + 'T12:00:00')
    const wd = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'][dt.getDay()]
    const p = daily?.precipitation_probability_max?.[i]
    ds.push({
      date: dTimes[i],
      label: i === 0 ? '今天' : i === 1 ? '明天' : wd,
      icon: wmoIcon(Number(daily?.weather_code[i] ?? -1)),
      p: p != null ? Math.round(Number(p)) : null,
      lo: Math.round(Number(daily?.temperature_2m_min[i] ?? 0)),
      hi: Math.round(Number(daily?.temperature_2m_max[i] ?? 0))
    })
  }
  return {
    key: `${target.lat},${target.lon}`,
    name: target.name,
    lat: target.lat,
    lon: target.lon,
    current: {
      temp: Math.round(Number(cur.temperature_2m ?? 0)),
      feels: Math.round(Number(cur.apparent_temperature ?? cur.temperature_2m ?? 0)),
      desc: WMO[code] ?? '未知',
      icon: wmoIcon(code),
      wind: Math.round(Number(cur.wind_speed_10m ?? 0)),
      windDir: windDir(Number(cur.wind_direction_10m ?? 0)),
      humidity: Math.round(Number(cur.relative_humidity_2m ?? 0)),
      aqi: -1,
      high: ds.length ? ds[0].hi : null,
      low: ds.length ? ds[0].lo : null
    },
    hours: hs,
    days: ds
  }
}