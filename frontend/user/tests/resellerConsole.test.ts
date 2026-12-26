import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  buildResellerInviteLinks,
  canRenderResellerConsoleModule,
  formatResellerWorkbenchAmount,
  getResellerConsoleState,
  resolveResellerConsoleModule,
  sumResellerWorkbenchOrders,
} from '../src/utils/resellerConsole.ts'

test('reseller console route gate blocks active-only modules until profile is active', () => {
  const pendingState = getResellerConsoleState({
    opened: true,
    can_apply: false,
    profile: { status: 'pending_review' },
    domains: [],
  } as any)
  const activeState = getResellerConsoleState({
    opened: true,
    can_apply: false,
    profile: { status: 'active' },
    domains: [],
  } as any)

  assert.equal(resolveResellerConsoleModule('/reseller/products'), 'products')
  assert.equal(canRenderResellerConsoleModule('/reseller/apply', pendingState), true)
  assert.equal(canRenderResellerConsoleModule('/reseller', pendingState), true)
  assert.equal(canRenderResellerConsoleModule('/reseller/products', pendingState), false)
  assert.equal(canRenderResellerConsoleModule('/reseller/products', activeState), true)
})

test('agent management pages are only available to active agents', () => {
  const stateOf = (status: string) => getResellerConsoleState({ opened: true, can_apply: false, profile: { status }, domains: [] } as any)
  for (const [path, module] of [
    ['/reseller/downlines', 'downlines'],
    ['/reseller/downline-orders', 'downline-orders'],
    ['/reseller/members', 'members'],
  ] as const) {
    assert.equal(resolveResellerConsoleModule(path), module)
    assert.equal(canRenderResellerConsoleModule(path, stateOf('disabled')), false)
    assert.equal(canRenderResellerConsoleModule(path, stateOf('active')), true)
  }
})

test('workbench totals keep currencies apart', () => {
  const rows = [
    { currency: 'CNY', orders: 2, revenue: '110.00', commission: '10.00' },
    { currency: 'USD', orders: 1, revenue: '5.50', commission: '0.50' },
  ]
  assert.equal(formatResellerWorkbenchAmount(rows, 'commission'), '10.00 CNY / 0.50 USD')
  assert.equal(sumResellerWorkbenchOrders(rows), 3)
  assert.equal(formatResellerWorkbenchAmount([], 'revenue'), '0.00')
  assert.equal(sumResellerWorkbenchOrders(undefined), 0)
})

test('invite links only use the agent own store domain', () => {
  assert.equal(buildResellerInviteLinks(''), null)
  assert.deepEqual(buildResellerInviteLinks('hello.example.com'), {
    member: 'https://hello.example.com/auth/register',
    agent: 'https://hello.example.com/auth/register?redirect=/reseller/apply',
  })
})

test('storefront wording never mentions distribution levels or the main site', () => {
  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const text = readFileSync(new URL(`../src/i18n/locales/${locale}.json`, import.meta.url), 'utf8')
    assert.doesNotMatch(text, /分销|分銷|主站|二级|二級|main site/i, locale)
  }
})
