package application

import (
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

func TestNeutralProfitStatusUnavailableWhenIneligible(t *testing.T) {
	status := neutralProfitStatus(resellerdomain.OrderSnapshot{
		ProfitEligible: false,
		ProfitAmount:   money.FromDecimal(decimal.NewFromInt(10)),
	}, orderdomain.Order{Status: constants.OrderStatusPaid}, nil)
	if status != resellercontract.ProfitStatusUnavailable {
		t.Fatalf("expected unavailable, got %s", status)
	}
}

func TestMaskBuyerEmail(t *testing.T) {
	if got := maskBuyerEmail("ashang@example.com"); got != "a***@example.com" {
		t.Fatalf("unexpected mask: %s", got)
	}
}

func TestOrderQueryServiceRejectsInactiveProfile(t *testing.T) {
	svc := NewOrderQueryService(orderQueryStoreStub{profile: &resellerdomain.Profile{
		ID:     1,
		UserID: 9,
		Status: resellerdomain.ProfileStatusDisabled,
	}})
	_, _, err := svc.ListUserOrders(9, resellercontract.OrderListInput{Page: 1, PageSize: 10})
	if err != resellercontract.ErrProfileInactive {
		t.Fatalf("expected profile inactive, got %v", err)
	}
}

type orderQueryStoreStub struct {
	profile *resellerdomain.Profile
}

func (s orderQueryStoreStub) GetProfileByUserID(userID uint) (*resellerdomain.Profile, error) {
	return s.profile, nil
}
func (s orderQueryStoreStub) GetProfileByID(id uint) (*resellerdomain.Profile, error) {
	return s.profile, nil
}
func (s orderQueryStoreStub) ListOrderSnapshotsByReseller(filter resellercontract.OrderSnapshotListFilter) ([]resellercontract.OrderSnapshotRow, int64, error) {
	return nil, 0, nil
}
func (s orderQueryStoreStub) StatsOrderSnapshotsByReseller(filter resellercontract.OrderSnapshotListFilter) (resellercontract.OrderStatsRow, error) {
	return resellercontract.OrderStatsRow{}, nil
}
func (s orderQueryStoreStub) ListDownlineOrders(filter resellercontract.DownlineOrderFilter) ([]resellercontract.DownlineOrderRow, int64, error) {
	return nil, 0, nil
}
func (s orderQueryStoreStub) GetWorkbench(resellerID uint, dayStart time.Time) (resellercontract.Workbench, error) {
	return resellercontract.Workbench{}, nil
}
func (s orderQueryStoreStub) ListMembers(resellerID uint, page, pageSize int) ([]resellercontract.Member, int64, error) {
	return nil, 0, nil
}
func (s orderQueryStoreStub) GetOrderSnapshotByResellerOrderNo(resellerID uint, orderNo string) (*resellercontract.OrderSnapshotRow, error) {
	return nil, nil
}
