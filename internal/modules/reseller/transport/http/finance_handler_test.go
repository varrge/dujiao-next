package resellerhttp_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"

	resellermodule "github.com/dujiao-next/internal/modules/reseller/contract"
	adminhttp "github.com/dujiao-next/internal/modules/reseller/transport/http/admin"
	userhttp "github.com/dujiao-next/internal/modules/reseller/transport/http/user"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type financeServiceStub struct {
	adminhttp.AdminWithdrawReviewService
	dashboard resellermodule.UserFinanceDashboard
	err       error
}

func (s financeServiceStub) GetUserFinanceDashboard(userID uint, includeTrend bool) (resellermodule.UserFinanceDashboard, error) {
	if !includeTrend {
		s.dashboard.CommissionTrend = nil
	}
	return s.dashboard, s.err
}

func (s financeServiceStub) ListUserBalanceAccounts(userID uint, filter resellermodule.UserBalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error) {
	return nil, 0, s.err
}

func (s financeServiceStub) ListUserLedgerEntries(userID uint, filter resellermodule.UserLedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	return nil, 0, s.err
}

func (s financeServiceStub) ListUserWithdrawRequests(userID uint, filter resellermodule.UserWithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error) {
	return nil, 0, s.err
}

func (s financeServiceStub) ApplyUserWithdraw(userID uint, input resellermodule.WithdrawApplyInput) (*resellerdomain.WithdrawRequest, error) {
	return nil, s.err
}

func (s financeServiceStub) ListAdminLedgerEntries(filter resellermodule.AdminLedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	return nil, 0, s.err
}

func (s financeServiceStub) ListAdminBalanceAccounts(filter resellermodule.AdminBalanceAccountListFilter) ([]resellerdomain.BalanceAccount, int64, error) {
	return nil, 0, s.err
}

func (s financeServiceStub) ListAdminWithdrawRequests(filter resellermodule.AdminWithdrawListFilter) ([]resellerdomain.WithdrawRequest, int64, error) {
	return nil, 0, s.err
}

func (s financeServiceStub) ReviewWithdraw(adminID, withdrawID uint, action, reason string, fee money.Amount) (*resellerdomain.WithdrawRequest, error) {
	return nil, s.err
}

func TestUserFinanceDashboardCommissionTrendOptIn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := financeServiceStub{dashboard: resellermodule.UserFinanceDashboard{
		Opened: true,
		CommissionTrend: &resellermodule.CommissionTrend{
			AsOf: time.Date(2026, 1, 5, 15, 30, 0, 0, time.FixedZone("CST", 8*60*60)),
			Currencies: []resellermodule.CurrencyCommissionTrend{{
				Currency: "CNY",
				Daily:    []resellermodule.CommissionPoint{{Start: "2026-01-05", Net: money.FromDecimal(decimal.RequireFromString("12.30"))}},
			}},
		},
	}}
	h := userhttp.NewUserFinanceHandler(stub, stub)
	for _, query := range []string{"", "?include_trend=false", "?include_trend=true", "?include_trend=invalid"} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/reseller/dashboard"+query, nil)
		c.Set("user_id", uint(9))
		h.GetDashboard(c)
		var resp struct {
			StatusCode int                        `json:"status_code"`
			Data       map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if query == "?include_trend=invalid" {
			if resp.StatusCode != response.CodeBadRequest {
				t.Fatalf("bad query accepted: %s", recorder.Body)
			}
			continue
		}
		trend, ok := resp.Data["commission_trend"]
		if resp.StatusCode != 0 || ok != (query == "?include_trend=true") {
			t.Fatalf("query %q got %s", query, recorder.Body)
		}
		if ok && (!bytes.Contains(trend, []byte(`"as_of":"2026-01-05T15:30:00+08:00"`)) ||
			!bytes.Contains(trend, []byte(`"net":"12.30"`)) || !bytes.Contains(trend, []byte(`"yesterday_same_time":"0.00"`))) {
			t.Fatalf("unexpected commission trend: %s", trend)
		}
	}
}

func TestUserFinanceHandlerMapsWithdrawError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := financeServiceStub{err: resellermodule.ErrWithdrawInsufficient}
	h := userhttp.NewUserFinanceHandler(stub, stub)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/reseller/withdraws", bytes.NewReader([]byte(`{"amount":"10","currency":"USD","channel":"usdt","account":"T"}`)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user_id", uint(9))

	h.ApplyWithdraw(c)

	var resp struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if resp.StatusCode != response.CodeBadRequest {
		t.Fatalf("expected bad request, body=%s", recorder.Body.String())
	}
}

func TestAdminFinanceHandlerMapsWithdrawStatusInvalid(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := financeServiceStub{err: resellermodule.ErrWithdrawStatusInvalid}
	h := adminhttp.NewAdminFinanceHandler(stub, stub)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/admin/resellers/withdraws/1/pay", nil)
	c.Set("admin_id", uint(1))
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	h.PayWithdraw(c)

	var resp struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if resp.StatusCode != response.CodeBadRequest {
		t.Fatalf("expected bad request, body=%s", recorder.Body.String())
	}
}

func TestAdminFinanceHandlerMapsNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := financeServiceStub{err: productcontract.ErrNotFound}
	h := adminhttp.NewAdminFinanceHandler(stub, stub)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/admin/resellers/withdraws/1/reject", bytes.NewReader([]byte(`{"reason":"x"}`)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("admin_id", uint(1))
	c.Params = gin.Params{{Key: "id", Value: "1"}}

	h.RejectWithdraw(c)

	var resp struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if resp.StatusCode != response.CodeNotFound {
		t.Fatalf("expected not found, body=%s", recorder.Body.String())
	}
}
