const RESELLER_PROFILE_STATUS_PENDING_REVIEW = 'pending_review'
const RESELLER_PROFILE_STATUS_ACTIVE = 'active'
const RESELLER_PROFILE_STATUS_REJECTED = 'rejected'
const RESELLER_PROFILE_STATUS_DISABLED = 'disabled'

const RESELLER_DOMAIN_STATUS_PENDING_REVIEW = 'pending_review'
const RESELLER_DOMAIN_STATUS_ACTIVE = 'active'
const RESELLER_DOMAIN_STATUS_DISABLED = 'disabled'

export const getResellerProfileStatusKey = (status?: string) => {
  if (status === RESELLER_PROFILE_STATUS_PENDING_REVIEW) return 'pendingReview'
  if (status === RESELLER_PROFILE_STATUS_ACTIVE) return 'active'
  if (status === RESELLER_PROFILE_STATUS_REJECTED) return 'rejected'
  if (status === RESELLER_PROFILE_STATUS_DISABLED) return 'disabled'
  return 'unknown'
}

export const getResellerProfileActionState = (status?: string) => ({
  canApprove: status === RESELLER_PROFILE_STATUS_PENDING_REVIEW || status === RESELLER_PROFILE_STATUS_REJECTED,
  canReject: status === RESELLER_PROFILE_STATUS_PENDING_REVIEW,
  canDisable:
    status === RESELLER_PROFILE_STATUS_PENDING_REVIEW ||
    status === RESELLER_PROFILE_STATUS_ACTIVE ||
    status === RESELLER_PROFILE_STATUS_REJECTED,
  canRestore: status === RESELLER_PROFILE_STATUS_DISABLED,
})

export const getResellerDomainActionState = (status?: string) => ({
  canApprove: status === RESELLER_DOMAIN_STATUS_PENDING_REVIEW || status === RESELLER_DOMAIN_STATUS_DISABLED,
  canDisable: status === RESELLER_DOMAIN_STATUS_PENDING_REVIEW || status === RESELLER_DOMAIN_STATUS_ACTIVE,
})

/** 校验加价比例，返回错误文案 key；通过时返回空字符串。最高加价为 0 表示不限制。 */
export const getResellerMarkupErrorKey = (form: { supplyMarkup: string; defaultMarkup: string; maxMarkup: string }) => {
  const [supply, defaultMarkup, max] = [form.supplyMarkup, form.defaultMarkup, form.maxMarkup]
    .map((value) => Number(value.trim() || '0')) as [number, number, number]
  if ([supply, defaultMarkup, max].some((value) => !Number.isFinite(value) || value < 0)) return 'markupInvalid'
  if (max > 0 && defaultMarkup > max) return 'markupRangeInvalid'
  return ''
}
