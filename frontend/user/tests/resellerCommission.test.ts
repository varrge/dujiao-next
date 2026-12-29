import test from 'node:test'
import assert from 'node:assert/strict'
import {
  commissionChange,
  commissionChart,
  commissionPeriod,
  commissionTimestamp,
} from '../src/utils/resellerCommission.ts'

test('commission comparisons use cents and omit rates for zero or negative bases', () => {
  assert.deepEqual(commissionChange('0.30', '0.20'), { delta: '0.10', rate: 0.5 })
  assert.deepEqual(commissionChange('-0.25', '1.00'), { delta: '-1.25', rate: -1.25 })
  assert.deepEqual(commissionChange('2.10', '0.00'), { delta: '2.10', rate: null })
  assert.deepEqual(commissionChange('-1.10', '-2.00'), { delta: '0.90', rate: null })
  assert.deepEqual(commissionChange('0', '0'), { delta: '0.00', rate: null })
  assert.equal(commissionChange('1.00', ''), null)
})

test('commission bars share a zero line and keep refunds below it', () => {
  const chart = (...values: string[]) => commissionChart(values.map(net => ({ start: '2026-01-01', net })))
  const mixed = chart('-1.00', '0.00', '3.00')
  assert.equal(mixed.baseline, 25)
  assert.deepEqual(mixed.bars.map(bar => [bar.bottom, bar.height]), [[0, 25], [25, 0], [25, 75]])
  assert.equal(chart('-1.00').baseline, 100)
  assert.equal(chart('0.00').bars[0]?.height, 0)
  assert.equal(chart('9.99').bars[0]?.height, 100)
})

test('commission dates stay in the reporting timezone and the current week ends today', () => {
  const asOf = '2027-01-01T00:20:00+08:00'
  assert.equal(commissionTimestamp(asOf), '01/01 00:20 UTC+08:00')
  assert.equal(commissionTimestamp('2027-01-01T01:00:00.123Z'), '01/01 01:00 UTC')
  assert.equal(commissionPeriod('2026-12-31', false, asOf), '2026-12-31')
  assert.equal(commissionPeriod('2026-12-21', true, asOf), '2026-12-21 – 2026-12-27')
  assert.equal(commissionPeriod('2026-12-28', true, asOf), '2026-12-28 – 2027-01-01')
})
