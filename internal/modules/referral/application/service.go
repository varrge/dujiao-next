package application

import (
	"time"

	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/dujiao-next/internal/modules/referral/domain"
)

// The customer projection deliberately excludes IDs of friends, order references,
// account notes and administrative activity.
type Invitation struct {
	CreatedAt   time.Time  `json:"created_at"`
	Paid        bool       `json:"paid"`
	Coins       int64      `json:"coins"`
	AvailableAt *time.Time `json:"available_at,omitempty"`
	Status      string     `json:"status"`
}

type Movement struct {
	ID             uint      `json:"id"`
	Kind           string    `json:"kind"`
	Coins          int64     `json:"coins"`
	AvailableAfter int64     `json:"available_after"`
	CreatedAt      time.Time `json:"created_at"`
}

type Dashboard struct {
	Policy       domain.Policy `json:"policy"`
	Code         string        `json:"code"`
	Frozen       bool          `json:"frozen"`
	Available    int64         `json:"available"`
	Pending      int64         `json:"pending"`
	Locked       int64         `json:"locked"`
	Debt         int64         `json:"debt"`
	TotalEarned  int64         `json:"total_earned"`
	InvitedCount int64         `json:"invited_count"`
	PaidCount    int64         `json:"paid_count"`
	Invitations  []Invitation  `json:"invitations"`
	Ledger       []Movement    `json:"ledger"`
	LedgerTotal  int64         `json:"ledger_total"`
}

func Summary(store contract.Store, f contract.Filter) (*Dashboard, error) {
	if f.UserID == 0 {
		return nil, contract.ErrAccountNotFound
	}
	p, err := store.Policy()
	if err != nil {
		return nil, err
	}
	if !p.Enabled {
		return nil, contract.ErrDisabled
	}
	if err := store.SettleDue(f.UserID, time.Now()); err != nil {
		return nil, err
	}
	a, err := store.Account(f.UserID, true)
	if err != nil {
		return nil, err
	}
	f.Customer = true
	bindings, total, err := store.Bindings(f)
	if err != nil {
		return nil, err
	}
	paid, err := store.PaidCount(f.UserID)
	if err != nil {
		return nil, err
	}
	entries, ledgerTotal, err := store.Entries(f)
	if err != nil {
		return nil, err
	}
	d := &Dashboard{Policy: p, Frozen: a.Frozen, Available: a.Available, Pending: a.Pending, Locked: a.Locked, Debt: a.Debt, TotalEarned: a.TotalEarned,
		InvitedCount: total, PaidCount: paid, LedgerTotal: ledgerTotal, Invitations: make([]Invitation, 0, len(bindings)), Ledger: make([]Movement, 0, len(entries))}
	if !a.Frozen {
		d.Code = a.Code
	}
	for _, b := range bindings {
		status := "registered"
		if b.SkippedAt != nil {
			status = "skipped"
		} else if b.OrderID != nil {
			switch {
			case b.Coins == 0 && domain.Portion(b.TotalCents, b.RewardPercent, 100) > 0:
				status = "reversed"
			case b.SettledAt == nil:
				status = "pending"
			default:
				status = "available"
			}
		}
		d.Invitations = append(d.Invitations, Invitation{CreatedAt: b.CreatedAt, Paid: b.OrderID != nil, Coins: b.Coins, AvailableAt: b.AvailableAt, Status: status})
	}
	for _, e := range entries {
		d.Ledger = append(d.Ledger, Movement{ID: e.ID, Kind: e.Kind, Coins: e.Coins, AvailableAfter: e.AvailableAfter, CreatedAt: e.CreatedAt})
	}
	return d, nil
}
