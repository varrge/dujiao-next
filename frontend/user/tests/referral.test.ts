import test from 'node:test'
import assert from 'node:assert/strict'
import { coinConfirmation, coinCount, itemPayableCents, referralLink, registrationReferral } from '../src/utils/referral.ts'
import { filterVisiblePersonalSections } from '../src/utils/tenantFeature.ts'

test('referral links carry only the optional code and stay within the current shop', () => {
  const link = new URL(referralLink('https://shop.example.com/me/referrals?invite=OLD', 'A+B&ref=x'))
  assert.equal(link.pathname, '/auth/register')
  assert.deepEqual([...link.searchParams.entries()], [['ref', 'A+B&ref=x']])
  assert.equal(registrationReferral(true, '  ABC  '), 'ABC')
  assert.equal(registrationReferral(true, ['first', 'second']), '')
  for (const mode of ['main', 'reseller', 'unknown'] as const) {
    const options = { mode, canAccessResellerConsole: true }
    const sections = [{ key: 'referrals' }]
    assert.equal(filterVisiblePersonalSections(sections, options).length, 0)
    assert.equal(filterVisiblePersonalSections(sections, { ...options, referralsEnabled: true }).length, mode === 'unknown' ? 0 : 1)
    assert.equal(registrationReferral(false, 'ABC'), '')
  }
})

test('coins apply to individual item prices after the coupon has been deducted', () => {
  assert.equal(itemPayableCents(10000, 1000, 500), 8500)
  assert.equal(itemPayableCents(3000, 0, undefined), 3000)
  assert.equal(itemPayableCents(1000, 0, 200), 800)
  assert.equal(itemPayableCents(1, 1, 0), 0)
  for (const value of [undefined, null, -1, Number.MAX_SAFE_INTEGER + 1, '500', 0.5, NaN]) {
    assert.equal(coinCount(value), 0)
  }
})

test('checkout confirms only the same coin count and final payable amount from both previews', () => {
  assert.deepEqual(coinConfirmation(500, 2500, 500, 2500), { expected_coins: 500, expected_total_cents: 2500 })
  assert.equal(coinConfirmation(500, 2500, 300, 2700), null)
  assert.equal(coinConfirmation(500, 2500, 400, 2500), null)
  assert.equal(coinConfirmation(500, 2500, 500, 2499), null)
  assert.equal(coinConfirmation(500, 2500, 0, 3000), null)
  assert.equal(coinConfirmation(500, null, 500, null), null)
  assert.equal(coinConfirmation(0, 2500, 0, 2500), null)
})
