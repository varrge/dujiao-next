package application

import (
	"errors"
	"testing"

	referralcontract "github.com/dujiao-next/internal/modules/referral/contract"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/shopspring/decimal"
)

type coinQuoteStub struct{}

func (coinQuoteStub) QuoteForSite(_, _ uint, total int64) (referralcontract.Quote, error) {
	return referralcontract.Quote{Available: 500, MaxCoins: min(500, total/5)}, nil
}

func TestCoinAllocationUsesNetPricesAndStableRemainders(t *testing.T) {
	service := &OrderService{referrals: coinQuoteStub{}}
	result := orderBuildResult{
		Currency: "CNY", TotalAmount: decimal.New(1000, -2),
		Plans: []childOrderPlan{
			{TotalAmount: decimal.New(500, -2), CouponDiscount: decimal.New(167, -2)},
			{TotalAmount: decimal.New(333, -2)},
			{TotalAmount: decimal.New(334, -2)},
			{TotalAmount: decimal.NewFromInt(1), CouponDiscount: decimal.NewFromInt(1)},
		},
	}
	input := orderCreateParams{UserID: 1, UseCoins: true, ExpectedCoins: 200, ExpectedTotalCents: 800}
	if err := service.applyCoins(input, &result, false); err != nil {
		t.Fatal(err)
	}
	if !result.TotalAmount.Equal(decimal.NewFromInt(8)) || result.CoinsUsed != 200 {
		t.Fatalf("net total = %s coins=%d", result.TotalAmount, result.CoinsUsed)
	}
	for i, want := range []int64{67, 66, 67, 0} {
		if got := result.Plans[i].Item.CoinsUsed; got != want {
			t.Fatalf("item %d used %d coins, want %d", i, got, want)
		}
	}
}

func TestCoinRedemptionKeepsPositiveChildrenRefundable(t *testing.T) {
	service := &OrderService{referrals: coinQuoteStub{}}
	result := orderBuildResult{Currency: "CNY", TotalAmount: decimal.New(5, -2)}
	for range 5 {
		result.Plans = append(result.Plans, childOrderPlan{TotalAmount: decimal.New(1, -2)})
	}
	input := orderCreateParams{UserID: 1, UseCoins: true}
	if err := service.applyCoins(input, &result, true); err != nil || result.CoinQuote.MaxCoins != 0 {
		t.Fatalf("all one-cent orders must remain payable: %+v %v", result.CoinQuote, err)
	}
	result.Plans[0].TotalAmount = decimal.New(2, -2)
	result.TotalAmount = decimal.New(6, -2)
	input.ExpectedCoins, input.ExpectedTotalCents = 1, 5
	if err := service.applyCoins(input, &result, false); err != nil || result.Plans[0].Item.CoinsUsed != 1 || result.CoinsUsed != 1 {
		t.Fatalf("only the two-cent item can absorb a coin: %+v %v", result.Plans, err)
	}
}

func TestCoinExclusionsAndOverflow(t *testing.T) {
	service := &OrderService{referrals: coinQuoteStub{}}
	for _, tc := range []struct {
		input    orderCreateParams
		currency string
	}{
		{orderCreateParams{IsGuest: true}, "CNY"},
		{orderCreateParams{UserID: 1, Tenant: resellercontract.ResellerTenantContext("shop.example.com", 2, 3, "")}, "CNY"},
		{orderCreateParams{UserID: 1}, "USD"},
	} {
		tc.input.UseCoins = true
		result := orderBuildResult{TotalAmount: decimal.NewFromInt(10), Currency: tc.currency}
		if err := service.applyCoins(tc.input, &result, true); !errors.Is(err, referralcontract.ErrCoinsChanged) {
			t.Fatalf("ineligible preview accepted: %+v, %v", tc, err)
		}
	}
	if _, err := CoinCents(decimal.RequireFromString("999999999999999999.99")); !errors.Is(err, ErrInvalidOrderAmount) {
		t.Fatalf("overflowing cents accepted: %v", err)
	}
}
