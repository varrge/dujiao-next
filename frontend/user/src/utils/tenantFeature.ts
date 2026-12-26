/**
 * 代理站与主站的能力差异。
 *
 * 代理站订单走代理自己的定价与差价利润，不参与主站推广返利（后端会在下单时清空 AFF 归因），
 * 因此不展示推广入口，也不生成推广链接；API 对接会返回主站供货价，同样只在主站提供。
 */

/** 只在主站提供的个人中心入口。 */
const MAIN_SITE_ONLY_SECTIONS = new Set(['affiliate', 'api'])

/** 当前站点是否提供推广返利能力。 */
export const isAffiliateAvailableOnSite = (isResellerTenant: boolean): boolean => !isResellerTenant

/** 按站点能力过滤个人中心侧栏入口。 */
export function filterVisiblePersonalSections<T extends { key: string }>(
  items: T[],
  options: { isResellerTenant: boolean; canAccessResellerConsole: boolean },
): T[] {
  return items.filter((item) => {
    if (item.key === 'reseller') return options.canAccessResellerConsole
    return !options.isResellerTenant || !MAIN_SITE_ONLY_SECTIONS.has(item.key)
  })
}
