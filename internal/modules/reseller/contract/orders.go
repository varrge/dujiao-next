package contract

import (
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	ProfitStatusCredited    = "credited"
	ProfitStatusPending     = "pending"
	ProfitStatusUnavailable = "unavailable"
)

// OrderListInput 分销订单列表/统计查询输入。
type OrderListInput struct {
	Page        int
	PageSize    int
	Status      string
	OrderNo     string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	PaidFrom    *time.Time
	PaidTo      *time.Time
}

// OrderListItem 分销商视角订单列表项。
type OrderListItem struct {
	OrderNo      string
	Status       string
	Currency     string
	TotalAmount  money.Amount
	BaseAmount   money.Amount
	ProfitAmount money.Amount
	ProfitStatus string
	Domain       string
	BuyerLabel   string
	ItemsCount   int
	CreatedAt    time.Time
	PaidAt       *time.Time
}

// OrderItemDetail 分销商视角订单明细行。
type OrderItemDetail struct {
	Title               jsonmap.JSON
	SKUSnapshot         jsonmap.JSON
	Quantity            int
	UnitPrice           money.Amount
	TotalPrice          money.Amount
	BaseUnitAmount      string
	ResellerUnitAmount  string
	BaseTotalAmount     string
	ResellerTotalAmount string
	ProfitAmount        string
}

// OrderDetail 分销商视角订单详情。
type OrderDetail struct {
	OrderListItem
	Items []OrderItemDetail
}

// OrderStats 分销商视角订单统计。
type OrderStats struct {
	Total      int64
	ByStatus   map[string]int64
	ByCurrency map[string]int64
}

// OrderSnapshotListFilter 分销订单快照持久化过滤条件。
type OrderSnapshotListFilter struct {
	Page        int
	PageSize    int
	ResellerID  uint
	Status      string
	OrderNo     string
	Domain      string
	Currency    string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	PaidFrom    *time.Time
	PaidTo      *time.Time
}

// OrderSnapshotRow 聚合订单快照、订单展示字段、商品行和账务流水。
type OrderSnapshotRow struct {
	Snapshot      resellerdomain.OrderSnapshot
	Order         orderdomain.Order
	Items         []orderdomain.OrderItem
	LedgerEntries []resellerdomain.LedgerEntry
	BuyerEmail    string
}

// OrderStatsRow 分销商视角销售订单统计聚合行。
type OrderStatsRow struct {
	Total      int64
	ByStatus   map[string]int64
	ByCurrency map[string]int64
}

// DownlineOrderFilter 直属下级订单列表过滤条件。
type DownlineOrderFilter struct {
	Page        int
	PageSize    int
	ResellerID  uint
	DownlineID  uint
	Status      string
	OrderNo     string
	CreatedFrom *time.Time
	CreatedTo   *time.Time
}

// DownlineOrderRow 聚合供货收益、订单展示字段、商品行和当前代理的账务流水。
type DownlineOrderRow struct {
	Share         resellerdomain.OrderShare
	Order         orderdomain.Order
	Items         []orderdomain.OrderItem
	LedgerEntries []resellerdomain.LedgerEntry
}

// DownlineOrder 是上级视角下由某个直属下级带来的一笔订单。
// 只含供货价口径；零售价、买家，以及是否由更下级卖出，都不对上级展示。
type DownlineOrder struct {
	OrderNo       string
	Status        string
	Currency      string
	DownlineID    uint
	DownlineLabel string
	CostAmount    money.Amount
	SupplyAmount  money.Amount
	ProfitAmount  money.Amount
	ProfitStatus  string
	Items         []DownlineOrderItem
	CreatedAt     time.Time
	PaidAt        *time.Time
}

// DownlineOrderItem 是下级订单里的一行商品。
type DownlineOrderItem struct {
	Title            jsonmap.JSON
	SKUSnapshot      jsonmap.JSON
	Quantity         int
	CostUnitAmount   string
	SupplyUnitAmount string
	ProfitAmount     string
}

// WorkbenchTotals 是一个币种在一段时间内的经营数据。
type WorkbenchTotals struct {
	Currency string
	// Orders 与 Revenue 只统计自己店铺的已付款订单，Revenue 已扣除退款。
	Orders  int64
	Revenue decimal.Decimal
	// Commission 是净收益：自营差价加下级供货差价，减去退款扣回。
	Commission decimal.Decimal
}

// Workbench 是代理工作台首页的数据。
type Workbench struct {
	StoreDomain      string
	Today            []WorkbenchTotals
	Total            []WorkbenchTotals
	PendingShipments int64
	ActiveDownlines  int64
	PendingDownlines int64
	Members          int64
}

// Member 是在代理店铺注册的会员。
type Member struct {
	Email       string
	DisplayName string
	CreatedAt   time.Time
}

// OrderQueryStore 是分销销售订单只读查询用例所需的最小持久化端口。
type OrderQueryStore interface {
	GetProfileByUserID(userID uint) (*resellerdomain.Profile, error)
	GetProfileByID(id uint) (*resellerdomain.Profile, error)
	ListOrderSnapshotsByReseller(filter OrderSnapshotListFilter) ([]OrderSnapshotRow, int64, error)
	StatsOrderSnapshotsByReseller(filter OrderSnapshotListFilter) (OrderStatsRow, error)
	GetOrderSnapshotByResellerOrderNo(resellerID uint, orderNo string) (*OrderSnapshotRow, error)
	ListDownlineOrders(filter DownlineOrderFilter) ([]DownlineOrderRow, int64, error)
	GetWorkbench(resellerID uint, dayStart time.Time) (Workbench, error)
	ListMembers(resellerID uint, page, pageSize int) ([]Member, int64, error)
}
