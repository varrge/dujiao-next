package contract

import (
	"time"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

const (
	WithdrawDisabledReasonProfileInactive       = "profile_inactive"
	WithdrawDisabledReasonSettlementUnavailable = "settlement_unavailable"
)

// OrderEmail 仅提供收件分销商及邮件所需的订单摘要。
type OrderEmail struct {
	Email, Locale, OrderNo, Domain, Currency string
	BaseAmount, ResellerAmount, ProfitAmount money.Amount
	AvailableAt                              *time.Time
	RefundAmount                             string
	Deduction                                money.Amount
}

type OrderEmailStore interface {
	ClaimOrderEmail(now time.Time) (id uint, attempt int, err error)
	GetOrderEmail(id uint) (*OrderEmail, error)
	FinishOrderEmail(id uint, attempt int, sentAt *time.Time) error
}

// AdminLedgerListFilter 管理端账务流水列表过滤条件。
type AdminLedgerListFilter struct {
	Page        int
	PageSize    int
	ResellerID  uint
	UserID      uint
	Keyword     string
	Currency    string
	Type        string
	Status      string
	OrderID     uint
	OrderNo     string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
}

// AdminBalanceAccountListFilter 管理端余额账户列表过滤条件。
type AdminBalanceAccountListFilter struct {
	Page       int
	PageSize   int
	ResellerID uint
	UserID     uint
	Keyword    string
	Currency   string
	Status     string
}

// AdminWithdrawListFilter 管理端提现申请列表过滤条件。
type AdminWithdrawListFilter struct {
	Page        int
	PageSize    int
	ResellerID  uint
	UserID      uint
	Keyword     string
	Currency    string
	Status      string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
}

// UserFinanceDashboard 用户侧分销财务看板。
type UserFinanceDashboard struct {
	Commissions            []CommissionSummary
	CommissionTrend        *CommissionTrend
	Opened                 bool
	Profile                *resellerdomain.Profile
	Balances               []resellerdomain.BalanceAccount
	WithdrawEnabled        bool
	WithdrawDisabledReason string
}

type CommissionSummary struct {
	Currency  string       `json:"currency"`
	Pending   money.Amount `json:"pending"`
	Withdrawn money.Amount `json:"withdrawn"`
	SupplyNet money.Amount `json:"supply_net"`
	Net       money.Amount `json:"net"`
}

type CommissionTrend struct {
	AsOf       time.Time                 `json:"as_of"`
	Currencies []CurrencyCommissionTrend `json:"currencies"`
}

type CurrencyCommissionTrend struct {
	Currency          string            `json:"currency"`
	Daily             []CommissionPoint `json:"daily"`
	Weekly            []CommissionPoint `json:"weekly"`
	YesterdaySameTime money.Amount      `json:"yesterday_same_time"`
	LastWeekSameTime  money.Amount      `json:"last_week_same_time"`
}

type CommissionPoint struct {
	Start string       `json:"start"`
	Net   money.Amount `json:"net"`
}

// CommissionPeriod 按入账时间统计的左闭右开区间。
type CommissionPeriod struct {
	Start, End time.Time
}

// UserLedgerListFilter 用户侧账务流水列表过滤条件。
type UserLedgerListFilter struct {
	Page     int
	PageSize int
	Currency string
	Type     string
	Status   string
	OrderID  uint
}

// UserBalanceAccountListFilter 用户侧余额账户列表过滤条件。
type UserBalanceAccountListFilter struct {
	Page     int
	PageSize int
	Currency string
	Status   string
}

// UserWithdrawListFilter 用户侧提现申请列表过滤条件。
type UserWithdrawListFilter struct {
	Page     int
	PageSize int
	Currency string
	Status   string
}

type WithdrawalPolicy struct {
	Channels   []string `json:"channels"`
	Minimum    string   `json:"minimum"`
	FeeMode    string   `json:"fee_mode"`
	Fee        string   `json:"fee"`
	DailyLimit int      `json:"daily_limit"`
	Notice     string   `json:"notice"`
}

// WithdrawApplyInput 分销提现申请输入。
type WithdrawApplyInput struct {
	Amount   decimal.Decimal
	Currency string
	Channel  string
	Account  string
}

// LedgerListFilter 分销商账务流水持久化过滤条件。
type LedgerListFilter struct {
	Page       int
	PageSize   int
	ResellerID uint
	Currency   string
	Type       string
	Status     string
	OrderID    uint
}

// BalanceAccountListFilter 分销商余额账户持久化过滤条件。
type BalanceAccountListFilter struct {
	Page       int
	PageSize   int
	ResellerID uint
	Currency   string
	Status     string
}

// WithdrawListFilter 分销商提现申请持久化过滤条件。
type WithdrawListFilter struct {
	Page       int
	PageSize   int
	ResellerID uint
	Currency   string
	Status     string
}

// AccountingQueryStore 是分销财务只读查询用例所需的最小持久化端口。
type AccountingQueryStore interface {
	CommissionSummary(resellerID uint) ([]CommissionSummary, error)
	CommissionPeriodTotals(resellerID uint, periods []CommissionPeriod) (map[string][]money.Amount, error)
	GetProfileByUserID(userID uint) (*resellerdomain.Profile, error)
	ListBalanceAccounts(filter BalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error)
	ListLedgerEntries(filter LedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error)
	ListWithdrawRequests(filter WithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error)
	ListAdminResellerLedgerEntries(filter AdminLedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error)
	ListAdminResellerBalanceAccounts(filter AdminBalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error)
	ListAdminResellerWithdrawRequests(filter AdminWithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error)
}

const (
	WithdrawActionReject = "reject"
	WithdrawActionPay    = "pay"
)

// BalanceAccountStore 是余额缓存刷新所需的最小持久化端口。
type BalanceAccountStore interface {
	GetOrCreateBalanceAccountForUpdate(resellerID uint, currency string) (*resellerdomain.BalanceAccount, error)
	SumLedgerAmountGroupedByStatus(resellerID uint, currency string, statuses []string) (map[string]decimal.Decimal, error)
	UpdateBalanceAccount(account *resellerdomain.BalanceAccount) error
}

// AccountingWithdrawStore 是分销提现用例所需的持久化与事务端口。
// WithinTransaction 不得向用例暴露具体数据库连接类型。
type AccountingWithdrawStore interface {
	GetProfileForUpdate(id uint) (*resellerdomain.Profile, error)
	CountWithdrawalsSince(resellerID uint, since time.Time) (int64, error)
	BalanceAccountStore
	WithinWithdrawTransaction(fn func(store AccountingWithdrawStore) error) error
	GetProfileByUserID(userID uint) (*resellerdomain.Profile, error)
	ListAvailableLedgerEntriesForUpdate(resellerID uint, currency string) ([]resellerdomain.LedgerEntry, error)
	UpdateLedgerEntry(entry *resellerdomain.LedgerEntry) error
	CreateLedgerEntryIfNotExists(entry *resellerdomain.LedgerEntry) (bool, error)
	BatchUpdateLedgerEntries(ids []uint, updates map[string]interface{}) error
	BatchUpdateLedgerEntriesByWithdrawID(withdrawID uint, updates map[string]interface{}) error
	RefundedOrdersForWithdrawal(withdrawID uint) ([]uint, error)
	CancelOffsetOrderEntries(orderID, resellerID uint, currency string) error
	CreateWithdrawRequest(req *resellerdomain.WithdrawRequest) error
	GetWithdrawRequestByID(id uint) (*resellerdomain.WithdrawRequest, error)
	GetWithdrawRequestByIDForUpdate(id uint) (*resellerdomain.WithdrawRequest, error)
	UpdateWithdrawRequest(req *resellerdomain.WithdrawRequest) error
}

// LedgerScope 表示分销商 + 币种的账户维度。
type LedgerScope struct {
	ResellerID uint
	Currency   string
}

// AccountingLedgerStore 是利润入账/退款扣减/到期确认所需的持久化与事务端口。
// WithinTransaction 不得向用例暴露具体数据库连接类型。
type AccountingLedgerStore interface {
	BalanceAccountStore
	WithinLedgerTransaction(fn func(store AccountingLedgerStore) error) error
	GetOrderSnapshotByOrderID(orderID uint) (*resellerdomain.OrderSnapshot, error)
	CreateLedgerEntryIfNotExists(entry *resellerdomain.LedgerEntry) (bool, error)
	ListDueLedgerScopes(now time.Time) ([]LedgerScope, error)
	MarkDueLedgerEntriesAvailable(now time.Time, scope LedgerScope) (int64, error)
	SumPayeeRefunds(orderID, resellerID uint) (decimal.Decimal, error)
	ChildRefundTotals(orderID uint) (map[uint]decimal.Decimal, error)
	HoldRefundWithdrawals(orderID, resellerID uint) error
	CancelOffsetOrderEntries(orderID, resellerID uint, currency string) error
	GetLedgerEntryByIdempotencyKey(key string) (*resellerdomain.LedgerEntry, error)
}
