import { describe, expect, it } from 'vitest'
import { activityDateLabel, buildActivityChart } from './activity'

const days = [
  { date: '2026-12-23', operations: 0, activeUsers: 0, newUsers: 0 },
  { date: '2026-12-24', operations: 10, activeUsers: 2, newUsers: 1 }
]

describe('buildActivityChart', () => {
  it('生成首尾两个坐标并保留零值', () => {
    const chart = buildActivityChart(days, 720, 170)
    expect(chart.operationPoints.split(' ')).toHaveLength(2)
    expect(chart.userPoints.split(' ')).toHaveLength(2)
    expect(chart.maxOperations).toBe(10)
    expect(chart.maxActiveUsers).toBe(2)
    expect(chart.operationPoints.startsWith('14.0,158.0')).toBe(true)
  })

  it('空数据不产生非法 SVG 坐标', () => {
    expect(buildActivityChart([])).toMatchObject({ operationPoints: '', userPoints: '', maxOperations: 0 })
  })
})

describe('activityDateLabel', () => {
  it('格式化为月日', () => {
    expect(activityDateLabel('2026-12-04')).toBe('12/4')
    expect(activityDateLabel('unknown')).toBe('unknown')
  })
})
