import type { AdminActivityDay } from '../../api/modules'

export interface ActivityChartModel {
  operationPoints: string
  userPoints: string
  maxOperations: number
  maxActiveUsers: number
}

function points(values: number[], width: number, height: number): string {
  if (!values.length) return ''
  const max = Math.max(1, ...values)
  const padX = 14
  const padY = 12
  return values.map((value, i) => {
    const x = values.length === 1 ? width / 2 : padX + i * (width - padX * 2) / (values.length - 1)
    const y = height - padY - (value / max) * (height - padY * 2)
    return `${x.toFixed(1)},${y.toFixed(1)}`
  }).join(' ')
}

/** 两条线分别归一化，避免操作数远大于活跃人数时用户趋势被压成直线。 */
export function buildActivityChart(days: AdminActivityDay[], width = 720, height = 170): ActivityChartModel {
  return {
    operationPoints: points(days.map(d => d.operations), width, height),
    userPoints: points(days.map(d => d.activeUsers), width, height),
    maxOperations: Math.max(0, ...days.map(d => d.operations)),
    maxActiveUsers: Math.max(0, ...days.map(d => d.activeUsers))
  }
}

export function activityDateLabel(date: string): string {
  const parts = date.split('-')
  return parts.length === 3 ? `${Number(parts[1])}/${Number(parts[2])}` : date
}
