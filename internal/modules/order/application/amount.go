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
	tenant := input.Tenant
	invalidShop := tenant.ResellerID != nil && (!tenant.IsReseller() || *tenant.ResellerID == 0 || s.resellerPricingResolver == nil)
	if s.referrals == nil || input.UserID == 0 || input.IsGuest || tenant.Unavailable || invalidShop || result.Currency != "CNY" {
		if input.UseCoins {
			return referralcontract.ErrCoinsChanged
		}
		return nil
	}
	total, err := CoinCents(result.TotalAmount)
	if err != nil {
		return err
	}
	var siteID uint
	if input.Tenant.ResellerID != nil {
		siteID = *input.Tenant.ResellerID
	}
	quote, err := s.referrals.QuoteForSite(siteID, input.UserID, total)
	if err != nil {
		return err
	}
	// 退款按现金金额处理。每个正价子单至少留一分，避免某一项仅用硬币支付、
	// 其他子单退款后又返还整单硬币。
	capacity := total
	for _, plan := range result.Plans {
		if plan.TotalAmount.GreaterThan(plan.CouponDiscount) {
			capacity--
		}
	}
	quote.MaxCoins = min(quote.MaxCoins, max(capacity, 0))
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
	if err := allocateCoins(result.Plans, coins, capacity); err != nil {
		return err
	}
	result.CoinsUsed = coins
	result.TotalAmount = decimal.New(total-coins, -2)
	return nil
}

// allocateCoins uses exact division and largest remainders. Ties preserve checkout order.
func allocateCoins(plans []childOrderPlan, coins, capacity int64) error {
	type share struct {
		index     int
		remainder int64
	}
	shares := make([]share, 0, len(plans))
	left := coins
	for i := range plans {
		p := &plans[i]
		weight := normalizeOrderAmount(p.TotalAmount.Sub(p.CouponDiscount)).Shift(2).Sub(decimal.NewFromInt(1))
		if !weight.IsPositive() {
			continue
		}
		base, rem := weight.Mul(decimal.NewFromInt(coins)).QuoRem(decimal.NewFromInt(capacity), 0)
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
	if order.UserID == 0 || order.ParentID != nil || order.Currency != "CNY" || !order.TotalAmount.Decimal.IsPositive() {
		return nil
	}
	ledger := tx.Referrals(order.ResellerID)
	if ledger == nil {
		if order.CoinsUsed > 0 {
			return referralcontract.ErrCoinsChanged
		}
		return nil
	}
	total, err := CoinCents(order.TotalAmount.Decimal)
	if err != nil {
		return err
	}
	first, err := ledger.Paid(order.UserID, order.ID, total, order.CoinsUsed, now)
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
