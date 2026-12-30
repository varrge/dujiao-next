/**
 * 分销子站与主站的能力差异。
 *
 * 分销子站订单走子站定价与差价利润，不参与主站推广返利（后端会在下单时清空 AFF 归因），
 * 因此子站不展示推广入口，也不生成推广链接。
 */

type TenantMode = 'main' | 'reseller' | 'unknown'

/** 配置未加载或无法识别时，不授予主站能力。 */
export function resolveTenantMode(mode: unknown): TenantMode {
  const value = typeof mode === 'string' ? mode.trim().toLowerCase() : ''
  return value === 'main' || value === 'reseller' ? value : 'unknown'
}

/** 按站点能力过滤个人中心侧栏入口。 */
export function filterVisiblePersonalSections<T extends { key: string }>(
  items: T[],
  options: { mode: TenantMode; canAccessResellerConsole: boolean; canApplyAtStore?: boolean; referralsEnabled?: boolean },
): T[] {
  return items.filter((item) => {
    if (item.key === 'reseller') return options.mode === 'reseller' ? options.canApplyAtStore === true : options.canAccessResellerConsole
    if (item.key === 'referrals') return options.mode !== 'unknown' && options.referralsEnabled === true
    if (item.key === 'affiliate' || item.key === 'api') return options.mode === 'main'
    return true
  })
}
