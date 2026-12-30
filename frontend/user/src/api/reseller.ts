import { userApi } from './client'
import type {
    ResellerApplyPayload,
    ResellerCustomDomainPayload,
    ResellerDefaultMarkupPayload,
    ResellerOrderListParams,
    ResellerOrderStatsParams,
    ResellerProductSettingUpdatePayload,
    ResellerSiteConfigPayload,
    ResellerWithdrawApplyPayload,
    StorefrontThemeData,
} from './types'

export type TeamReviewAction = 'approve' | 'reject' | 'disable' | 'restore'

export const resellerAPI = {
    storeEnrollment: () => userApi.get('/store-enrollment'),
    applyAtStore: (reason: string) => userApi.post('/store-enrollment', { reason }),
    managementProfile: () => userApi.get('/reseller/profile'),
    members: (page = 1, pageSize = 20, email = '') => {
        const params = { page, page_size: pageSize }
        return email
            ? userApi.post('/reseller/members/search', { email }, { params })
            : userApi.get('/reseller/members', { params })
    },
    team: (page = 1) => userApi.get('/reseller/team', { params: { page } }),
    reviewTeamMember: (id: number, action: TeamReviewAction, reason: string) =>
        userApi.post(`/reseller/team/${id}/review`, { action, reason }),
    supplyOrders: (id: number, page = 1) => userApi.get(`/reseller/team/${id}/orders`, { params: { page } }),
    setSupply: (id: number, data: { paused: boolean } | { markup_percent: string } | { product_id: number; sku_id: number; price: string }) =>
        userApi.put(`/reseller/team/${id}/supply`, data),
    withdrawalPolicy: () => userApi.get('/reseller/withdrawal-policy'),
    updateOrderEmail: (enabled: boolean) => userApi.put('/reseller/profile/order-email', { enabled }),
    updateDefaultMarkup: (data: ResellerDefaultMarkupPayload) => userApi.put('/reseller/profile/default-markup', data),
    apply: (data: ResellerApplyPayload) => userApi.post('/reseller/apply', data),
    domains: () => userApi.get('/reseller/domains'),
    submitDomain: (data: ResellerCustomDomainPayload) => userApi.post('/reseller/domains', data),
    siteConfig: () => userApi.get('/reseller/site-config'),
    updateSiteConfig: (data: ResellerSiteConfigPayload) => userApi.put('/reseller/site-config', data),
    uploadImage: (file: File) => {
        const formData = new FormData()
        formData.append('file', file)
        return userApi.post('/reseller/upload', formData)
    },
    theme: () => userApi.get('/reseller/theme'),
    saveThemeDraft: (data: StorefrontThemeData, revision: string) => userApi.put('/reseller/theme/draft', { ...data, revision }),
    uploadThemePackage: (file: File, revision: string) => {
        const formData = new FormData()
        formData.append('revision', revision)
        formData.append('file', file)
        return userApi.post('/reseller/theme/package', formData)
    },
    downloadThemePackage: () => userApi.get('/reseller/theme/package', { blob: true }),
    publishTheme: (revision: string) => userApi.post('/reseller/theme/publish', { revision }),
    rollbackTheme: (revision: string) => userApi.post('/reseller/theme/rollback', { revision }),
    productSettings: (params?: any) => userApi.get('/reseller/product-settings', { params }),
    productSettingDetail: (productId: number) => userApi.get(`/reseller/product-settings/${productId}`),
    updateProductSettings: (productId: number, data: ResellerProductSettingUpdatePayload) =>
        userApi.put(`/reseller/product-settings/${productId}`, data),
    previewProductSettings: (productId: number, data: ResellerProductSettingUpdatePayload) =>
        userApi.post(`/reseller/product-settings/${productId}/preview`, data),
    resetProductSetting: (productId: number, skuId = 0) =>
        userApi.delete(`/reseller/product-settings/${productId}`, { params: { sku_id: skuId } }),
    dashboard: (params?: { include_trend?: boolean }) => userApi.get('/reseller/dashboard', { params }),
    orders: (params?: ResellerOrderListParams) => userApi.get('/reseller/orders', { params }),
    orderStats: (params?: ResellerOrderStatsParams) => userApi.get('/reseller/orders/stats', { params }),
    orderDetail: (orderNo: string) => userApi.get(`/reseller/orders/${encodeURIComponent(orderNo)}`),
    balanceAccounts: (params?: any) => userApi.get('/reseller/balance-accounts', { params }),
    ledgerEntries: (params?: any) => userApi.get('/reseller/ledger-entries', { params }),
    withdraws: (params?: any) => userApi.get('/reseller/withdraws', { params }),
    applyWithdraw: (data: ResellerWithdrawApplyPayload) =>
        userApi.post('/reseller/withdraws', data),
}
