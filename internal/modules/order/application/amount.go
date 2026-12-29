package application

import (
	"sort"
	"time"

	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	referralcontract "github.com/dujiao-next/internal/modules/referral/contract"

	"github.com/shopspring/decimal"
)

func normalizeOrderAmount(amount decimal.Decimal) decimal.Decimal {
	normalized := amount.Round(2)
	if normalized.LessThan(decimal.Zero) {
		return decimal.Zero
	}
	return normalized
}

// CoinCents converts monetary snapshots to integer cents without wrapping oversized amounts.
func CoinCents(amount decimal.Decimal) (int64, error) {
	cents := amount.Round(2).Shift(2).BigInt()
	if cents.Sign() < 0 || !cents.IsInt64() {
		return 0, ErrInvalidOrderAmount
	}
	return cents.Int64(), nil
}

// applyCoins runs after all other discounts, before wallet-only checks and the order transaction.
func (s *OrderService) applyCoins(input orderCreateParams, result *orderBuildResult, preview bool) error {
	if !preview && !input.UseCoins {
		return nil
	}
	if s.referrals == nil || input.UserID == 0 || input.IsGuest || input.Tenant.ResellerID != nil || input.Tenant.Unavailable || result.Currency != "CNY" {
		if input.UseCoins {
			return referralcontract.ErrCoinsChanged
		}
		return nil
	}
	total, err := CoinCents(result.TotalAmount)
	if err != nil {
		return err
	}
	quote, err := s.referrals.Quote(input.UserID, total)
	if err != nil {
		return err
	}
	result.CoinQuote = quote
	if !input.UseCoins {
		return nil
	}
	coins := quote.MaxCoins
	if !preview && (coins <= 0 || coins != input.ExpectedCoins || total-coins != input.ExpectedTotalCents) {
		return referralcontract.ErrCoinsChanged
	}
	if coins == 0 {
		return nil
	}
	if coins < 0 || coins >= total || coins > quote.Available {
		return referralcontract.ErrCoinsChanged
	}
	if err := allocateCoins(result.Plans, coins, total); err != nil {
		return err
	}
	result.CoinsUsed = coins
	result.TotalAmount = decimal.New(total-coins, -2)
	return nil
}

// allocateCoins uses exact division and largest remainders. Ties preserve checkout order.
func allocateCoins(plans []childOrderPlan, coins, total int64) error {
	type share struct {
		index     int
		remainder int64
	}
	shares := make([]share, 0, len(plans))
	left := coins
	for i := range plans {
		p := &plans[i]
		net := normalizeOrderAmount(p.TotalAmount.Sub(p.CouponDiscount)).Shift(2)
		base, rem := net.Mul(decimal.NewFromInt(coins)).QuoRem(decimal.NewFromInt(total), 0)
		p.Item.CoinsUsed = base.IntPart()
		left -= p.Item.CoinsUsed
		if rem.IsPositive() {
			shares = append(shares, share{i, rem.IntPart()})
		}
	}
	if left < 0 || left > int64(len(shares)) {
		return ErrInvalidOrderAmount
	}
	sort.SliceStable(shares, func(i, j int) bool { return shares[i].remainder > shares[j].remainder })
	for _, s := range shares[:left] {
		plans[s.index].Item.CoinsUsed++
	}
	return nil
}

// PostOrderCoins runs once per paid root order, in the payment transaction.
// Persist the attribution before any retryable affiliate work can observe the order.
func PostOrderCoins(tx ordercontract.Transaction, order *orderdomain.Order, now time.Time) error {
	if order.UserID == 0 || order.ParentID != nil || order.ResellerID != nil || order.Currency != "CNY" || !order.TotalAmount.Decimal.IsPositive() {
		return nil
	}
	total, err := CoinCents(order.TotalAmount.Decimal)
	if err != nil {
		return err
	}
	first, err := tx.Referrals().Paid(order.UserID, order.ID, total, order.CoinsUsed, now)
	if err != nil || !first {
		return err
	}
	mark := func(o *orderdomain.Order) error {
		o.ReferralFirstOrder = true
		return tx.Orders().UpdateFields(o.ID, map[string]interface{}{"referral_first_order": true})
	}
	if err := mark(order); err != nil {
		return err
	}
	for i := range order.Children {
		if err := mark(&order.Children[i]); err != nil {
			return err
		}
	}
	return nil
}
