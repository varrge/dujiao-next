import { api, userApi, type ApiResponse } from './client'

export interface ReferralPolicy {
  enabled: boolean
  reward_percent: number
  hold_hours: number
  redeem_percent: number
}

export interface ReferralSummary {
  policy: ReferralPolicy
  code: string
  frozen: boolean
  available: number
  pending: number
  locked: number
  debt: number
  invited_count: number
  paid_count: number
  total_earned: number
  invitations: {
    created_at: string
    paid: boolean
    coins: number
    available_at?: string
    status: 'registered' | 'pending' | 'available' | 'reversed' | 'skipped'
  }[]
  ledger: {
    id: number
    kind: 'pending' | 'earn' | 'reverse' | 'lock' | 'release' | 'spend' | 'refund'
    coins: number
    available_after: number
    created_at: string
  }[]
  ledger_total: number
}

export const referralAPI = {
  policy: (): Promise<{ data: ApiResponse<ReferralPolicy> }> => api.get('/public/referrals/policy'),
  me: (page: number, pageSize: number): Promise<{ data: ApiResponse<ReferralSummary> }> =>
    userApi.get('/referrals/me', { params: { page, page_size: pageSize } }),
}
