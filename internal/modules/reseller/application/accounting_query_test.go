package application

import (
	"testing"
	"time"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type accountingQueryStoreStub struct {
	profile      *resellerdomain.Profile
	balances     []resellerdomain.BalanceAccount
	commissions  []resellercontract.CommissionSummary
	periodTotals func(uint, []resellercontract.CommissionPeriod) (map[string][]money.Amount, error)
	err          error
}

func (s accountingQueryStoreStub) CommissionSummary(resellerID uint) ([]resellercontract.CommissionSummary, error) {
	return s.commissions, s.err
}

func (s accountingQueryStoreStub) CommissionPeriodTotals(resellerID uint, periods []resellercontract.CommissionPeriod) (map[string][]money.Amount, error) {
	return s.periodTotals(resellerID, periods)
}

func (s accountingQueryStoreStub) GetProfileByUserID(userID uint) (*resellerdomain.Profile, error) {
	return s.profile, s.err
}

func (s accountingQueryStoreStub) ListBalanceAccounts(filter resellercontract.BalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error) {
	return s.balances, int64(len(s.balances)), s.err
}

func (s accountingQueryStoreStub) ListLedgerEntries(filter resellercontract.LedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	return nil, 0, s.err
}

func (s accountingQueryStoreStub) ListWithdrawRequests(filter resellercontract.WithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error) {
	return nil, 0, s.err
}

func (s accountingQueryStoreStub) ListAdminResellerLedgerEntries(filter resellercontract.AdminLedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	return nil, 0, s.err
}

func (s accountingQueryStoreStub) ListAdminResellerBalanceAccounts(filter resellercontract.AdminBalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error) {
	return nil, 0, s.err
}

func (s accountingQueryStoreStub) ListAdminResellerWithdrawRequests(filter resellercontract.AdminWithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error) {
	return nil, 0, s.err
}

func TestAccountingQueryServiceDashboardNotOpened(t *testing.T) {
	svc := NewAccountingQueryService(accountingQueryStoreStub{})
	got, err := svc.GetUserFinanceDashboard(1, true)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.Opened || got.CommissionTrend != nil {
		t.Fatalf("expected not opened")
	}
}

func TestCommissionTrendCalendarAndComparisons(t *testing.T) {
	loc := time.FixedZone("CST", 8*60*60)
	now := time.Date(2026, 1, 4, 15, 34, 12, 0, loc) // 周日，日/周序列均跨年。
	svc := NewAccountingQueryService(accountingQueryStoreStub{
		periodTotals: func(id uint, periods []resellercontract.CommissionPeriod) (map[string][]money.Amount, error) {
			if id != 29 || len(periods) != 17 {
				t.Fatalf("reseller=%d periods=%d", id, len(periods))
			}
			for _, test := range []struct {
				index      int
				start, end string
			}{
				{0, "2025-12-29 00:00:00", "2025-12-30 00:00:00"},
				{6, "2026-01-04 00:00:00", "2026-01-04 15:34:12"},
				{7, "2025-11-10 00:00:00", "2025-11-17 00:00:00"},
				{14, "2025-12-29 00:00:00", "2026-01-04 15:34:12"},
				{15, "2026-01-03 00:00:00", "2026-01-03 15:34:12"},
				{16, "2025-12-22 00:00:00", "2025-12-28 15:34:12"},
			} {
				p := periods[test.index]
				if p.Start.Format(time.DateTime) != test.start || p.End.Format(time.DateTime) != test.end || p.Start.Location() != loc {
					t.Errorf("period %d = %+v", test.index, p)
				}
			}
			values := make([]money.Amount, len(periods))
			for i := range values {
				values[i] = money.FromDecimal(decimal.NewFromInt(int64(i + 1)))
			}
			return map[string][]money.Amount{"CNY": values}, nil
		},
	})
	trend, err := svc.commissionTrend(29, []resellercontract.CommissionSummary{{Currency: "CNY"}, {Currency: "USD"}}, now)
	if err != nil || !trend.AsOf.Equal(now) || len(trend.Currencies) != 2 {
		t.Fatalf("got trend %+v, err %v", trend, err)
	}
	cny, usd := trend.Currencies[0], trend.Currencies[1]
	if cny.Currency != "CNY" || len(cny.Daily) != 7 || len(cny.Weekly) != 8 || cny.Daily[6].Net.String() != "7.00" ||
		cny.Weekly[7].Start != "2025-12-29" || cny.Weekly[7].Net.String() != "15.00" ||
		cny.YesterdaySameTime.String() != "16.00" || cny.LastWeekSameTime.String() != "17.00" {
		t.Fatalf("unexpected CNY trend %+v", cny)
	}
	if usd.Currency != "USD" || usd.Daily[6].Start != "2026-01-04" || !usd.Daily[6].Net.IsZero() || !usd.Weekly[7].Net.IsZero() {
		t.Fatalf("expected zero-filled USD trend %+v", usd)
	}
}

func TestDashboardWithoutCommissionTrend(t *testing.T) {
	svc := NewAccountingQueryService(accountingQueryStoreStub{
		profile:     &resellerdomain.Profile{ID: 1},
		commissions: []resellercontract.CommissionSummary{{Currency: "CNY"}},
		periodTotals: func(uint, []resellercontract.CommissionPeriod) (map[string][]money.Amount, error) {
			t.Fatal("unexpected trend query")
			return nil, nil
		},
	})
	got, err := svc.GetUserFinanceDashboard(2, false)
	if err != nil || got.CommissionTrend != nil || len(got.Commissions) != 1 {
		t.Fatalf("got dashboard %+v, err %v", got, err)
	}
}

func TestDashboardWithoutCommissionHistory(t *testing.T) {
	svc := NewAccountingQueryService(accountingQueryStoreStub{profile: &resellerdomain.Profile{ID: 1}})
	got, err := svc.GetUserFinanceDashboard(2, true)
	if err != nil || got.CommissionTrend == nil || got.CommissionTrend.Currencies == nil || len(got.CommissionTrend.Currencies) != 0 {
		t.Fatalf("got dashboard %+v, err %v", got, err)
	}
}

func TestRequireActiveProfileSettlementFrozen(t *testing.T) {
	err := RequireActiveProfile(&resellerdomain.Profile{
		Status:           resellerdomain.ProfileStatusActive,
		SettlementStatus: resellerdomain.SettlementStatusFrozen,
	})
	if err != resellercontract.ErrSettlementUnavailable {
		t.Fatalf("expected settlement unavailable, got %v", err)
	}
}

func TestWithdrawAvailabilityProfileInactive(t *testing.T) {
	ok, reason := WithdrawAvailability(&resellerdomain.Profile{Status: resellerdomain.ProfileStatusDisabled})
	if ok || reason != resellercontract.WithdrawDisabledReasonProfileInactive {
		t.Fatalf("unexpected availability: ok=%v reason=%s", ok, reason)
	}
}
