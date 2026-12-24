// 天气数据 store：桌面天气卡 / 日历天气条 / 小组件天气卡的单一数据源。
// 定位双模式（2026-12-22 IP 定位天气）：
//   auto   —— 服务端离线 IP 定位 GET /api/weather/locate（ip2region xdb，运行期零外呼、
//             访客 IP 不出本机）：city → 单城天气；country → 该国主要城市多城天气
//             （Open-Meteo 多坐标一次请求）；unknown（私网/IPv6/库未命中）→ 降级手动城市。
//   manual —— 用户手选城市（下拉，localStorage 持久化，原行为）。
// 天气数据仍由浏览器直连 Open-Meteo（CSP 已放行两台主机，多坐标同域零 CSP 改动）；
// AQI 仅单城模式拉取（多城需 N 次请求，不值）。30 分钟 TTL 内复用缓存。
import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import {
  CITIES, buildForecastUrl, buildAqiUrl, normalizeForecastResponse, parseForecast,
  type WxTarget, type PlaceWeather, type LocInfo
} from '../utils/weather'
import { get } from '../api/http'

const TTL = 30 * 60 * 1000
const CITY_KEY = 'cp_wx_city'
const MODE_KEY = 'cp_wx_mode'
/** 城市下拉中「自动(IP)」选项的哨兵值 */
export const AUTO_CITY = '__auto__'

const EMPTY_CURRENT = { temp: 0, feels: 0, desc: '', icon: '', wind: 0, windDir: '', humidity: 0, aqi: -1, high: null, low: null }

export const useWeatherStore = defineStore('weather', () => {
  const mode = ref<'auto' | 'manual'>(localStorage.getItem(MODE_KEY) === 'manual' ? 'manual' : 'auto')
  const city = ref(localStorage.getItem(CITY_KEY) || CITIES[0].name)
  const status = ref<'idle' | 'loading' | 'ok' | 'error'>('idle')
  const err = ref('')
  /** 多地点数据：单城模式长度 1；country 模式 = 主要城市列表（首都/首城在首位） */
  const places = ref<PlaceWeather[]>([])
  const locInfo = ref<LocInfo | null>(null)
  const updatedAt = ref(0)

  // 兼容别名：旧消费点（WinDateBox 等）只看首个地点，语义与改造前一致
  const current = computed(() => places.value[0]?.current ?? EMPTY_CURRENT)
  const hours = computed(() => places.value[0]?.hours ?? [])
  const days = computed(() => places.value[0]?.days ?? [])
  /** country 多城模式（列表渲染开关） */
  const isCountry = computed(() => locInfo.value?.mode === 'country' && places.value.length > 1)
  /** 标题展示名：city=解析出的城市名；country=国名；manual/降级=所选城市 */
  const cityName = computed(() => {
    if (isCountry.value) return locInfo.value?.countryName || '多城市'
    return places.value[0]?.name || city.value
  })

  let reqSeq = 0 // 请求序号防竞态：仅最新一次响应可落地

  async function load(force = false) {
    if (!force && status.value === 'ok' && Date.now() - updatedAt.value < TTL) return
    const seq = ++reqSeq
    if (status.value !== 'ok') { status.value = 'loading'; err.value = '' } // ok 状态下刷新保留旧数据直到新数据落地
    try {
      // 1) 确定目标坐标：auto → 服务端定位；unknown/定位失败/手动 → 手动所选城市
      let targets: WxTarget[] = []
      let info: LocInfo | null = null
      let single = false // 仅单城拉 AQI
      if (mode.value === 'auto') {
        try {
          const r: any = await get('/weather/locate')
          if (seq !== reqSeq) return
          info = { mode: r?.mode || 'unknown', countryName: r?.country?.name }
          if (r?.mode === 'city' && r.city?.lat != null && r.city?.lon != null) {
            targets = [{ name: r.city.name || city.value, lat: r.city.lat, lon: r.city.lon }]
            single = true
          } else if (r?.mode === 'country' && Array.isArray(r.cities) && r.cities.length) {
            targets = r.cities.map((c: any) => ({ name: c.name, lat: c.lat, lon: c.lon }))
          } else {
            info = { mode: 'unknown' }
          }
        } catch { info = { mode: 'unknown' } } // 定位端点不可用（未登录/服务降级）→ 回落手动城市
      }
      if (!targets.length) {
        const c = CITIES.find(x => x.name === city.value) || CITIES[0]
        targets = [{ name: c.name, lat: c.lat, lon: c.lon }]
        info = { mode: 'city', fallback: true }
        single = true
      }
      // 2) Open-Meteo 预报：多坐标一次请求（响应数组），单坐标对象——归一化后与 targets 对齐
      const r = await fetch(buildForecastUrl(targets), { signal: AbortSignal.timeout(10000) })
      if (!r.ok) throw new Error('http ' + r.status)
      const blocks = normalizeForecastResponse(await r.json())
      if (seq !== reqSeq) return
      if (blocks.length !== targets.length) throw new Error('预报响应数量与请求不符')
      const ps: PlaceWeather[] = blocks.map((b, i) => parseForecast(b, targets[i]))
      // 3) AQI：仅单城；失败只隐藏徽章不阻塞
      if (single && ps.length === 1) {
        try {
          const ar = await fetch(buildAqiUrl(targets[0]), { signal: AbortSignal.timeout(8000) })
          const aj: any = await ar.json()
          if (seq === reqSeq && aj?.current?.us_aqi != null) ps[0].current.aqi = Math.round(Number(aj.current.us_aqi))
        } catch { /* AQI 不可用则隐藏 */ }
      }
      places.value = ps
      locInfo.value = info
      status.value = 'ok'
      updatedAt.value = Date.now()
    } catch {
      if (seq === reqSeq) { status.value = 'error'; err.value = '暂无法获取天气（离线或网络不可达）' }
    }
  }

  /** 选择城市 = 切入 manual 模式并持久化（下拉里选具体城市即放弃自动定位） */
  function setCity(name: string) {
    city.value = name
    localStorage.setItem(CITY_KEY, name)
    if (mode.value !== 'manual') { mode.value = 'manual'; localStorage.setItem(MODE_KEY, 'manual') }
    void load(true)
  }
  function setMode(m: 'auto' | 'manual') {
    if (mode.value === m) return
    mode.value = m
    localStorage.setItem(MODE_KEY, m)
    void load(true)
  }
  function refresh() { void load(true) }

  return {
    mode, city, status, err, places, locInfo, updatedAt,
    current, hours, days, isCountry, cityName,
    load, setCity, setMode, refresh
  }
})

// 类型再导出：旧代码可能从 store 引类型（保持导入路径兼容）
export type { WxCurrent, WxHour, WxDay, PlaceWeather, LocInfo } from '../utils/weather'