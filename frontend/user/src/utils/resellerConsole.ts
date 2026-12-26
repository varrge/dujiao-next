import type { ResellerManagementSnapshotData, ResellerWorkbenchTotalsData } from '../api'

export type ResellerModuleKey =
  | 'apply'
  | 'dashboard'
  | 'domains'
  | 'site'
  | 'products'
  | 'orders'
  | 'downlines'
  | 'downline-orders'
  | 'members'
  | 'finance'
  | 'ledger'
  | 'withdraws'

export type ResellerConsoleModuleState = {
  visible: boolean
  enabled: boolean
  reason?: string
}

export type ResellerConsoleState = {
  opened: boolean
  profileStatus: 'not_opened' | 'pending_review' | 'active' | 'rejected' | 'disabled' | 'unknown'
  canApply: boolean
  modules: Record<ResellerModuleKey, ResellerConsoleModuleState>
}

const activeModules: ResellerModuleKey[] = [
  'dashboard',
  'domains',
  'site',
  'products',
  'orders',
  'downlines',
  'downline-orders',
  'members',
  'finance',
  'ledger',
  'withdraws',
]

const pathModuleMap: Record<string, ResellerModuleKey> = {
  apply: 'apply',
  domains: 'domains',
  site: 'site',
  products: 'products',
  orders: 'orders',
  downlines: 'downlines',
  'downline-orders': 'downline-orders',
  members: 'members',
  finance: 'finance',
  ledger: 'ledger',
  withdraws: 'withdraws',
}

export const getResellerConsoleState = (snapshot?: ResellerManagementSnapshotData | null): ResellerConsoleState => {
  const status = snapshot?.profile?.status || (snapshot?.opened ? 'unknown' : 'not_opened')
  const profileStatus = status as ResellerConsoleState['profileStatus']
  const canApply = snapshot?.can_apply === true
  const modules = {} as Record<ResellerModuleKey, ResellerConsoleModuleState>

  modules.apply = { visible: true, enabled: canApply || profileStatus !== 'active' }
  for (const key of activeModules) {
    modules[key] = {
      visible: true,
      enabled: profileStatus === 'active',
      reason: profileStatus === 'active' ? undefined : profileStatus,
    }
  }

  return {
    opened: snapshot?.opened === true,
    profileStatus,
    canApply,
    modules,
  }
}

export const resolveResellerConsoleModule = (path: string): ResellerModuleKey => {
  const cleanPath = String(path || '').split(/[?#]/)[0]?.replace(/\/+$/, '') || '/reseller'
  if (cleanPath === '/reseller') return 'dashboard'
  const segment = cleanPath.replace(/^\/reseller\/?/, '').split('/')[0] || ''
  return pathModuleMap[segment] || 'dashboard'
}

export const canRenderResellerConsoleModule = (
  path: string,
  state: ResellerConsoleState,
) => {
  const module = resolveResellerConsoleModule(path)
  if (module === 'apply' || module === 'dashboard') return true
  return state.modules[module]?.enabled === true
}

export const formatResellerConsoleDate = (raw?: string | null) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString()
}

export const formatResellerConsoleAmount = (amount?: string | number | null, currency?: string | null) => {
  if (amount === undefined || amount === null || amount === '') return '-'
  const num = typeof amount === 'number' ? amount : Number(amount)
  let value: string
  if (Number.isFinite(num)) {
    const decimals = (String(amount).split('.')[1] || '').length
    value = num.toLocaleString('en-US', {
      minimumFractionDigits: 2,
      maximumFractionDigits: Math.max(2, Math.min(decimals, 8)),
    })
  } else {
    value = String(amount)
  }
  return currency ? `${value} ${currency}` : value
}

/** 工作台金额按币种分别累计，多币种时并列显示，不做换算。 */
export const formatResellerWorkbenchAmount = (
  rows: ResellerWorkbenchTotalsData[] | undefined,
  field: 'revenue' | 'commission',
) => {
  if (!rows?.length) return formatResellerConsoleAmount(0)
  return rows.map((row) => formatResellerConsoleAmount(row[field], row.currency)).join(' / ')
}

export const sumResellerWorkbenchOrders = (rows: ResellerWorkbenchTotalsData[] | undefined) =>
  (rows || []).reduce((sum, row) => sum + row.orders, 0)

/** 邀请链接只用代理自己的店铺域名；未分配域名时不生成。 */
export const buildResellerInviteLinks = (storeDomain?: string) => {
  const domain = String(storeDomain || '').trim()
  if (!domain) return null
  return {
    member: `https://${domain}/auth/register`,
    agent: `https://${domain}/auth/register?redirect=/reseller/apply`,
  }
}

export const resellerAmountSign = (amount?: string | number | null): 'positive' | 'negative' | 'zero' => {
  const num = typeof amount === 'number' ? amount : Number(amount)
  if (!Number.isFinite(num) || num === 0) return 'zero'
  return num > 0 ? 'positive' : 'negative'
}

export const resellerProfitStatusKey = (status?: string) => {
  if (status === 'credited') return 'credited'
  if (status === 'pending') return 'pending'
  if (status === 'unavailable') return 'unavailable'
  return 'unknown'
}

export const resellerOrderStatusTone = (status?: string) => {
  if (status === 'paid' || status === 'completed' || status === 'delivered') return 'success'
  if (status === 'pending_payment') return 'warning'
  if (status === 'refunded' || status === 'partially_refunded' || status === 'canceled') return 'neutral'
  return 'info'
}

// 纯 CSS/SVG 可视化共用调色板（明暗主题均可读）
export const RESELLER_CHART_PALETTE = [
  '#6366f1',
  '#10b981',
  '#f59e0b',
  '#0ea5e9',
  '#ec4899',
  '#8b5cf6',
  '#14b8a6',
  '#ef4444',
]

export const resellerCurrencyColor = (index: number): string =>
  RESELLER_CHART_PALETTE[index % RESELLER_CHART_PALETTE.length] ?? '#6366f1'
