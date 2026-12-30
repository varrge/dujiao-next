package domain

import "time"

// SiteID 为店铺归属，0 为主站。即使多个店铺共用用户账号，硬币也不通用。
type Policy struct {
	SiteID        uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Enabled       bool      `gorm:"not null" json:"enabled"`
	RewardPercent int64     `gorm:"not null" json:"reward_percent"`
	HoldHours     int       `gorm:"not null" json:"hold_hours"`
	RedeemPercent int64     `gorm:"not null" json:"redeem_percent"`
	UpdatedAt     time.Time `json:"-"`
}

func (Policy) TableName() string { return "referral_policies" }

func DefaultPolicy() Policy {
	return Policy{RewardPercent: 5, HoldHours: 24, RedeemPercent: 20}
}

func (p Policy) Valid() bool {
	return p.RewardPercent >= 1 && p.RewardPercent <= 100 && p.HoldHours >= 0 && p.HoldHours <= 720 && p.RedeemPercent >= 1 && p.RedeemPercent < 100
}

type Account struct {
	SiteID      uint      `gorm:"primaryKey;autoIncrement:false;not null" json:"-"`
	UserID      uint      `gorm:"primaryKey;autoIncrement:false;not null" json:"user_id"`
	Code        string    `gorm:"size:32;uniqueIndex;not null" json:"code"`
	Pending     int64     `gorm:"not null;default:0" json:"pending"`
	Available   int64     `gorm:"not null;default:0" json:"available"`
	Locked      int64     `gorm:"not null;default:0" json:"locked"`
	Debt        int64     `gorm:"not null;default:0" json:"debt"`
	TotalEarned int64     `gorm:"not null;default:0" json:"total_earned"`
	Frozen      bool      `gorm:"not null;default:false" json:"frozen"`
	Reason      string    `gorm:"size:300" json:"reason,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
	CreatedAt   time.Time `json:"created_at"`
}

func (Account) TableName() string { return "referral_accounts" }

// Each invitation owns at most one paid order. Keep its claim even after a full refund.
type Binding struct {
	SkippedAt     *time.Time `json:"skipped_at,omitempty"` // 关闭期间已完成首单，重新开启后不补发。
	SiteID        uint       `gorm:"not null;default:0;index" json:"-"`
	InviteeID     uint       `gorm:"primaryKey;autoIncrement:false" json:"invitee_id"`
	InviterID     uint       `gorm:"not null;index" json:"inviter_id"`
	OrderID       *uint      `gorm:"uniqueIndex" json:"order_id"`
	RewardPercent int64      `gorm:"not null" json:"reward_percent"`
	HoldHours     int        `gorm:"not null" json:"hold_hours"`
	TotalCents    int64      `gorm:"not null;default:0" json:"total_cents"`
	Coins         int64      `gorm:"not null;default:0" json:"coins"`
	CreatedAt     time.Time  `gorm:"index" json:"created_at"`
	PaidAt        *time.Time `json:"paid_at"`
	AvailableAt   *time.Time `gorm:"index:idx_referral_due,priority:2" json:"available_at"`
	SettledAt     *time.Time `gorm:"index:idx_referral_due,priority:1" json:"settled_at"`
}

func (Binding) TableName() string { return "referral_bindings" }

type Reservation struct {
	SiteID   uint   `gorm:"not null;default:0;index" json:"-"`
	OrderID  uint   `gorm:"primaryKey;autoIncrement:false"`
	UserID   uint   `gorm:"not null"`
	Coins    int64  `gorm:"not null"`
	Returned int64  `gorm:"not null;default:0"`
	State    string `gorm:"size:12;not null"`
	Cycle    uint   `gorm:"not null"`
}

func (Reservation) TableName() string { return "referral_reservations" }

type Entry struct {
	SiteID          uint      `gorm:"not null;default:0;index" json:"-"`
	ID              uint      `gorm:"primaryKey" json:"id"`
	UserID          uint      `gorm:"index:idx_coin_owner,priority:1;not null" json:"user_id"`
	Kind            string    `gorm:"size:16;not null" json:"kind"`
	Reference       string    `gorm:"size:80;uniqueIndex;not null" json:"reference"`
	OrderID         uint      `gorm:"index" json:"order_id"`
	Coins           int64     `gorm:"not null" json:"coins"`
	AvailableBefore int64     `json:"available_before"`
	AvailableAfter  int64     `json:"available_after"`
	PendingBefore   int64     `json:"pending_before"`
	PendingAfter    int64     `json:"pending_after"`
	LockedBefore    int64     `json:"locked_before"`
	LockedAfter     int64     `json:"locked_after"`
	DebtBefore      int64     `json:"debt_before"`
	DebtAfter       int64     `json:"debt_after"`
	AdminID         uint      `json:"admin_id,omitempty"`
	Reason          string    `gorm:"size:300" json:"reason,omitempty"`
	CreatedAt       time.Time `gorm:"index:idx_coin_owner,priority:2" json:"created_at"`
}

func (Entry) TableName() string { return "referral_entries" }
