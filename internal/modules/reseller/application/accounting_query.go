package application

import (
	"errors"
	"strings"
	"time"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/shared/money"
)

// AccountingQueryService 分销财务只读查询用例。
type AccountingQueryService struct {
	store resellercontract.AccountingQueryStore
}

func NewAccountingQueryService(store resellercontract.AccountingQueryStore) *AccountingQueryService {
	return &AccountingQueryService{store: store}
}

// RequireActiveProfile 校验分销资料处于可结算的激活状态。
func RequireActiveProfile(profile *resellerdomain.Profile) error {
	if profile == nil {
		return resellercontract.ErrNotOpened
	}
	if profile.Status != resellerdomain.ProfileStatusActive {
		return resellercontract.ErrProfileInactive
	}
	if profile.SettlementStatus != "" && profile.SettlementStatus != resellerdomain.SettlementStatusNormal {
		return resellercontract.ErrSettlementUnavailable
	}
	return nil
}

// WithdrawAvailability 返回当前资料是否允许提现及禁用原因。
func WithdrawAvailability(profile *resellerdomain.Profile) (bool, string) {
	if profile == nil {
		return false, ""
	}
	if profile.Status != resellerdomain.ProfileStatusActive {
		return false, resellercontract.WithdrawDisabledReasonProfileInactive
	}
	if profile.SettlementStatus != "" && profile.SettlementStatus != resellerdomain.SettlementStatusNormal {
		return false, resellercontract.WithdrawDisabledReasonSettlementUnavailable
	}
	return true, ""
}

func (s *AccountingQueryService) getProfileByUserID(userID uint) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || userID == 0 {
		return nil, resellercontract.ErrNotOpened
	}
	profile, err := s.store.GetProfileByUserID(userID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return nil, resellercontract.ErrNotOpened
	}
	return profile, nil
}

func (s *AccountingQueryService) GetUserFinanceDashboard(userID uint, includeTrend bool) (resellercontract.UserFinanceDashboard, error) {
	profile, err := s.getProfileByUserID(userID)
	if errors.Is(err, resellercontract.ErrNotOpened) {
		return resellercontract.UserFinanceDashboard{Opened: false}, nil
	}
	if err != nil {
		return resellercontract.UserFinanceDashboard{}, err
	}
	balances, _, err := s.store.ListBalanceAccounts(resellercontract.BalanceAccountListFilter{
		Page:       1,
		PageSize:   100,
		ResellerID: profile.ID,
	})
	if err != nil {
		return resellercontract.UserFinanceDashboard{}, err
	}
	commissions, err := s.store.CommissionSummary(profile.ID)
	if err != nil {
		return resellercontract.UserFinanceDashboard{}, err
	}
	var trend *resellercontract.CommissionTrend
	if includeTrend {
		trend, err = s.commissionTrend(profile.ID, commissions, time.Now())
		if err != nil {
			return resellercontract.UserFinanceDashboard{}, err
		}
	}
	withdrawEnabled, withdrawDisabledReason := WithdrawAvailability(profile)
	return resellercontract.UserFinanceDashboard{
		Commissions:            commissions,
		CommissionTrend:        trend,
		Opened:                 true,
		Profile:                profile,
		Balances:               balances,
		WithdrawEnabled:        withdrawEnabled,
		WithdrawDisabledReason: withdrawDisabledReason,
	}, nil
}

func (s *AccountingQueryService) commissionTrend(resellerID uint, summaries []resellercontract.CommissionSummary, now time.Time) (*resellercontract.CommissionTrend, error) {
	trend := &resellercontract.CommissionTrend{
		AsOf:       now,
		Currencies: make([]resellercontract.CurrencyCommissionTrend, 0, len(summaries)),
	}
	if len(summaries) == 0 {
		return trend, nil
	}

	const days, weeks = 7, 8
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	daysSinceMonday := (int(today.Weekday()) + 6) % 7
	monday := today.AddDate(0, 0, -daysSinceMonday)
	periods := make([]resellercontract.CommissionPeriod, 0, days+weeks+2)
	// 自然日、自然周用本地日历划分，今日和本周只算到查询时刻。
	addPeriods := func(start time.Time, count, step int) {
		for i := count - 1; i >= 0; i-- {
			from := start.AddDate(0, 0, -i*step)
			end := from.AddDate(0, 0, step)
			if i == 0 {
				end = now
			}
			periods = append(periods, resellercontract.CommissionPeriod{Start: from, End: end})
		}
	}
	addPeriods(today, days, 1)
	addPeriods(monday, weeks, 7)
	periods = append(periods,
		resellercontract.CommissionPeriod{Start: today.AddDate(0, 0, -1), End: now.AddDate(0, 0, -1)},
		resellercontract.CommissionPeriod{Start: monday.AddDate(0, 0, -7), End: now.AddDate(0, 0, -7)},
	)
	totals, err := s.store.CommissionPeriodTotals(resellerID, periods)
	if err != nil {
		return nil, err
	}
	// 沿用累计佣金的币种和顺序，确保近期无流水的币种也展示完整的零值序列。
	for _, summary := range summaries {
		values := totals[summary.Currency]
		if values == nil {
			values = make([]money.Amount, len(periods))
		}
		points := make([]resellercontract.CommissionPoint, days+weeks)
		for i := range points {
			points[i] = resellercontract.CommissionPoint{Start: periods[i].Start.Format(time.DateOnly), Net: values[i]}
		}
		trend.Currencies = append(trend.Currencies, resellercontract.CurrencyCommissionTrend{
			Currency:          summary.Currency,
			Daily:             points[:days],
			Weekly:            points[days:],
			YesterdaySameTime: values[days+weeks],
			LastWeekSameTime:  values[days+weeks+1],
		})
	}
	return trend, nil
}

func (s *AccountingQueryService) ListUserBalanceAccounts(userID uint, filter resellercontract.UserBalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error) {
	profile, err := s.getProfileByUserID(userID)
	if err != nil {
		return nil, 0, err
	}
	if err := RequireActiveProfile(profile); err != nil {
		return nil, 0, err
	}
	return s.store.ListBalanceAccounts(resellercontract.BalanceAccountListFilter{
		Page:       filter.Page,
		PageSize:   filter.PageSize,
		ResellerID: profile.ID,
		Currency:   strings.TrimSpace(filter.Currency),
		Status:     strings.TrimSpace(filter.Status),
	})
}

func (s *AccountingQueryService) ListUserLedgerEntries(userID uint, filter resellercontract.UserLedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	profile, err := s.getProfileByUserID(userID)
	if err != nil {
		return nil, 0, err
	}
	if err := RequireActiveProfile(profile); err != nil {
		return nil, 0, err
	}
	return s.store.ListLedgerEntries(resellercontract.LedgerListFilter{
		Page:       filter.Page,
		PageSize:   filter.PageSize,
		ResellerID: profile.ID,
		Currency:   strings.TrimSpace(filter.Currency),
		Type:       strings.TrimSpace(filter.Type),
		Status:     strings.TrimSpace(filter.Status),
		OrderID:    filter.OrderID,
	})
}

func (s *AccountingQueryService) ListUserWithdrawRequests(userID uint, filter resellercontract.UserWithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error) {
	profile, err := s.getProfileByUserID(userID)
	if err != nil {
		return nil, 0, err
	}
	if err := RequireActiveProfile(profile); err != nil {
		return nil, 0, err
	}
	return s.store.ListWithdrawRequests(resellercontract.WithdrawListFilter{
		Page:       filter.Page,
		PageSize:   filter.PageSize,
		ResellerID: profile.ID,
		Currency:   strings.TrimSpace(filter.Currency),
		Status:     strings.TrimSpace(filter.Status),
	})
}

func (s *AccountingQueryService) ListAdminLedgerEntries(filter resellercontract.AdminLedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	if s == nil || s.store == nil {
		return []resellerdomain.LedgerEntry{}, 0, nil
	}
	return s.store.ListAdminResellerLedgerEntries(resellercontract.AdminLedgerListFilter{
		Page:        filter.Page,
		PageSize:    filter.PageSize,
		ResellerID:  filter.ResellerID,
		UserID:      filter.UserID,
		Keyword:     strings.TrimSpace(filter.Keyword),
		Currency:    strings.TrimSpace(filter.Currency),
		Type:        strings.TrimSpace(filter.Type),
		Status:      strings.TrimSpace(filter.Status),
		OrderID:     filter.OrderID,
		OrderNo:     strings.TrimSpace(filter.OrderNo),
		CreatedFrom: filter.CreatedFrom,
		CreatedTo:   filter.CreatedTo,
	})
}

func (s *AccountingQueryService) ListAdminBalanceAccounts(filter resellercontract.AdminBalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error) {
	if s == nil || s.store == nil {
		return []resellerdomain.BalanceAccount{}, 0, nil
	}
	return s.store.ListAdminResellerBalanceAccounts(resellercontract.AdminBalanceAccountListFilter{
		Page:       filter.Page,
		PageSize:   filter.PageSize,
		ResellerID: filter.ResellerID,
		UserID:     filter.UserID,
		Keyword:    strings.TrimSpace(filter.Keyword),
		Currency:   strings.TrimSpace(filter.Currency),
		Status:     strings.TrimSpace(filter.Status),
	})
}

func (s *AccountingQueryService) ListAdminWithdrawRequests(filter resellercontract.AdminWithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error) {
	if s == nil || s.store == nil {
		return []resellerdomain.WithdrawRequest{}, 0, nil
	}
	return s.store.ListAdminResellerWithdrawRequests(resellercontract.AdminWithdrawListFilter{
		Page:        filter.Page,
		PageSize:    filter.PageSize,
		ResellerID:  filter.ResellerID,
		UserID:      filter.UserID,
		Keyword:     strings.TrimSpace(filter.Keyword),
		Currency:    strings.TrimSpace(filter.Currency),
		Status:      strings.TrimSpace(filter.Status),
		CreatedFrom: filter.CreatedFrom,
		CreatedTo:   filter.CreatedTo,
	})
}
