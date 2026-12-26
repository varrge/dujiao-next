import test from 'node:test'
import assert from 'node:assert/strict'
import { filterVisiblePersonalSections, isAffiliateAvailableOnSite } from '../src/utils/tenantFeature.ts'

const sections = [
  { key: 'overview' },
  { key: 'orders' },
  { key: 'affiliate' },
  { key: 'reseller' },
  { key: 'wallet' },
  { key: 'api' },
]

test('main site exposes affiliate entry and reseller console for reseller owners', () => {
  const visible = filterVisiblePersonalSections(sections, {
    isResellerTenant: false,
    canAccessResellerConsole: true,
  })
  assert.deepEqual(visible.map((item) => item.key), ['overview', 'orders', 'affiliate', 'reseller', 'wallet', 'api'])
})

test('agent store keeps its own agent center but hides main-site features', () => {
  const visible = filterVisiblePersonalSections(sections, {
    isResellerTenant: true,
    canAccessResellerConsole: true,
  })
  assert.deepEqual(visible.map((item) => item.key), ['overview', 'orders', 'reseller', 'wallet'])
})

test('agent center stays hidden until it is accessible', () => {
  const visible = filterVisiblePersonalSections(sections, {
    isResellerTenant: false,
    canAccessResellerConsole: false,
  })
  assert.equal(visible.some((item) => item.key === 'reseller'), false)
  assert.equal(visible.some((item) => item.key === 'affiliate'), true)
})

test('affiliate availability is the inverse of reseller tenant', () => {
  assert.equal(isAffiliateAvailableOnSite(false), true)
  assert.equal(isAffiliateAvailableOnSite(true), false)
})
