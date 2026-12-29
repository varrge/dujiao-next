import type { ResellerCommissionPoint } from '../api/types'
import { amountToCents, centsToAmount } from './money.ts'

export const commissionChange = (current: string, previous: string) => {
  const now = amountToCents(current)
  const before = amountToCents(previous)
  if (now === null || before === null || !Number.isSafeInteger(now - before)) return null

  const delta = now - before
  // 退款可能使上期为负数，此时只展示差额，避免涨跌幅方向失真。
  return {
    delta: centsToAmount(delta),
    rate: before > 0 ? delta / before : null,
  }
}

export const commissionChart = (points: ResellerCommissionPoint[]) => {
  const amounts = points.map(point => Number(point.net))
  const high = Math.max(0, ...amounts)
  const low = Math.min(0, ...amounts)
  const span = high - low || 1
  const baseline = Math.abs(low) / span * 100

  return {
    baseline,
    bars: points.map(point => {
      const amount = Number(point.net)
      const height = Math.abs(amount) / span * 100
      return {
        ...point,
        amount,
        height,
        bottom: amount < 0 ? baseline - height : baseline,
      }
    }),
  }
}

// 入账日期属于服务器所在时区，不按浏览器的时区重新换日。
export const commissionPeriod = (start: string, weekly: boolean, asOf: string) => {
  if (!weekly) return start
  const sunday = new Date(start + 'T00:00:00Z')
  sunday.setUTCDate(sunday.getUTCDate() + 6)
  const end = sunday.toISOString().slice(0, 10)
  const today = asOf.slice(0, 10)
  return `${start} – ${end < today ? end : today}`
}

export const commissionTimestamp = (asOf: string) => {
  const offset = asOf.endsWith('Z') ? '' : asOf.slice(-6)
  return `${asOf.slice(5, 10).replace('-', '/')} ${asOf.slice(11, 16)} UTC${offset}`
}
