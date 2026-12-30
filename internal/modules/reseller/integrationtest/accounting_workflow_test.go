package integrationtest

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"

	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"

	resellerapplication "github.com/dujiao-next/internal/modules/reseller/application"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellergormstore "github.com/dujiao-next/internal/modules/reseller/infrastructure/gormstore"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/testkit/memorysettings"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type resellerAccountingTestHarness struct {
	query    *resellerapplication.AccountingQueryService
	withdraw *resellerapplication.AccountingWithdrawService
	ledger   *resellerapplication.AccountingLedgerService
	store    *resellergormstore.Store
}

func newResellerAccountingTestHarness(store *resellergormstore.Store, confirmDays int) resellerAccountingTestHarness {
	ledger := resellerapplication.NewAccountingLedgerService(store, confirmDays)
	return resellerAccountingTestHarness{
		query:    resellerapplication.NewAccountingQueryService(store),
		withdraw: resellerapplication.NewAccountingWithdrawService(store),
		ledger:   ledger,
		store:    store,
	}
}

var resellerTestSeq atomic.Int64

func uniqueResellerTestSeq() int64 {
	return time.Now().UnixNano() + resellerTestSeq.Add(1)
}

func openResellerAccountingServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:reseller_accounting_service_%d?mode=memory&cache=shared", uniqueResellerTestSeq())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&paymentdomain.Payment{},
		&paymentdomain.PaymentChannel{},
		&orderdomain.OrderRefundRecord{},
		&resellerdomain.Profile{},
		&resellerdomain.OrderSnapshot{},
		&resellerdomain.OrderShare{},
		&resellerdomain.Domain{},
		&resellerdomain.LedgerEntry{},
		&resellerdomain.WithdrawRequest{},
		&resellerdomain.BalanceAccount{},
	); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	return db
}

func seedResellerAccountingProfile(t *testing.T, db *gorm.DB) resellerdomain.Profile {
	t.Helper()
	user := userdomain.User{Email: fmt.Sprintf("reseller-%d@example.test", uniqueResellerTestSeq()), PasswordHash: "x"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create reseller user failed: %v", err)
	}
	profile := resellerdomain.Profile{
		UserID:           user.ID,
		Status:           resellerdomain.ProfileStatusActive,
		SettlementStatus: resellerdomain.SettlementStatusNormal,
	}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create reseller profile failed: %v", err)
	}
	return profile
}

func TestResellerAccountingServiceListAdminWithdrawRequests(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 7)
	profile := seedResellerAccountingProfile(t, db)
	req := resellerdomain.WithdrawRequest{
		ResellerID: profile.ID,
		Amount:     money.FromDecimal(decimal.NewFromInt(25)),
		Currency:   "USD",
		Channel:    "USDT",
		Account:    "TserviceWithdraw",
		Status:     resellerdomain.WithdrawStatusPending,
	}
	if err := db.Create(&req).Error; err != nil {
		t.Fatalf("create withdraw failed: %v", err)
	}

	rows, total, err := svc.query.ListAdminWithdrawRequests(resellercontract.AdminWithdrawListFilter{
		Page:       1,
		PageSize:   20,
		ResellerID: profile.ID,
		Currency:   " USD ",
		Status:     " pending ",
	})
	if err != nil {
		t.Fatalf("ListAdminWithdrawRequests failed: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != req.ID {
		t.Fatalf("expected created withdraw, total=%d rows=%+v", total, rows)
	}
}

func TestResellerAccountingServiceGetUserFinanceDashboardScopesToUserProfile(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	profile := seedResellerAccountingProfile(t, db)
	other := seedResellerAccountingProfile(t, db)
	if err := db.Create(&resellerdomain.BalanceAccount{
		ResellerID:           profile.ID,
		Currency:             "USD",
		Status:               resellerdomain.BalanceStatusNormal,
		AvailableAmountCache: money.FromDecimal(decimal.RequireFromString("18.50")),
	}).Error; err != nil {
		t.Fatalf("create balance failed: %v", err)
	}
	if err := db.Create(&resellerdomain.BalanceAccount{
		ResellerID:           other.ID,
		Currency:             "USD",
		Status:               resellerdomain.BalanceStatusNormal,
		AvailableAmountCache: money.FromDecimal(decimal.RequireFromString("99.00")),
	}).Error; err != nil {
		t.Fatalf("create other balance failed: %v", err)
	}

	// 上周必然已结束，避免依赖测试运行时刻在本周内所处的位置。
	posted := time.Now().AddDate(0, 0, -7)
	for _, id := range []uint{profile.ID, other.ID} {
		if err := db.Create(&resellerdomain.LedgerEntry{
			ResellerID: id, CreatedAt: posted, Currency: "USD", Amount: money.FromDecimal(decimal.RequireFromString("18.50")),
			Type: resellerdomain.LedgerTypeOrderProfit, Status: resellerdomain.LedgerStatusAvailable,
			IdempotencyKey: fmt.Sprintf("dashboard:%d", id),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	dashboard, err := svc.query.GetUserFinanceDashboard(profile.UserID, true)
	if err != nil {
		t.Fatalf("GetUserFinanceDashboard failed: %v", err)
	}
	if !dashboard.Opened || dashboard.Profile == nil || dashboard.Profile.ID != profile.ID {
		t.Fatalf("expected opened dashboard for profile %d, got %+v", profile.ID, dashboard)
	}
	if !dashboard.WithdrawEnabled || dashboard.WithdrawDisabledReason != "" {
		t.Fatalf("expected active normal profile withdraw enabled, got %+v", dashboard)
	}
	if len(dashboard.Balances) != 1 || dashboard.Balances[0].AvailableAmountCache.String() != "18.50" {
		t.Fatalf("expected scoped balances, got %+v", dashboard.Balances)
	}
	trend := dashboard.CommissionTrend
	if trend == nil || len(trend.Currencies) != 1 {
		t.Fatalf("missing commission trend: %+v", trend)
	}
	usd := trend.Currencies[0]
	if usd.Currency != "USD" || len(usd.Weekly) != 8 || usd.Weekly[6].Net.String() != "18.50" || !usd.Weekly[7].Net.IsZero() {
		t.Fatalf("expected only this profile's commission from last week, got %+v", usd)
	}
}

func TestResellerAccountingServiceGetUserFinanceDashboardMarksWithdrawUnavailable(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)

	inactive := seedResellerAccountingProfile(t, db)
	inactive.Status = resellerdomain.ProfileStatusDisabled
	if err := db.Save(&inactive).Error; err != nil {
		t.Fatalf("disable profile failed: %v", err)
	}
	inactiveDashboard, err := svc.query.GetUserFinanceDashboard(inactive.UserID, false)
	if err != nil {
		t.Fatalf("GetUserFinanceDashboard inactive failed: %v", err)
	}
	if !inactiveDashboard.Opened || inactiveDashboard.WithdrawEnabled || inactiveDashboard.WithdrawDisabledReason != resellercontract.WithdrawDisabledReasonProfileInactive {
		t.Fatalf("expected inactive profile withdraw disabled, got %+v", inactiveDashboard)
	}

	frozen := seedResellerAccountingProfile(t, db)
	frozen.SettlementStatus = resellerdomain.SettlementStatusFrozen
	if err := db.Save(&frozen).Error; err != nil {
		t.Fatalf("freeze settlement failed: %v", err)
	}
	frozenDashboard, err := svc.query.GetUserFinanceDashboard(frozen.UserID, false)
	if err != nil {
		t.Fatalf("GetUserFinanceDashboard frozen failed: %v", err)
	}
	if !frozenDashboard.Opened || frozenDashboard.WithdrawEnabled || frozenDashboard.WithdrawDisabledReason != resellercontract.WithdrawDisabledReasonSettlementUnavailable {
		t.Fatalf("expected frozen settlement withdraw disabled, got %+v", frozenDashboard)
	}
}

func TestResellerAccountingServiceApplyUserWithdrawRequiresActiveNormalProfile(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	profile := seedResellerAccountingProfile(t, db)
	profile.Status = resellerdomain.ProfileStatusDisabled
	if err := db.Save(&profile).Error; err != nil {
		t.Fatalf("disable profile failed: %v", err)
	}

	_, err := svc.withdraw.ApplyUserWithdraw(profile.UserID, resellercontract.WithdrawApplyInput{
		Amount:   decimal.NewFromInt(10),
		Currency: "USD",
		Channel:  "USDT",
		Account:  "T-address",
	})
	if !errors.Is(err, resellercontract.ErrProfileInactive) {
		t.Fatalf("expected ErrProfileInactive, got %v", err)
	}
}

func seedPaidResellerOrderSnapshot(t *testing.T, db *gorm.DB, eligible bool) (orderdomain.Order, paymentdomain.Payment, resellerdomain.OrderSnapshot) {
	t.Helper()
	user := userdomain.User{Email: fmt.Sprintf("buyer-%d@example.test", uniqueResellerTestSeq()), PasswordHash: "x"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	profile := resellerdomain.Profile{UserID: user.ID, Status: resellerdomain.ProfileStatusActive, SettlementStatus: resellerdomain.SettlementStatusNormal}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create profile failed: %v", err)
	}
	resellerID := profile.ID
	now := time.Now()
	order := orderdomain.Order{
		OrderNo:              fmt.Sprintf("DJ-RES-%d", uniqueResellerTestSeq()),
		UserID:               user.ID,
		Status:               constants.OrderStatusPaid,
		TotalAmount:          money.FromDecimal(decimal.NewFromInt(130)),
		OriginalAmount:       money.FromDecimal(decimal.NewFromInt(130)),
		Currency:             "USD",
		WalletPaidAmount:     money.FromDecimal(decimal.NewFromInt(30)),
		OnlinePaidAmount:     money.FromDecimal(decimal.NewFromInt(100)),
		ResellerID:           &resellerID,
		ResellerDomain:       "shop.example.test",
		ResellerProfitAmount: money.FromDecimal(decimal.NewFromInt(30)),
		PaidAt:               &now,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	channel := paymentdomain.PaymentChannel{
		Name:         "Stripe",
		ProviderType: constants.PaymentProviderOfficial,
		ChannelType:  constants.PaymentChannelTypeStripe,
		IsActive:     true,
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatalf("create payment channel failed: %v", err)
	}
	payment := paymentdomain.Payment{
		OrderID:   order.ID,
		ChannelID: channel.ID,
		Status:    constants.PaymentStatusSuccess,
		Amount:    money.FromDecimal(decimal.NewFromInt(100)),
		Currency:  "USD",
		PaidAt:    &now,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(&payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	snapshot := resellerdomain.OrderSnapshot{
		OrderID:           order.ID,
		ResellerID:        profile.ID,
		Domain:            "shop.example.test",
		Currency:          "USD",
		ResellerUserID:    profile.UserID,
		BuyerUserID:       user.ID,
		BaseAmount:        money.FromDecimal(decimal.NewFromInt(100)),
		ResellerAmount:    money.FromDecimal(decimal.NewFromInt(130)),
		ProfitAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		ProfitEligible:    eligible,
		ProfitBlockReason: "",
		PricingSnapshotJSON: jsonmap.JSON{
			"base_amount":     "100.00",
			"reseller_amount": "130.00",
			"profit_amount":   "30.00",
			"items": []interface{}{
				map[string]interface{}{
					"order_item_id":         "1",
					"product_id":            "10",
					"sku_id":                "100",
					"quantity":              "2",
					"base_total_amount":     "100.00",
					"reseller_total_amount": "130.00",
					"profit_amount":         "30.00",
				},
			},
		},
		RiskSnapshotJSON: jsonmap.JSON{"profit_eligible": eligible},
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if !eligible {
		snapshot.ProfitBlockReason = "self_dealing_owner"
	}
	if err := db.Create(&snapshot).Error; err != nil {
		t.Fatalf("create snapshot failed: %v", err)
	}
	if !eligible {
		if err := db.Model(&snapshot).Update("profit_eligible", false).Error; err != nil {
			t.Fatalf("force snapshot profit_eligible=false failed: %v", err)
		}
		snapshot.ProfitEligible = false
	}
	return order, payment, snapshot
}

func TestDirectResellerRefundUsesChildProfitWhenIdentified(t *testing.T) {
	for _, test := range []struct {
		name   string
		line   int
		legacy bool
		want   string
	}{
		{"profitable child", 0, false, "-20.00"},
		{"zero profit child", 1, false, "0.00"},
		{"legacy snapshot without child IDs", 0, true, "-10.00"},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := openResellerAccountingServiceTestDB(t)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			order, payment, snap := seedPaidResellerOrderSnapshot(t, db, true)
			amount := func(n int64) money.Amount { return money.FromDecimal(decimal.NewFromInt(n)) }
			order.TotalAmount, order.ResellerProfitAmount = amount(100), amount(20)
			must(db.Save(&order).Error)
			snap.BaseAmount, snap.ResellerAmount, snap.ProfitAmount = amount(80), amount(100), amount(20)
			var children []orderdomain.Order
			var items []any
			for i, profit := range []string{"20.00", "0.00"} {
				child := orderdomain.Order{ParentID: &order.ID, OrderNo: fmt.Sprintf("direct-%d", i), Status: constants.OrderStatusPaid, Currency: "USD", TotalAmount: amount(50)}
				must(db.Create(&child).Error)
				children = append(children, child)
				item := map[string]any{"order_item_id": i + 1, "reseller_total_amount": "50.00", "profit_amount": profit}
				if !test.legacy {
					item["child_order_id"] = child.ID
				}
				items = append(items, item)
			}
			snap.PricingSnapshotJSON = jsonmap.JSON{"items": items}
			must(db.Save(&snap).Error)
			r := resellergormstore.New(db)
			s := resellerapplication.NewAccountingLedgerService(r, 1)
			part := children[test.line]
			record := orderdomain.OrderRefundRecord{ID: 1, OrderID: part.ID, Amount: part.TotalAmount}
			must(db.Transaction(func(tx *gorm.DB) error {
				if err := s.PostOrderProfit(r.BindTx(tx), &order, &payment); err != nil {
					return err
				}
				if err := tx.Model(&part).Update("refunded_amount", record.Amount).Error; err != nil {
					return err
				}
				return s.HandleRefundDeduct(r.BindTx(tx), &order, &record, decimal.Zero)
			}))
			got, err := r.SumPayeeRefunds(order.ID, snap.ResellerID)
			must(err)
			if got.StringFixed(2) != test.want {
				t.Fatalf("deduction = %s, want %s", got, test.want)
			}
		})
	}
}

func TestChildRefundUsesItsOwnTwoSpreads(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	parent := seedResellerAccountingProfile(t, db)
	order, pay, snap := seedPaidResellerOrderSnapshot(t, db, true)
	part := orderdomain.Order{ParentID: &order.ID, OrderNo: "split-50", Status: constants.OrderStatusRefunded, Currency: "USD", TotalAmount: money.FromDecimal(decimal.NewFromInt(50)), RefundedAmount: money.FromDecimal(decimal.NewFromInt(50))}
	must(db.Create(&part).Error)
	snap.ParentResellerID = parent.ID
	snap.ParentUserID = parent.UserID
	snap.ParentBaseAmount = money.FromDecimal(decimal.NewFromInt(80))
	snap.ParentProfitAmount = money.FromDecimal(decimal.NewFromInt(20))
	snap.PricingSnapshotJSON["items"] = []any{
		map[string]any{"child_order_id": part.ID, "reseller_total_amount": "50", "profit_amount": "3", "parent_profit_amount": "12"},
		map[string]any{"child_order_id": part.ID + 1, "reseller_total_amount": "80", "profit_amount": "27", "parent_profit_amount": "8"},
	}
	must(db.Save(&snap).Error)
	r := resellergormstore.New(db)
	s := resellerapplication.NewAccountingLedgerService(r, 1)
	must(db.Transaction(func(tx *gorm.DB) error {
		if err := s.PostOrderProfit(r.BindTx(tx), &order, &pay); err != nil {
			return err
		}
		return s.HandleRefundDeduct(r.BindTx(tx), &order, &orderdomain.OrderRefundRecord{ID: 1, OrderID: part.ID, Amount: part.TotalAmount}, decimal.Zero)
	}))
	for id, want := range map[uint]string{parent.ID: "-12.00", snap.ResellerID: "-3.00"} {
		n, err := r.SumPayeeRefunds(order.ID, id)
		must(err)
		if n.StringFixed(2) != want {
			t.Fatalf("reseller %d: got %s want %s", id, n, want)
		}
	}
	must(db.Model(&userdomain.User{}).Where("id = ?", parent.UserID).Update("email_verified_at", time.Now()).Error)
	var reversal resellerdomain.LedgerEntry
	must(db.Where("reseller_id = ? AND type = ?", parent.ID, resellerdomain.LedgerTypeRefundDeduct).First(&reversal).Error)
	mail, err := r.GetOrderEmail(reversal.ID)
	must(err)
	if mail == nil || mail.RefundAmount != "47.00" || mail.Deduction.String() != "12.00" {
		t.Fatalf("supplier must see this item's own supply amount, not a prorated total: %+v", mail)
	}
}

func TestChainProfitAndRefundRoundOnceAndKeepHistory(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, b := seedResellerAccountingProfile(t, db), seedResellerAccountingProfile(t, db)
	o, p, snap := seedPaidResellerOrderSnapshot(t, db, true)
	r := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(r, 1)
	m := func(n int64) money.Amount { return money.FromDecimal(decimal.NewFromInt(n)) }
	must(db.Model(&snap).Updates(map[string]any{"share_count": 2, "parent_reseller_id": b.ID, "parent_user_id": b.UserID, "parent_base_amount": 85, "parent_profit_amount": 15}).Error)
	must(db.Create(&[]resellerdomain.OrderShare{
		{OrderID: o.ID, ResellerID: b.ID, UserID: b.UserID, DownlineID: snap.ResellerID, Position: 0, CostAmount: m(85), SupplyAmount: m(100), ProfitAmount: m(15), ItemProfits: []string{"15"}},
		{OrderID: o.ID, ResellerID: a.ID, UserID: a.UserID, DownlineID: b.ID, Position: 1, CostAmount: m(75), SupplyAmount: m(85), ProfitAmount: m(10), ItemProfits: []string{"10"}},
	}).Error)
	post := func(tx *gorm.DB) error { return svc.ledger.PostOrderProfit(r.BindTx(tx), &o, &p) }
	must(db.Transaction(post))
	must(db.Transaction(post))
	var entries []resellerdomain.LedgerEntry
	must(db.Order("id").Find(&entries).Error)
	if len(entries) != 3 || entries[0].Amount.String() != "10.00" || entries[1].Amount.String() != "15.00" || entries[2].Amount.String() != "30.00" {
		t.Fatal("not exactly one entry per payee", entries)
	}
	if n, err := svc.ledger.ConfirmDueLedgerEntries(time.Now().Add(48 * time.Hour)); err != nil || n != 0 {
		t.Fatalf("undelivered sale released %d: %v", n, err)
	}
	must(db.Model(&userdomain.User{}).Where("id = ?", a.UserID).Update("email_verified_at", time.Now()).Error)
	must(db.Model(&b).Update("status", "disabled").Error)
	before := decimal.Zero
	for i, amt := range []string{"0.01", "0.01", "64.98", "65.00"} {
		record := orderdomain.OrderRefundRecord{ID: uint(i + 1), OrderID: o.ID, Amount: money.FromDecimal(decimal.RequireFromString(amt))}
		refund := func(tx *gorm.DB) error { return svc.ledger.HandleRefundDeduct(r.BindTx(tx), &o, &record, before) }
		must(db.Transaction(refund))
		must(db.Transaction(refund))
		before = before.Add(record.Amount.Decimal)
		net, err := r.SumLedgerAmountByOrderAndType(o.ID, "refund_deduct")
		must(err)
		if !net.Equal(before.Mul(decimal.NewFromInt(-55)).DivRound(decimal.NewFromInt(130), 2)) {
			t.Fatalf("unexpected accumulated refund %s after %s", net, before)
		}
	}
	var reversal resellerdomain.LedgerEntry
	must(db.Where("reseller_id = ? AND type = ?", a.ID, resellerdomain.LedgerTypeRefundDeduct).Last(&reversal).Error)
	mail, err := r.GetOrderEmail(reversal.ID)
	must(err)
	if mail == nil || mail.RefundAmount != "42.50" || mail.Deduction.String() != "5.00" {
		t.Fatalf("top supplier should see half of its own 85.00 supply: %+v", mail)
	}
	var count int64
	must(db.Model(&resellerdomain.LedgerEntry{}).Where("order_id=? AND status<>?", o.ID, "canceled").Count(&count).Error)
	if count != 0 {
		t.Fatal("remaining open ledger", count)
	}
	rows, total, err := r.ListSupplyOrders(a.ID, b.ID, 1)
	must(err)
	if total != 1 || rows[0].Supply.String() != "85.00" || !rows[0].Net.IsZero() {
		t.Fatal("direct supply record", rows)
	}
	_, total, err = r.ListSupplyOrders(a.ID, snap.ResellerID, 1)
	must(err)
	if total != 0 {
		t.Fatal("indirect order exposed")
	}
}

func TestTeamRefundSplitsCumulativeCents(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	owner := seedResellerAccountingProfile(t, db)
	order, payment, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	snapshot.ParentResellerID, snapshot.ParentUserID = owner.ID, owner.UserID
	cent := decimal.New(1, -2)
	snapshot.ParentBaseAmount = money.FromDecimal(cent.Add(cent))
	snapshot.ParentProfitAmount = money.FromDecimal(cent)
	snapshot.BaseAmount = money.FromDecimal(decimal.New(3, -2))
	snapshot.ProfitAmount = money.FromDecimal(cent)
	snapshot.ResellerAmount = money.FromDecimal(decimal.New(4, -2))
	if err := db.Save(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	r := resellergormstore.New(db)
	svc := resellerapplication.NewAccountingLedgerService(r, 1)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.PostOrderProfit(r.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"-0.01", "-0.01", "-0.02", "-0.02"} {
		record := orderdomain.OrderRefundRecord{ID: uint(i + 1), OrderID: order.ID, Amount: money.FromDecimal(cent)}
		if err := db.Transaction(func(tx *gorm.DB) error {
			return svc.HandleRefundDeduct(r.BindTx(tx), &order, &record, decimal.New(int64(i), -2))
		}); err != nil {
			t.Fatal(err)
		}
		sum, err := r.SumLedgerAmountByOrderAndType(order.ID, resellerdomain.LedgerTypeRefundDeduct)
		if err != nil || sum.StringFixed(2) != want {
			t.Fatalf("refund %d: got %s (%v), want %s", i+1, sum, err, want)
		}
	}
}

func TestTeamEarningsAndWithdrawalHold(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner := seedResellerAccountingProfile(t, db)
	order, payment, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	r := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(r, 1)
	dec := decimal.NewFromInt
	must(db.Model(&snapshot).Updates(map[string]any{"parent_reseller_id": owner.ID, "parent_user_id": owner.UserID, "parent_base_amount": 80, "parent_profit_amount": 20}).Error)
	must(db.Model(&userdomain.User{}).Where("id IN ?", []uint{owner.UserID, snapshot.ResellerUserID}).Update("email_verified_at", time.Now()).Error)
	post := func(tx *gorm.DB) error { return svc.ledger.PostOrderProfit(r.BindTx(tx), &order, &payment) }
	must(db.Transaction(post))
	must(db.Transaction(post))
	var entries []resellerdomain.LedgerEntry
	must(db.Order("id").Find(&entries).Error)
	if len(entries) != 2 || entries[0].Amount.String() != "20.00" || entries[1].Amount.String() != "30.00" || !entries[0].SupplyIncome {
		t.Fatalf("wrong recipients: %+v", entries)
	}
	parentMail, err := r.GetOrderEmail(entries[0].ID)
	must(err)
	childMail, err := r.GetOrderEmail(entries[1].ID)
	must(err)
	if parentMail == nil || childMail == nil || parentMail.Email == childMail.Email || parentMail.BaseAmount.String() != "80.00" || parentMail.ResellerAmount.String() != "100.00" || childMail.BaseAmount.String() != "100.00" || childMail.ResellerAmount.String() != "130.00" {
		t.Fatalf("unsafe email projection: %+v %+v", parentMail, childMail)
	}
	must(db.Model(&order).Update("status", "delivered").Error)
	_, err = svc.ledger.ConfirmDueLedgerEntries(time.Now().Add(48 * time.Hour))
	must(err)
	withdraw := resellerapplication.NewAccountingWithdrawService(r, memorysettings.New())
	policy := resellercontract.WithdrawalPolicy{Minimum: "5", Channels: []string{"test"}, FeeMode: "percent", Fee: "2.5", DailyLimit: 1}
	must(withdraw.SaveWithdrawalPolicy(policy))
	input := resellercontract.WithdrawApplyInput{Amount: dec(4), Currency: "USD", Channel: "test", Account: "fixture"}
	if _, err = withdraw.ApplyUserWithdraw(owner.UserID, input); !errors.Is(err, resellercontract.ErrWithdrawPolicy) {
		t.Fatal("minimum not enforced")
	}
	input.Amount = dec(10)
	input.Channel = "invalid"
	if _, err = withdraw.ApplyUserWithdraw(owner.UserID, input); !errors.Is(err, resellercontract.ErrWithdrawPolicy) {
		t.Fatal("channel not enforced")
	}
	input.Channel = "test"
	req, err := withdraw.ApplyUserWithdraw(owner.UserID, input)
	must(err)
	if req.FeeAmount.String() != "0.25" || !req.FeeFixed {
		t.Fatalf("fee: %+v", req)
	}
	if _, err = withdraw.ApplyUserWithdraw(owner.UserID, input); !errors.Is(err, resellercontract.ErrWithdrawPolicy) {
		t.Fatal("daily limit not enforced")
	}
	if _, err = withdraw.ReviewWithdraw(10, req.ID, "pay", "", money.FromDecimal(decimal.Zero)); !errors.Is(err, resellercontract.ErrWithdrawFeeInvalid) {
		t.Fatal("fee override allowed")
	}
	refund := func(id uint, before int64) {
		record := orderdomain.OrderRefundRecord{ID: id, OrderID: order.ID, Amount: money.FromDecimal(dec(65)), Currency: "USD"}
		must(db.Transaction(func(tx *gorm.DB) error {
			return svc.ledger.HandleRefundDeduct(r.BindTx(tx), &order, &record, dec(before))
		}))
	}
	refund(1, 0)
	refund(1, 0)
	var reversals []resellerdomain.LedgerEntry
	must(db.Where("type = ?", resellerdomain.LedgerTypeRefundDeduct).Order("id").Find(&reversals).Error)
	if len(reversals) != 2 {
		t.Fatalf("expected two refund entries, got %d", len(reversals))
	}
	parentRefund, err := r.GetOrderEmail(reversals[0].ID)
	must(err)
	childRefund, err := r.GetOrderEmail(reversals[1].ID)
	must(err)
	if parentRefund == nil || childRefund == nil || parentRefund.RefundAmount != "50.00" || childRefund.RefundAmount != "65.00" || parentRefund.Deduction.String() != "10.00" || childRefund.Deduction.String() != "15.00" {
		t.Fatalf("wrong refund email projection: %+v %+v", parentRefund, childRefund)
	}
	for id, value := range map[uint]string{owner.ID: "-10.00", snapshot.ResellerID: "-15.00"} {
		sum, err := r.SumPayeeRefunds(order.ID, id)
		must(err)
		if sum.StringFixed(2) != value {
			t.Fatalf("wrong refund %d: %s", id, sum)
		}
	}
	if _, err = withdraw.ReviewWithdraw(10, req.ID, "pay", "", req.FeeAmount); !errors.Is(err, resellercontract.ErrWithdrawHold) {
		t.Fatalf("held payout: %v", err)
	}
	refund(2, 65)
	must(db.Model(&order).Update("refunded_amount", 130).Error)
	_, err = withdraw.ReviewWithdraw(10, req.ID, "reject", "refund", money.FromDecimal(decimal.Zero))
	must(err)
	var uncanceled int64
	must(db.Model(&resellerdomain.LedgerEntry{}).Where("order_id = ? AND status <> ?", order.ID, resellerdomain.LedgerStatusCanceled).Count(&uncanceled).Error)
	if uncanceled != 0 {
		t.Fatal("fully refunded order still has active entries after release", uncanceled)
	}
	for _, id := range []uint{owner.ID, snapshot.ResellerID} {
		available, err := r.SumLedgerAmount(id, "USD", []string{"available", "locked", "pending_confirm"})
		must(err)
		if !available.IsZero() {
			t.Fatal("profit left after full refund", available)
		}
	}
}

func TestResellerAccountingPostOrderProfitIdempotent(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 7)
	err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	})
	if err != nil {
		t.Fatalf("first post failed: %v", err)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	})
	if err != nil {
		t.Fatalf("second post failed: %v", err)
	}
	var rows []resellerdomain.LedgerEntry
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("list ledger failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected one ledger row, got %d", len(rows))
	}
	if rows[0].ResellerID != snapshot.ResellerID || rows[0].Amount.String() != "30.00" || rows[0].Currency != "USD" {
		t.Fatalf("unexpected ledger row: %+v", rows[0])
	}
	if rows[0].Status != resellerdomain.LedgerStatusPendingConfirm {
		t.Fatalf("expected pending_confirm, got %s", rows[0].Status)
	}
	if rows[0].AvailableAt == nil || rows[0].AvailableAt.Before(time.Now().Add(6*24*time.Hour)) {
		t.Fatalf("expected available_at roughly 7 days later, got %v", rows[0].AvailableAt)
	}
}

func TestResellerAccountingSkipsSelfDealingSnapshot(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, _ := seedPaidResellerOrderSnapshot(t, db, false)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 7)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post self-dealing order failed: %v", err)
	}
	var count int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Count(&count).Error; err != nil {
		t.Fatalf("count ledger failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no ledger row for self-dealing, got %d", count)
	}
}

func TestResellerAccountingMissingSnapshotSkipsWithoutRollingBack(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	if err := db.Delete(&snapshot).Error; err != nil {
		t.Fatalf("delete snapshot failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 7)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post order profit with missing snapshot should skip, got %v", err)
	}
	var count int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Count(&count).Error; err != nil {
		t.Fatalf("count ledger failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no ledger row for missing snapshot, got %d", count)
	}
}

func TestResellerAccountingConfirmDueLedgerEntries(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, _ := seedPaidResellerOrderSnapshot(t, db, true)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post order profit failed: %v", err)
	}
	if n, err := svc.ledger.ConfirmDueLedgerEntries(time.Now().Add(time.Second)); err != nil || n != 0 {
		t.Fatalf("undelivered order must remain pending: %d %v", n, err)
	}
	if err := db.Model(&order).Update("status", constants.OrderStatusDelivered).Error; err != nil {
		t.Fatal(err)
	}
	affected, err := svc.ledger.ConfirmDueLedgerEntries(time.Now().Add(time.Second))
	if err != nil {
		t.Fatalf("confirm due failed: %v", err)
	}
	if affected != 1 {
		t.Fatalf("expected affected=1, got %d", affected)
	}
	var row resellerdomain.LedgerEntry
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("load ledger failed: %v", err)
	}
	if row.Status != resellerdomain.LedgerStatusAvailable {
		t.Fatalf("expected available, got %s", row.Status)
	}
}

func TestPaymentSuccessTransactionPostsResellerLedger(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, _ := seedPaidResellerOrderSnapshot(t, db, true)
	order.Status = constants.OrderStatusPendingPayment
	order.PaidAt = nil
	if err := db.Save(&order).Error; err != nil {
		t.Fatalf("reset order failed: %v", err)
	}
	payment.Status = constants.PaymentStatusPending
	payment.PaidAt = nil
	if err := db.Save(&payment).Error; err != nil {
		t.Fatalf("reset payment failed: %v", err)
	}
	repo := resellergormstore.New(db)
	accounting := newResellerAccountingTestHarness(repo, 0)
	orderRepo := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	paymentRepo := paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	productRepo := productgormstore.NewProductStore(db)
	productSKURepo := productgormstore.NewSKUStore(db)
	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:         orderRepo,
		PaymentStore:       paymentRepo,
		ProductRepo:        productRepo,
		ProductSKURepo:     productSKURepo,
		ResellerAccounting: accounting.ledger,
	})
	updated, err := paymentSvc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: payment.ProviderRef,
		Amount:      payment.Amount,
		Currency:    payment.Currency,
	})
	if err != nil {
		t.Fatalf("handle payment callback failed: %v", err)
	}
	if updated == nil || updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("expected successful payment, got %+v", updated)
	}
	if err := db.First(&order, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if order.Status != constants.OrderStatusPaid {
		t.Fatalf("expected paid order, got %s", order.Status)
	}
	var count int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Where("idempotency_key = ?", fmt.Sprintf("order_profit:%d", order.ID)).Count(&count).Error; err != nil {
		t.Fatalf("count reseller ledger failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected reseller ledger created, got %d", count)
	}
}

func TestResellerAccountingRefundDeductUsesSnapshotItems(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post profit failed: %v", err)
	}
	refundRecord := orderdomain.OrderRefundRecord{
		UserID:    order.UserID,
		OrderID:   order.ID,
		Type:      constants.OrderRefundTypeManual,
		Amount:    money.FromDecimal(decimal.NewFromInt(65)),
		Currency:  "USD",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := db.Create(&refundRecord).Error; err != nil {
		t.Fatalf("create refund record failed: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refundRecord, decimal.Zero)
	}); err != nil {
		t.Fatalf("refund deduct failed: %v", err)
	}
	var deduct resellerdomain.LedgerEntry
	if err := db.Where("idempotency_key = ?", fmt.Sprintf("refund_deduct:%d", refundRecord.ID)).First(&deduct).Error; err != nil {
		t.Fatalf("load deduct ledger failed: %v", err)
	}
	if deduct.ResellerID != snapshot.ResellerID || deduct.Type != resellerdomain.LedgerTypeRefundDeduct || deduct.Currency != "USD" {
		t.Fatalf("unexpected deduct row: %+v", deduct)
	}
	if deduct.Amount.String() != "-15.00" {
		t.Fatalf("expected half profit deduction -15.00, got %s", deduct.Amount.String())
	}
	if _, ok := deduct.MetadataJSON["refund_allocation_json"]; !ok {
		t.Fatalf("expected refund_allocation_json metadata, got %+v", deduct.MetadataJSON)
	}
}

func TestResellerAccountingRefundDeductIsIdempotent(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, _ := seedPaidResellerOrderSnapshot(t, db, true)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post profit failed: %v", err)
	}
	refundRecord := orderdomain.OrderRefundRecord{UserID: order.UserID, OrderID: order.ID, Type: constants.OrderRefundTypeManual, Amount: money.FromDecimal(decimal.NewFromInt(65)), Currency: "USD"}
	if err := db.Create(&refundRecord).Error; err != nil {
		t.Fatalf("create refund record failed: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Transaction(func(tx *gorm.DB) error {
			return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refundRecord, decimal.Zero)
		}); err != nil {
			t.Fatalf("refund deduct attempt %d failed: %v", i+1, err)
		}
	}
	var count int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Where("type = ?", resellerdomain.LedgerTypeRefundDeduct).Count(&count).Error; err != nil {
		t.Fatalf("count deduct failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected one refund deduct row, got %d", count)
	}
}

func TestResellerAccountingRefundDeductSkipsIneligibleSnapshot(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, _, _ := seedPaidResellerOrderSnapshot(t, db, false)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	refundRecord := orderdomain.OrderRefundRecord{UserID: order.UserID, OrderID: order.ID, Type: constants.OrderRefundTypeManual, Amount: money.FromDecimal(decimal.NewFromInt(65)), Currency: "USD"}
	if err := db.Create(&refundRecord).Error; err != nil {
		t.Fatalf("create refund record failed: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refundRecord, decimal.Zero)
	}); err != nil {
		t.Fatalf("refund deduct for ineligible snapshot failed: %v", err)
	}
	var count int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Where("type = ?", resellerdomain.LedgerTypeRefundDeduct).Count(&count).Error; err != nil {
		t.Fatalf("count refund deduct failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no refund deduct row for ineligible snapshot, got %d", count)
	}
}

func TestResellerAccountingRefundDeductMissingSnapshotSkipsWithoutRollingBack(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, _, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	if err := db.Delete(&snapshot).Error; err != nil {
		t.Fatalf("delete snapshot failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	refundRecord := orderdomain.OrderRefundRecord{UserID: order.UserID, OrderID: order.ID, Type: constants.OrderRefundTypeManual, Amount: money.FromDecimal(decimal.NewFromInt(65)), Currency: "USD"}
	if err := db.Create(&refundRecord).Error; err != nil {
		t.Fatalf("create refund record failed: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refundRecord, decimal.Zero)
	}); err != nil {
		t.Fatalf("refund deduct with missing snapshot should skip, got %v", err)
	}
	var count int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Where("type = ?", resellerdomain.LedgerTypeRefundDeduct).Count(&count).Error; err != nil {
		t.Fatalf("count refund deduct failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected no refund deduct row for missing snapshot, got %d", count)
	}
}

func TestResellerAccountingApplyWithdrawLocksSameCurrencyLedgers(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now().AddDate(0, 0, -2).Truncate(time.Second)
	rows := []resellerdomain.LedgerEntry{
		{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "USD", IdempotencyKey: "order_profit:w-usd-1", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now},
		{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(15)), Currency: "USD", IdempotencyKey: "order_profit:w-usd-2", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now},
		{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(20)), Currency: "CNY", IdempotencyKey: "order_profit:w-cny-1", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now},
	}
	for i := range rows {
		rows[i].CreatedAt = now
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatalf("seed ledger rows failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{
		Amount:   decimal.NewFromInt(12),
		Currency: "USD",
		Channel:  "usdt",
		Account:  "T-address",
	})
	if err != nil {
		t.Fatalf("apply withdraw failed: %v", err)
	}
	if req.Status != resellerdomain.WithdrawStatusPending || req.Currency != "USD" || req.Amount.String() != "12.00" {
		t.Fatalf("unexpected withdraw request: %+v", req)
	}
	var locked []resellerdomain.LedgerEntry
	if err := db.Where("withdraw_request_id = ?", req.ID).Find(&locked).Error; err != nil {
		t.Fatalf("load locked ledgers failed: %v", err)
	}
	if len(locked) != 2 {
		t.Fatalf("expected split and locked two USD rows, got %+v", locked)
	}
	var remaining resellerdomain.LedgerEntry
	if err := db.Where("currency=? AND status=?", "USD", "available").First(&remaining).Error; err != nil || remaining.Amount.String() != "13.00" || !remaining.CreatedAt.Equal(now) {
		t.Fatalf("split moved or changed the original earning: %+v %v", remaining, err)
	}
	for _, row := range locked {
		if row.Currency != "USD" || row.Status != resellerdomain.LedgerStatusLocked {
			t.Fatalf("unexpected locked row: %+v", row)
		}
	}
	var cnyCount int64
	if err := db.Model(&resellerdomain.LedgerEntry{}).Where("currency = ? AND status = ?", "CNY", resellerdomain.LedgerStatusAvailable).Count(&cnyCount).Error; err != nil {
		t.Fatalf("count CNY available failed: %v", err)
	}
	if cnyCount != 1 {
		t.Fatalf("CNY ledger should remain available, got %d", cnyCount)
	}
}

func TestResellerAccountingRejectWithdrawUnlocksLedgers(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now()
	row := resellerdomain.LedgerEntry{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "USD", IdempotencyKey: "order_profit:reject", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed ledger failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{Amount: decimal.NewFromInt(10), Currency: "USD", Channel: "usdt", Account: "T-address"})
	if err != nil {
		t.Fatalf("apply withdraw failed: %v", err)
	}
	reviewed, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionReject, "bad account", money.FromDecimal(decimal.Zero))
	if err != nil {
		t.Fatalf("reject withdraw failed: %v", err)
	}
	if reviewed.Status != resellerdomain.WithdrawStatusRejected {
		t.Fatalf("expected rejected, got %s", reviewed.Status)
	}
	var unlocked resellerdomain.LedgerEntry
	if err := db.First(&unlocked, row.ID).Error; err != nil {
		t.Fatalf("load ledger failed: %v", err)
	}
	if unlocked.Status != resellerdomain.LedgerStatusAvailable || unlocked.WithdrawRequestID != nil {
		t.Fatalf("expected unlocked available ledger, got %+v", unlocked)
	}
}

func TestResellerAccountingPayWithdrawMarksLedgersWithdrawn(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now()
	row := resellerdomain.LedgerEntry{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "USD", IdempotencyKey: "order_profit:pay", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed ledger failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{Amount: decimal.NewFromInt(10), Currency: "USD", Channel: "usdt", Account: "T-address"})
	if err != nil {
		t.Fatalf("apply withdraw failed: %v", err)
	}
	reviewed, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionPay, "", money.FromDecimal(decimal.Zero))
	if err != nil {
		t.Fatalf("pay withdraw failed: %v", err)
	}
	if reviewed.Status != resellerdomain.WithdrawStatusPaid {
		t.Fatalf("expected paid, got %s", reviewed.Status)
	}
	var withdrawn resellerdomain.LedgerEntry
	if err := db.First(&withdrawn, row.ID).Error; err != nil {
		t.Fatalf("load ledger failed: %v", err)
	}
	if withdrawn.Status != resellerdomain.LedgerStatusWithdrawn || withdrawn.WithdrawRequestID == nil || *withdrawn.WithdrawRequestID != req.ID {
		t.Fatalf("expected withdrawn ledger, got %+v", withdrawn)
	}
	var balance resellerdomain.BalanceAccount
	if err := db.Where("reseller_id = ? AND currency = ?", profile.ID, "USD").First(&balance).Error; err != nil {
		t.Fatalf("load balance failed: %v", err)
	}
	if balance.AvailableAmountCache.String() != "0.00" || balance.LockedAmountCache.String() != "0.00" || balance.NegativeAmountCache.String() != "0.00" || balance.Status != resellerdomain.BalanceStatusNormal {
		t.Fatalf("expected zero normal balance after full paid withdraw, got %+v", balance)
	}
}

func TestResellerAccountingPayWithdrawRecordsManualFee(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now()
	row := resellerdomain.LedgerEntry{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "USD", IdempotencyKey: "order_profit:pay-fee", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed ledger failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{Amount: decimal.NewFromInt(10), Currency: "USD", Channel: "usdt", Account: "T-address"})
	if err != nil {
		t.Fatalf("apply withdraw failed: %v", err)
	}
	if _, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionPay, "", money.FromDecimal(decimal.RequireFromString("1.5"))); err != nil {
		t.Fatalf("pay withdraw with fee failed: %v", err)
	}
	var stored resellerdomain.WithdrawRequest
	if err := db.First(&stored, req.ID).Error; err != nil {
		t.Fatalf("load withdraw failed: %v", err)
	}
	if stored.Status != resellerdomain.WithdrawStatusPaid {
		t.Fatalf("expected paid, got %s", stored.Status)
	}
	if got := stored.FeeAmount.Decimal.StringFixed(2); got != "1.50" {
		t.Fatalf("fee amount must persist, got %s", got)
	}
	// 手续费只记录在提现单上，不改变余额口径：整笔提现已完成，账户归零。
	var balance resellerdomain.BalanceAccount
	if err := db.Where("reseller_id = ? AND currency = ?", profile.ID, "USD").First(&balance).Error; err != nil {
		t.Fatalf("load balance failed: %v", err)
	}
	if balance.AvailableAmountCache.String() != "0.00" || balance.LockedAmountCache.String() != "0.00" {
		t.Fatalf("fee must not change balance caches, got %+v", balance)
	}
}

func TestResellerAccountingPayWithdrawRejectsInvalidFee(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now()
	row := resellerdomain.LedgerEntry{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "USD", IdempotencyKey: "order_profit:pay-fee-invalid", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed ledger failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{Amount: decimal.NewFromInt(10), Currency: "USD", Channel: "usdt", Account: "T-address"})
	if err != nil {
		t.Fatalf("apply withdraw failed: %v", err)
	}
	for _, raw := range []string{"-0.01", "10", "10.01"} {
		if _, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionPay, "", money.FromDecimal(decimal.RequireFromString(raw))); !errors.Is(err, resellercontract.ErrWithdrawFeeInvalid) {
			t.Fatalf("fee %s must be rejected, got %v", raw, err)
		}
	}
	// 未经过 money.FromDecimal 规整的三位小数也必须按分归一化后再比较：
	// 9.999 四舍五入后等于提现金额，不能被当成合法手续费。
	if _, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionPay, "", money.Amount{Decimal: decimal.RequireFromString("9.999")}); !errors.Is(err, resellercontract.ErrWithdrawFeeInvalid) {
		t.Fatalf("unnormalized fee 9.999 must be rejected, got %v", err)
	}
	var stored resellerdomain.WithdrawRequest
	if err := db.First(&stored, req.ID).Error; err != nil {
		t.Fatalf("load withdraw failed: %v", err)
	}
	if stored.Status != resellerdomain.WithdrawStatusPending {
		t.Fatalf("invalid fee must not change status, got %s", stored.Status)
	}
	if _, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionPay, "", money.FromDecimal(decimal.RequireFromString("2"))); err != nil {
		t.Fatalf("valid fee should still be accepted after rejection, got %v", err)
	}
}

func TestResellerAccountingPayPartialWithdrawKeepsRemainingAvailableBalance(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now()
	row := resellerdomain.LedgerEntry{ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit, Amount: money.FromDecimal(decimal.NewFromInt(60)), Currency: "USD", IdempotencyKey: "order_profit:pay-partial", Status: resellerdomain.LedgerStatusAvailable, AvailableAt: &now}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed ledger failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{Amount: decimal.NewFromInt(25), Currency: "USD", Channel: "usdt", Account: "T-address"})
	if err != nil {
		t.Fatalf("apply withdraw failed: %v", err)
	}
	if _, err := svc.withdraw.ReviewWithdraw(99, req.ID, resellercontract.WithdrawActionPay, "", money.FromDecimal(decimal.Zero)); err != nil {
		t.Fatalf("pay withdraw failed: %v", err)
	}
	var balance resellerdomain.BalanceAccount
	if err := db.Where("reseller_id = ? AND currency = ?", profile.ID, "USD").First(&balance).Error; err != nil {
		t.Fatalf("load balance failed: %v", err)
	}
	if balance.AvailableAmountCache.String() != "35.00" || balance.LockedAmountCache.String() != "0.00" || balance.NegativeAmountCache.String() != "0.00" || balance.Status != resellerdomain.BalanceStatusNormal {
		t.Fatalf("expected remaining available balance 35.00 after partial paid withdraw, got %+v", balance)
	}
}

func TestResellerAccountingRefundDeductDefersWhileProfitPending(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, snapshot := seedPaidResellerOrderSnapshot(t, db, true)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 7)

	// 利润先入账，处于 pending_confirm（尚未到账）。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post profit failed: %v", err)
	}

	// 确认窗口内发生退款（退一半 65/130），扣减利润 15。
	refundRecord := orderdomain.OrderRefundRecord{UserID: order.UserID, OrderID: order.ID, Type: constants.OrderRefundTypeManual, Amount: money.FromDecimal(decimal.NewFromInt(65)), Currency: "USD"}
	if err := db.Create(&refundRecord).Error; err != nil {
		t.Fatalf("create refund record failed: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refundRecord, decimal.Zero)
	}); err != nil {
		t.Fatalf("refund deduct failed: %v", err)
	}

	// 扣减流水应与待确认利润对齐：pending_confirm 且带到账时间。
	var deduct resellerdomain.LedgerEntry
	if err := db.Where("idempotency_key = ?", fmt.Sprintf("refund_deduct:%d", refundRecord.ID)).First(&deduct).Error; err != nil {
		t.Fatalf("load deduct ledger failed: %v", err)
	}
	if deduct.Status != resellerdomain.LedgerStatusPendingConfirm {
		t.Fatalf("expected deduct pending_confirm while profit pending, got %s", deduct.Status)
	}
	if deduct.AvailableAt == nil {
		t.Fatalf("expected deduct available_at set when pending, got nil")
	}
	if deduct.Amount.String() != "-15.00" {
		t.Fatalf("expected deduct -15.00, got %s", deduct.Amount.String())
	}

	// 关键回归：未到账利润的退款不得把账户算成负余额 / 冻结。
	var balance resellerdomain.BalanceAccount
	if err := db.Where("reseller_id = ? AND currency = ?", snapshot.ResellerID, "USD").First(&balance).Error; err != nil {
		t.Fatalf("load balance failed: %v", err)
	}
	if balance.AvailableAmountCache.String() != "0.00" || balance.NegativeAmountCache.String() != "0.00" || balance.Status != resellerdomain.BalanceStatusNormal {
		t.Fatalf("expected normal zero balance while profit pending, got %+v", balance)
	}

	// 到期确认后，利润与扣减同步转为可用，净额 30 - 15 = 15。
	if err := db.Model(&order).Updates(map[string]any{"status": constants.OrderStatusPartiallyRefunded, "refunded_amount": 65}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&fulfillmentdomain.Fulfillment{OrderID: order.ID, Status: constants.FulfillmentStatusDelivered, Type: "manual"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ledger.ConfirmDueLedgerEntries(time.Now().Add(8 * 24 * time.Hour)); err != nil {
		t.Fatalf("confirm due failed: %v", err)
	}
	available, err := repo.SumLedgerAmount(snapshot.ResellerID, "USD", []string{resellerdomain.LedgerStatusAvailable})
	if err != nil {
		t.Fatalf("sum available failed: %v", err)
	}
	if available.StringFixed(2) != "15.00" {
		t.Fatalf("expected net available 15.00 after confirm, got %s", available.StringFixed(2))
	}

	// 确认后余额缓存应同步刷新（此前 confirm 仅改状态、不刷新缓存，会长期停留在 0）。
	var confirmed resellerdomain.BalanceAccount
	if err := db.Where("reseller_id = ? AND currency = ?", snapshot.ResellerID, "USD").First(&confirmed).Error; err != nil {
		t.Fatalf("load confirmed balance failed: %v", err)
	}
	if confirmed.AvailableAmountCache.String() != "15.00" || confirmed.NegativeAmountCache.String() != "0.00" || confirmed.Status != resellerdomain.BalanceStatusNormal {
		t.Fatalf("expected refreshed available cache 15.00 after confirm, got %+v", confirmed)
	}
}

// TestResellerAccountingRefundDeductDoesNotOverDeductAcrossPartialRefunds 验证多次部分退款的
// 累计利润扣减恰好等于原始利润、不会超扣（修复前按递减剩余额累计会扣成 42）。
func TestResellerAccountingRefundDeductDoesNotOverDeductAcrossPartialRefunds(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	order, payment, _ := seedPaidResellerOrderSnapshot(t, db, true)
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.PostOrderProfit(svc.store.BindTx(tx), &order, &payment)
	}); err != nil {
		t.Fatalf("post profit failed: %v", err)
	}

	// 第一次部分退款 52/130，扣减利润 30 * 0.4 = 12。
	refund1 := orderdomain.OrderRefundRecord{UserID: order.UserID, OrderID: order.ID, Type: constants.OrderRefundTypeManual, Amount: money.FromDecimal(decimal.NewFromInt(52)), Currency: "USD"}
	if err := db.Create(&refund1).Error; err != nil {
		t.Fatalf("create refund1 failed: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refund1, decimal.Zero)
	}); err != nil {
		t.Fatalf("refund deduct 1 failed: %v", err)
	}

	// 第二次退款 78（剩余全部），refundedBefore=52，订单转为全额退款。
	refund2 := orderdomain.OrderRefundRecord{UserID: order.UserID, OrderID: order.ID, Type: constants.OrderRefundTypeManual, Amount: money.FromDecimal(decimal.NewFromInt(78)), Currency: "USD"}
	if err := db.Create(&refund2).Error; err != nil {
		t.Fatalf("create refund2 failed: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return svc.ledger.HandleRefundDeduct(svc.store.BindTx(tx), &order, &refund2, decimal.NewFromInt(52))
	}); err != nil {
		t.Fatalf("refund deduct 2 failed: %v", err)
	}

	totalDeduct, err := repo.SumLedgerAmountByOrderAndType(order.ID, resellerdomain.LedgerTypeRefundDeduct)
	if err != nil {
		t.Fatalf("sum deduct failed: %v", err)
	}
	if totalDeduct.StringFixed(2) != "-30.00" {
		t.Fatalf("expected cumulative deduct -30.00 (== original profit), got %s", totalDeduct.StringFixed(2))
	}
}

// TestResellerAccountingApplyWithdrawRejectsExceedingNetAvailable 验证提现额以「净可用余额」为准，
// 当 available 含退款扣减负数流水时，不能仅凭正数流水之和超额提现。
func TestResellerAccountingApplyWithdrawRejectsExceedingNetAvailable(t *testing.T) {
	db := openResellerAccountingServiceTestDB(t)
	profile := seedResellerAccountingProfile(t, db)
	now := time.Now()
	if err := db.Create(&resellerdomain.LedgerEntry{
		ResellerID: profile.ID, Type: resellerdomain.LedgerTypeOrderProfit,
		Amount: money.FromDecimal(decimal.NewFromInt(100)), Currency: "USD",
		IdempotencyKey: "test_profit_net", Status: resellerdomain.LedgerStatusAvailable,
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create profit ledger failed: %v", err)
	}
	if err := db.Create(&resellerdomain.LedgerEntry{
		ResellerID: profile.ID, Type: resellerdomain.LedgerTypeRefundDeduct,
		Amount: money.FromDecimal(decimal.NewFromInt(-50)), Currency: "USD",
		IdempotencyKey: "test_refund_net", Status: resellerdomain.LedgerStatusAvailable,
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create refund ledger failed: %v", err)
	}
	repo := resellergormstore.New(db)
	svc := newResellerAccountingTestHarness(repo, 0)

	// 净可用 = 100 - 50 = 50，提现 80 必须被拒绝（旧逻辑仅看正数 100 会放行造成资损）。
	if _, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{
		Amount: decimal.NewFromInt(80), Currency: "USD", Channel: "usdt", Account: "Txxx",
	}); !errors.Is(err, resellercontract.ErrWithdrawInsufficient) {
		t.Fatalf("expected ErrWithdrawInsufficient for over-net withdraw, got %v", err)
	}

	// 提现 50（恰好等于净可用）应成功。
	req, err := svc.withdraw.ApplyWithdraw(profile.ID, resellercontract.WithdrawApplyInput{
		Amount: decimal.NewFromInt(50), Currency: "USD", Channel: "usdt", Account: "Txxx",
	})
	if err != nil {
		t.Fatalf("expected withdraw of net available 50 to succeed, got %v", err)
	}
	if req == nil || req.Amount.Decimal.StringFixed(2) != "50.00" {
		t.Fatalf("unexpected withdraw request: %+v", req)
	}
}
