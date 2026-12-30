// A registration referral is distinct from an invite-only access code or an affiliate click.
export const registrationReferral = (enabled: boolean, code: unknown) =>
  enabled === true && typeof code === 'string' ? code.trim() : ''

export const referralLink = (origin: string, code: string) => {
  const url = new URL('/auth/register', origin)
  url.searchParams.set('ref', code)
  return url.toString()
}

export const coinCount = (value: unknown): number =>
  typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : 0

// Both checkout previews have already applied coins to total_amount. Only send the
// values the customer actually saw, and require another confirmation if they changed.
export function coinConfirmation(coins: number, total: number | null, refreshedCoins: number, refreshedTotal: number | null) {
  if (!coinCount(coins) || total === null || !Number.isSafeInteger(total) || total <= 0 ||
    coins !== refreshedCoins || total !== refreshedTotal) return null
  return { expected_coins: coins, expected_total_cents: total }
}

export function itemPayableCents(price: number, coupon: number, coins: unknown) {
  return Math.max(0, price - coupon - coinCount(coins))
}
