package integrationtest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/modules/referral/infrastructure/gormstore"
	referralhttp "github.com/dujiao-next/internal/modules/referral/transport/http"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Exercise the same handlers and response envelopes used by both storefront and admin.
func TestReferralHTTP(t *testing.T) {
	db := referralDB(t, "")
	store := gormstore.New(db)
	engine := gin.New()
	referralhttp.RegisterPublicRoutes(engine.Group("/public"), store)
	referralhttp.RegisterUserRoutes(engine.Group("", func(c *gin.Context) { c.Set("user_id", uint(1)) }), store)
	referralhttp.RegisterAdminRoutes(engine.Group("/admin", func(c *gin.Context) { c.Set("admin_id", uint(9)) }), store)
	call := func(method, path, body string, ok bool) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		var response struct {
			Status int             `json:"status_code"`
			Data   json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &response))
		require.Equal(t, ok, response.Status == 0, res.Body.String())
		return string(response.Data)
	}
	require.JSONEq(t, `{"enabled":true,"reward_percent":5,"hold_hours":24,"redeem_percent":20}`, call("GET", "/public/referrals/policy", "", true))
	call("PUT", "/admin/referrals/policy", `{"enabled":false,"reward_percent":5,"hold_hours":24,"redeem_percent":100}`, false)
	require.Contains(t, call("GET", "/referrals/me", "", true), `"code":"`)
	now := time.Now().Add(-25 * time.Hour)
	invite(t, db, 1, 2, now)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		_, err := tx.Paid(2, 77, 10000, 0, now)
		return err
	}))
	body := call("GET", "/referrals/me?user_id=2&page_size=1", "", true)
	for _, field := range []string{`"available":500`, `"status":"available"`, `"ledger_total":2`} {
		require.Contains(t, body, field)
	}
	for _, field := range []string{"order_id", "invitee_id", "reference", "email", "reason"} {
		require.NotContains(t, body, field)
	}
	call("PATCH", "/admin/referrals/accounts/1/freeze", `{"frozen":true,"reason":"  "}`, false)
	call("PATCH", "/admin/referrals/accounts/1/freeze", `{"frozen":true,"reason":"review-only"}`, true)
	require.Contains(t, call("GET", "/admin/referrals/accounts?review=true&user_id=1", "", true), "review-only")
	require.Contains(t, call("GET", "/admin/referrals/ledger?user_id=1", "", true), `"admin_id":9`)
	require.Contains(t, call("GET", "/admin/referrals/bindings?user_id=1", "", true), `"invitee_id":2`)
	require.NotContains(t, call("GET", "/referrals/me", "", true), "review-only")
	call("GET", "/admin/referrals/accounts?user_id=oops", "", false)
	q, err := store.Quote(1, 3000)
	require.NoError(t, err)
	require.Zero(t, q.MaxCoins)
	call("PATCH", "/admin/referrals/accounts/1/freeze", `{"frozen":false,"reason":"cleared"}`, true)
	const updated = `{"enabled":false,"reward_percent":6,"hold_hours":0,"redeem_percent":10}`
	require.JSONEq(t, updated, call("PUT", "/admin/referrals/policy", updated, true))
	require.JSONEq(t, updated, call("GET", "/public/referrals/policy", "", true))
	q, err = store.Quote(1, 3000)
	require.NoError(t, err)
	require.EqualValues(t, 300, q.MaxCoins)
}
