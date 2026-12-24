// weather 工具函数固化（2026-12-22 IP 定位天气）：多坐标 URL 构造 / 响应归一化 / 单块解析。
// 这些纯函数是 store 多点编排的地基；Open-Meteo 双形态（单坐标=对象、多坐标=数组）
// 与字段兜底的正确性直接决定天气卡渲染。
import { describe, it, expect } from 'vitest'
import { buildForecastUrl, buildAqiUrl, normalizeForecastResponse, parseForecast } from './weather'

describe('buildForecastUrl', () => {
  it('单坐标：经纬度为单值、含 15 天预报参数', () => {
    const u = buildForecastUrl([{ name: '西安', lat: 34.3416, lon: 108.9398 }])
    expect(u).toContain('api.open-meteo.com/v1/forecast')
    expect(u).toContain('latitude=34.3416&longitude=108.9398')
    expect(u).toContain('forecast_days=15')
    expect(u).not.toContain('latitude=34.3416,')
  })
  it('多坐标：逗号分隔一次请求（country 模式核心）', () => {
    const u = buildForecastUrl([
      { name: '华盛顿', lat: 38.9, lon: -77.04 },
      { name: '纽约', lat: 40.71, lon: -74.01 },
      { name: '芝加哥', lat: 41.88, lon: -87.63 }
    ])
    expect(u).toContain('latitude=38.9,40.71,41.88')
    expect(u).toContain('longitude=-77.04,-74.01,-87.63')
  })
})

describe('buildAqiUrl', () => {
  it('空气质量端点单坐标', () => {
    const u = buildAqiUrl({ name: '杭州', lat: 30.27, lon: 120.15 })
    expect(u).toContain('air-quality-api.open-meteo.com/v1/air-quality')
    expect(u).toContain('latitude=30.27&longitude=120.15')
    expect(u).toContain('current=us_aqi')
  })
})

describe('normalizeForecastResponse', () => {
  it('单坐标对象 → [obj]；多坐标数组原样', () => {
    const obj = { current: { temperature_2m: 5 } }
    expect(normalizeForecastResponse(obj)).toEqual([obj])
    const arr = [obj, { current: {} }]
    expect(normalizeForecastResponse(arr)).toEqual(arr)
  })
})

describe('parseForecast', () => {
  const fixture = {
    current: {
      temperature_2m: 5.4, apparent_temperature: 2.1, weather_code: 2,
      wind_speed_10m: 12.3, wind_direction_10m: 45, relative_humidity_2m: 40.2
    },
    hourly: { time: [], temperature_2m: [], weather_code: [] },
    daily: {
      time: ['2026-12-22', '2026-12-23'], weather_code: [1, 61],
      temperature_2m_max: [8, 4], temperature_2m_min: [-2, 0],
      precipitation_probability_max: [0, 80]
    }
  }
  const target = { name: '北京', lat: 39.9, lon: 116.4 }

  it('当前天气字段解析与取整', () => {
    const p = parseForecast(fixture, target)
    expect(p.current.temp).toBe(5)
    expect(p.current.feels).toBe(2)
    expect(p.current.desc).toBe('多云')
    expect(p.current.wind).toBe(12)
    expect(p.current.humidity).toBe(40)
    expect(p.current.aqi).toBe(-1) // AQI 由 store 单独补拉
    expect(p.current.high).toBe(8)
    expect(p.current.low).toBe(-2)
    expect(p.name).toBe('北京')
    expect(p.key).toBe('39.9,116.4')
  })

  it('daily 标签：今天/明天 + 降水概率', () => {
    const p = parseForecast(fixture, target)
    expect(p.days.map(d => d.label)).toEqual(['今天', '明天'])
    expect(p.days[1].p).toBe(80)
    expect(p.days[1].icon).toBeTruthy()
  })

  it('空/垃圾输入不抛异常、有兜底值', () => {
    const p = parseForecast({}, target)
    expect(p.current.temp).toBe(0)
    expect(p.current.desc).toBe('未知')
    expect(p.hours).toEqual([])
    expect(p.days).toEqual([])
    const p2 = parseForecast(null, target)
    expect(p2.current.icon).toBeTruthy()
    expect(p2.current.desc).toBe('未知')
  })
})