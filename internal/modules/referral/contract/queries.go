package contract

import (
	"time"

	"github.com/dujiao-next/internal/modules/referral/domain"
)

type Filter struct {
	UserID         uint
	Page, PageSize int
	ReviewOnly     bool
	Customer       bool
}

type AccountInfo struct {
	domain.Account
	RecentInvites   int64 `json:"recent_invites"`
	RecentReversals int64 `json:"recent_reversals"`
}

type Sites interface {
	ForSite(siteID uint) Store
}

type Store interface {
	Policy() (domain.Policy, error)
	SetPolicy(domain.Policy) error
	Account(userID uint, create bool) (domain.Account, error)
	SettleDue(userID uint, now time.Time) error
	SetFrozen(userID, adminID uint, frozen bool, reason string) error
	Accounts(Filter) ([]AccountInfo, int64, error)
	Bindings(Filter) ([]domain.Binding, int64, error)
	PaidCount(userID uint) (int64, error)
	Entries(Filter) ([]domain.Entry, int64, error)
}
