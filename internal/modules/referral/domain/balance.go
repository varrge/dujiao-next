package domain

import (
	"errors"
	"math/bits"
)

// Portion floors whole coins without overflowing the intermediate product.
// The numerator is always between zero and the denominator.
func Portion(amount, numerator, denominator int64) int64 {
	hi, lo := bits.Mul64(uint64(amount), uint64(numerator))
	n, _ := bits.Div64(hi, lo, uint64(denominator))
	return int64(n)
}

func (a *Account) credit(n int64) {
	offset := min(n, a.Debt)
	a.Debt -= offset
	a.Available += n - offset
}

// Apply changes only the coin balances. Reserved coins belong to the pending
// order until it is paid or canceled, even if a friend gets a refund meanwhile.
func (a *Account) Apply(kind string, n int64, pending bool) error {
	if n <= 0 {
		return errors.New("invalid coin movement")
	}
	switch kind {
	case "pending":
		a.Pending += n
	case "earn":
		a.Pending -= n
		a.TotalEarned += n
		a.credit(n)
	case "reverse":
		if pending {
			a.Pending -= n
		} else {
			a.TotalEarned -= n
			take := min(a.Available, n)
			a.Available -= take
			a.Debt += n - take
		}
	case "lock":
		a.Available -= n
		a.Locked += n
	case "release":
		a.Locked -= n
		a.credit(n)
	case "spend":
		a.Locked -= n
	case "refund":
		a.credit(n)
	default:
		return errors.New("unknown coin movement")
	}
	if min(a.Available, a.Pending, a.Locked, a.Debt, a.TotalEarned) < 0 {
		return errors.New("invalid coin balance")
	}
	return nil
}
