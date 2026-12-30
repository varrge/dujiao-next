export interface UserProfileData {
    id: number
    email: string
    nickname: string
    email_verified_at?: string | null
    locale: string
    member_level_id?: number
    total_recharged?: number | string
    total_spent?: number | string
    email_change_mode?: 'bind_only' | 'change_with_old_and_new'
    password_change_mode?: 'set_without_old' | 'change_with_old'
}

export interface PublicMemberLevel {
    id: number
    name: Record<string, string>
    slug: string
    icon: string
    discount_rate: number
    recharge_threshold: number
    spend_threshold: number
    is_default: boolean
    sort_order: number
}

export interface UpdateUserProfilePayload {
    nickname?: string
    locale?: string
}

export interface UserLoginLogItem {
    id: number
    user_id: number
    email: string
    status: string
    fail_reason?: string
    client_ip?: string
    user_agent?: string
    login_source?: string
    created_at?: string
}

export interface SendChangeEmailCodePayload {
    kind: 'old' | 'new'
    new_email?: string
}

export interface ChangeEmailPayload {
    new_email: string
    old_code?: string
    new_code: string
}

export interface ChangeUserPasswordPayload {
    old_password?: string
    new_password: string
}

export interface TelegramAuthPayload {
    referral_code?: string
    id: number
    first_name?: string
    last_name?: string
    username?: string
    photo_url?: string
    auth_date: number
    hash: string
}

export interface TelegramMiniAppAuthPayload {
    referral_code?: string
    init_data: string
}

export interface GoogleCredentialPayload {
    referral_code?: string
    credential: string
}

export interface TelegramBindingData {
    bound: boolean
    provider?: string
    provider_user_id?: string
    username?: string
    avatar_url?: string
    auth_at?: string | null
    updated_at?: string | null
    can_unbind?: boolean
}

export interface GoogleBindingData extends TelegramBindingData {
    email?: string
    display_name?: string
}

export interface WalletAccountData {
    balance: string
}

export interface WalletTransactionData {
    id: number
    type: string
    direction: string
    amount: string
    balance_after: string
    remark: string
    created_at: string
}

export interface WalletRechargePayload {
    amount: string
    channel_id: number
    currency?: string
    remark?: string
}

export interface WalletRechargeOrderData {
    id: number
    recharge_no: string
    amount: string
    payable_amount: string
    fee_amount: string
    refunded_amount: string
    currency: string
    status: string
    remark: string
    paid_at?: string
    created_at: string
}

export interface WalletRechargeResult {
    recharge?: WalletRechargeOrderData
    recharge_no?: string
    recharge_status?: string
    account?: WalletAccountData
    payment_id?: number
    provider_type?: string
    channel_type?: string
    interaction_mode?: string
    pay_url?: string
    qr_code?: string
    wallet_address?: string
    chain_amount?: string
    chain?: string
    token_id?: string
    expires_at?: string
    status?: string
}

export interface GiftCardData {
    id: number
    name: string
    code: string
    amount: string
    currency: string
    status: string
    redeemed_at?: string
}

export interface GiftCardRedeemResult {
    gift_card: GiftCardData
    wallet: WalletAccountData
    transaction: WalletTransactionData
    wallet_delta: string
}

// 推广员对某个商品生效的返利比例（0 表示不参与返利）
export interface AffiliateProductRatesData {
    rate_percent: string
    skus: Array<{ sku_id: number; rate_percent: string }>
}

export interface AffiliateDashboardData {
    opened: boolean
    affiliate_code: string
    status?: string
    apply_reason?: string
    reject_reason?: string
    promotion_path: string
    click_count: number
    valid_order_count: number
    conversion_rate: number
    pending_commission: string
    available_commission: string
    withdrawn_commission: string
}

export interface AffiliateCommissionData {
    id: number
    commission_type: string
    commission_amount: string
    status: string
    confirm_at?: string
    available_at?: string
    created_at: string
}

export interface AffiliateWithdrawData {
    id: number
    amount: string
    channel: string
    account: string
    status: string
    reject_reason?: string
    created_at: string
}

export interface AffiliateWithdrawApplyPayload {
    amount: string
    channel: string
    account: string
}

export interface ResellerProfileSummaryData {
    id: number
    status: string
    settlement_status: string
    created_at: string
}

export interface ResellerManagementProfileData {
    parent_reseller_id?: number
    can_recruit?: boolean
    invite_code?: string
    supply_paused?: boolean
    id: number
    status: string
    order_email_enabled?: boolean
    apply_reason?: string
    reject_reason?: string
    default_markup_percent: string
    max_markup_percent: string
    settlement_status: string
    reviewed_at?: string
    created_at: string
    updated_at: string
}

export interface ResellerDomainData {
    id: number
    domain: string
    type: string
    verification_token?: string
    verification_status: string
    status: string
    is_primary: boolean
    verified_at?: string
    created_at: string
    updated_at: string
}

export interface ResellerManagementSnapshotData {
    opened: boolean
    can_apply: boolean
    profile?: ResellerManagementProfileData
    domains: ResellerDomainData[]
}

export interface ResellerApplyPayload {
    invite_code?: string
    reason?: string
}

export interface ResellerDefaultMarkupPayload {
    default_markup_percent: string
}

export interface ResellerCustomDomainPayload {
    domain: string
}

export interface ResellerLocalizedText {
    'zh-CN': string
    'zh-TW': string
    'en-US': string
}

export interface ResellerSiteConfigPayload {
    site_name: string
    logo?: string
    favicon?: string
    announcement?: {
        enabled: boolean
        type: string
        title: ResellerLocalizedText
        content: ResellerLocalizedText
    }
    legal?: {
        terms: ResellerLocalizedText
        privacy: ResellerLocalizedText
    }
    support?: {
        telegram?: string
        whatsapp?: string
        email?: string
        support_url?: string
    }
    seo?: {
        title: ResellerLocalizedText
        keywords: ResellerLocalizedText
        description: ResellerLocalizedText
        default_og_image?: string
    }
    footer_links?: Array<{ name: ResellerLocalizedText; url: string }>
    nav_config?: {
        builtin: Record<string, boolean>
        custom_items: Array<{ name: ResellerLocalizedText; url: string }>
    }
}

export interface ResellerSiteConfigData extends ResellerSiteConfigPayload {
    id: number
    updated_at: string
}

export interface ResellerSiteConfigSnapshotData {
    opened: boolean
    can_edit: boolean
    config?: ResellerSiteConfigData
}

export type StorefrontThemePalette = {
    accent: string
    page: string
    surface: string
    text: string
}

/** 代理站的页面风格；空字符串表示沿用所选模板（或主站）的默认值 */
export interface StorefrontThemeData {
    base: string
    color_mode: string
    radius: string
    font: string
    light: StorefrontThemePalette
    dark: StorefrontThemePalette
    css: string
    blocks: { home_top: string; home_bottom: string; footer: string }
}

export interface ResellerThemeSnapshotData {
    /** 标识这份内容，修改时原样带回，后端据此发现别处已经改过 */
    revision: string
    draft: StorefrontThemeData
    published: StorefrontThemeData | null
    published_at: string | null
    has_unpublished: boolean
    has_previous: boolean
    /** 过滤时去掉的标签、属性或外部图片 */
    removed?: string[]
    /** 风格包里没有用到的文件 */
    ignored?: string[]
}

export type ResellerPricingMode = 'inherit' | 'markup_percent' | 'fixed_markup' | 'fixed_price'

export interface ResellerProductSettingData {
    id?: number
    product_id: number
    sku_id: number
    is_listed: boolean
    pricing_mode: ResellerPricingMode | string
    markup_percent: string
    fixed_markup_amount: string
    fixed_price_amount: string
    effective_price_amount?: string
    rule_source?: string
    sort_order: number
    updated_at?: string
}

export interface ResellerProductSettingSKUData {
    minimum_price_amount?: string
    id: number
    sku_code: string
    spec_values: Record<string, unknown>
    base_price_amount: string
    is_active: boolean
    setting?: ResellerProductSettingData
    effective_price_amount?: string
}

export interface ResellerProductSettingProductData {
    base_price_amount?: string
    minimum_price_amount?: string
    id: number
    slug: string
    title: Record<string, string>
    price_amount: string
    is_active: boolean
}

export interface ResellerProductSettingDetailData {
    product: ResellerProductSettingProductData
    product_setting?: ResellerProductSettingData
    skus: ResellerProductSettingSKUData[]
}

export interface ResellerProductSettingPayloadItem {
    sku_id: number
    is_listed: boolean
    pricing_mode: ResellerPricingMode | string
    markup_percent: string
    fixed_markup_amount: string
    fixed_price_amount: string
    sort_order: number
}

export interface ResellerProductSettingUpdatePayload {
    settings: ResellerProductSettingPayloadItem[]
}

export interface ResellerProductSettingPreviewItem {
    sku_id: number
    is_listed: boolean
    base_price_amount: string
    effective_price_amount: string
    valid: boolean
    error_code?: string
}

export interface ResellerProductSettingPreviewData {
    items: ResellerProductSettingPreviewItem[]
}

export interface ResellerBalanceData {
    id: number
    currency: string
    status: string
    available_amount: string
    locked_amount: string
    negative_amount: string
    updated_at: string
}

export interface ResellerLedgerData {
    supply_income?: boolean
    id: number
    order_id?: number
    type: string
    amount: string
    currency: string
    status: string
    available_at?: string
    withdraw_request_id?: number
    created_at: string
}

export interface ResellerWithdrawData {
    refund_hold?: boolean
    id: number
    amount: string
    fee_amount?: string
    actual_amount?: string
    currency: string
    channel: string
    account: string
    status: string
    reject_reason?: string
    processed_at?: string
    created_at: string
}

export interface ResellerCommissionPoint {
    start: string
    net: string
}

export interface ResellerCommissionTrend {
    as_of: string
    currencies: {
        currency: string
        daily: ResellerCommissionPoint[]
        weekly: ResellerCommissionPoint[]
        yesterday_same_time: string
        last_week_same_time: string
    }[]
}

export interface ResellerDashboardData {
    commission_trend?: ResellerCommissionTrend
    commissions?: { currency: string; pending: string; withdrawn: string; net: string; supply_net: string }[]
    opened: boolean
    profile?: ResellerProfileSummaryData
    balances?: ResellerBalanceData[]
    withdraw_enabled: boolean
    withdraw_disabled_reason?: string
}

export interface ResellerOrderListParams {
    page?: number
    page_size?: number
    status?: string
    order_no?: string
    keyword?: string
    created_from?: string
    created_to?: string
    paid_from?: string
    paid_to?: string
}

export type ResellerOrderStatsParams = ResellerOrderListParams

export interface ResellerOrderData {
    net_commission: string
    order_no: string
    status: string
    currency: string
    total_amount: string
    base_amount: string
    profit_amount: string
    profit_status: 'credited' | 'pending' | 'unavailable' | string
    domain: string
    buyer_label: string
    items_count: number
    products?: Pick<ResellerOrderItemData, 'title' | 'sku_snapshot' | 'quantity'>[]
    created_at: string
    paid_at?: string | null
}

export interface ResellerOrderItemData {
    title: Record<string, string>
    sku_snapshot: Record<string, unknown>
    quantity: number
    unit_price: string
    total_price: string
    base_unit_amount?: string
    reseller_unit_amount?: string
    base_total_amount?: string
    reseller_total_amount?: string
    profit_amount?: string
}

export interface ResellerOrderDetailData extends ResellerOrderData {
    items: ResellerOrderItemData[]
}

export interface ResellerOrderStatsData {
    total: number
    paid_orders: number
    amounts: Record<string, { net_sales: string; refunds: string; net_commission: string; commission_orders: number }>
    by_status: Record<string, number>
    by_currency: Record<string, number>
}

export interface ResellerWithdrawApplyPayload {
    amount: string
    currency: string
    channel: string
    account: string
}

export interface CreatePaymentPayload {
    order_no: string
    channel_id?: number
    use_balance?: boolean
}

export interface PaymentCreateResult {
    order_paid?: boolean
    wallet_paid_amount?: string
    online_pay_amount?: string
    payable_amount?: string
    // currency 是 payable_amount 的实际币种；换汇渠道下与订单币种不同，
    // 展示 payable_amount 必须搭配这个字段，不能直接套用订单币种。
    currency?: string
    fee_amount?: string
    fee_policy?: string
    payment_id?: number
    order_no?: string
    channel_id?: number
    provider_type?: string
    channel_type?: string
    interaction_mode?: string
    pay_url?: string
    qr_code?: string
    wallet_address?: string
    chain_amount?: string
    chain?: string
    token_id?: string
    expires_at?: string
}

export interface CaptchaPayload {
    captcha_id?: string
    captcha_code?: string
    turnstile_token?: string
}
