package domain

import (
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
)

// OrderSnapshot 订单分销定价快照。
type OrderSnapshot struct {
	ID                  uint         `gorm:"primarykey" json:"id"`
	OrderID             uint         `gorm:"not null;uniqueIndex" json:"order_id"`
	ResellerID          uint         `gorm:"not null;index" json:"reseller_id"`
	Domain              string       `gorm:"type:varchar(255);not null;index" json:"domain"`
	Currency            string       `gorm:"type:varchar(16);not null" json:"currency"`
	ResellerUserID      uint         `gorm:"not null;index" json:"reseller_user_id"`
	BuyerUserID         uint         `gorm:"not null;default:0;index" json:"buyer_user_id"`
	BaseAmount          money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"base_amount"`
	ResellerAmount      money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"reseller_amount"`
	ProfitAmount        money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"profit_amount"`
	ProfitEligible      bool         `gorm:"not null;default:true;index" json:"profit_eligible"`
	ProfitBlockReason   string       `gorm:"type:varchar(64);index" json:"profit_block_reason"`
	PricingSnapshotJSON jsonmap.JSON `gorm:"type:json" json:"pricing_snapshot_json"`
	RiskSnapshotJSON    jsonmap.JSON `gorm:"type:json" json:"risk_snapshot_json"`
	CreatedAt           time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt           time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt           *time.Time   `gorm:"index" json:"-"`

	Order orderdomain.Order `gorm:"foreignKey:OrderID" json:"-"`
}

func (OrderSnapshot) TableName() string { return "reseller_order_snapshots" }

// OrderShare 是一笔订单沿上级线产生的单级供货收益。
// 售卖方自己的差价记在 OrderSnapshot，这里只记它的各级上级，每级一行。
type OrderShare struct {
	ID         uint `gorm:"primarykey" json:"id"`
	OrderID    uint `gorm:"not null;uniqueIndex:idx_reseller_order_shares_order_reseller,priority:1" json:"order_id"`
	ResellerID uint `gorm:"not null;uniqueIndex:idx_reseller_order_shares_order_reseller,priority:2;index" json:"reseller_id"`
	// DownlineID 是带来这笔订单的直属下级，上级只能看到这一层。
	DownlineID        uint         `gorm:"not null;index" json:"downline_id"`
	Currency          string       `gorm:"type:varchar(16);not null" json:"currency"`
	CostAmount        money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"cost_amount"`
	SupplyAmount      money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"supply_amount"`
	ProfitAmount      money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"profit_amount"`
	ProfitBlockReason string       `gorm:"type:varchar(64);index" json:"profit_block_reason"`
	ItemsJSON         jsonmap.JSON `gorm:"type:json" json:"items_json"`
	CreatedAt         time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt         time.Time    `gorm:"index" json:"updated_at"`
}

func (OrderShare) TableName() string { return "reseller_order_shares" }
