package contract

import (
	"errors"
	"time"
)

var (
	ErrInvalidCode     = errors.New("referral code is invalid")
	ErrCoinsChanged    = errors.New("coin balance or order amount has changed")
	ErrInvalidPolicy   = errors.New("invalid referral policy")
	ErrAccountNotFound = errors.New("referral account not found")
)

type Quote struct {
	Available int64
	MaxCoins  int64
}

type Reader interface {
	Quote(userID uint, totalCents int64) (Quote, error)
}

// Transaction operates on the caller's transaction after the parent order is locked.
// All amounts are CNY cents. Refund receives the cumulative amount including this refund.
type Transaction interface {
	LockCoins(userID, orderID uint, coins int64, now time.Time) error
	ReleaseCoins(userID, orderID uint, coins int64, now time.Time) error
	Paid(userID, orderID uint, totalCents, coins int64, now time.Time) (bool, error)
	Refund(userID, orderID, refundID uint, totalCents, refundedCents, coins int64, now time.Time) (int64, error)
}
