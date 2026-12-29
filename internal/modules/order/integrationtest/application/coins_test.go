package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	refundapp "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	referralcontract "github.com/dujiao-next/internal/modules/referral/contract"
	referraldomain "github.com/dujiao-next/internal/modules/referral/domain"
	referralgormstore "github.com/dujiao-next/internal/modules/referral/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

type coinFixture struct {
	couponLimitRaceFixture
	orders   *orderapp.OrderService
	payments *paymentapp.PaymentService
	refunds  *refundapp.Service
	coins    *referralgormstore.Store
	input    orderapp.CreateOrderInput
}

func newCoinFixture(t *testing.T) coinFixture {
	t.Helper()
	f := newCouponLimitRaceFixture(t, "coins", 0, 0)
	if err := f.db.AutoMigrate(
		&referraldomain.Policy{}, &referraldomain.Binding{}, &referraldomain.Account{}, &referraldomain.Entry{}, &referraldomain.Reservation{},
		&orderdomain.OrderRefundRecord{}, &paymentdomain.Payment{}, &cardsecretdomain.Secret{},
		&walletdomain.Account{}, &walletdomain.Transaction{},
	); err != nil {
		t.Fatal(err)
	}
	inviter, buyer := f.users[0].ID, f.users[1].ID
	coins := referralgormstore.New(f.db)
	account, err := coins.Account(inviter, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := coins.Bind(buyer, account.Code, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&referraldomain.Account{UserID: buyer, Code: "BUYER", Available: 500}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&walletdomain.Account{UserID: buyer, Balance: money.FromDecimal(decimal.NewFromInt(200))}).Error; err != nil {
		t.Fatal(err)
	}

	const secret = "test-guest-credential-secret-with-32-bytes"
	orders := f.service(f.couponRepo, f.usageRepo)
	orders.SetReferrals(coins)
	orderStore := ordergormstore.New(f.db, secret)
	paymentStore := paymentgormstore.New(f.db, secret)
	walletStore := walletgormstore.New(f.db)
	wallet := walletapp.NewService(walletapp.Options{Repository: walletStore, Transactions: walletStore})
	payments := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore: orderStore, PaymentStore: paymentStore,
		ProductRepo: productgormstore.NewProductStore(f.db), ProductSKURepo: productgormstore.NewSKUStore(f.db),
		WalletService: wallet, WalletRepo: walletStore, Referrals: coins,
	})
	refunds := refundapp.New(orderStore, nil, nil, nil, wallet, paymentStore)
	refunds.SetReferrals(coins)
	input := f.input(buyer)
	input.UseCoins, input.ExpectedCoins, input.ExpectedTotalCents = true, 500, 8500
	return coinFixture{f, orders, payments, refunds, coins, input}
}

func (f coinFixture) checkCoins(t *testing.T, available, locked, pendingReward int64) {
	t.Helper()
	buyer, err := f.coins.Account(f.users[1].ID, false)
	if err != nil || buyer.Available != available || buyer.Locked != locked {
		t.Fatalf("buyer available=%d locked=%d, want %d/%d: %v", buyer.Available, buyer.Locked, available, locked, err)
	}
	inviter, err := f.coins.Account(f.users[0].ID, false)
	if err != nil || inviter.Pending != pendingReward || inviter.Available != 0 {
		t.Fatalf("inviter pending=%d available=%d, want %d/0: %v", inviter.Pending, inviter.Available, pendingReward, err)
	}
}

func TestCoinPreviewPaymentAndCumulativeRefunds(t *testing.T) {
	f := newCoinFixture(t)
	in := f.input
	in.UseCoins = false
	preview, err := f.orders.PreviewOrder(in)
	if err != nil || preview.AvailableCoins != 500 || preview.MaxCoins != 500 || preview.CoinsUsed != 0 || preview.TotalAmount.String() != "90.00" {
		t.Fatalf("preview before redemption = %+v, %v", preview, err)
	}
	preview, err = f.orders.PreviewOrder(f.input)
	if err != nil || preview.CoinsUsed != 500 || preview.TotalAmount.String() != "85.00" || preview.Items[0].CoinsUsed != 500 {
		t.Fatalf("preview with redemption = %+v, %v", preview, err)
	}
	f.checkCoins(t, 500, 0, 0)
	stale := f.input
	stale.ExpectedTotalCents--
	if _, err := f.orders.CreateOrder(stale); !errors.Is(err, referralcontract.ErrCoinsChanged) {
		t.Fatalf("stale price accepted: %v", err)
	}
	order, err := f.orders.CreateOrder(f.input)
	if err != nil {
		t.Fatal(err)
	}
	if order.CoinsUsed != 500 || order.TotalAmount.String() != "85.00" || len(order.Children) != 1 || order.Children[0].CoinsUsed != 500 || order.Children[0].TotalAmount.String() != "85.00" {
		t.Fatalf("inconsistent order amounts: %+v", order)
	}
	f.checkCoins(t, 0, 500, 0)
	if _, err := f.orders.CreateOrder(f.input); !errors.Is(err, referralcontract.ErrCoinsChanged) {
		t.Fatalf("spent the same coins twice: %v", err)
	}
	payment, err := f.payments.CreatePayment(paymentapp.CreatePaymentInput{OrderID: order.ID, UseBalance: true})
	if err != nil || !payment.OrderPaid || payment.WalletPaidAmount.String() != "85.00" {
		t.Fatalf("wallet payment = %+v, %v", payment, err)
	}
	f.checkCoins(t, 0, 0, 425)
	var paid orderdomain.Order
	if err := f.db.First(&paid, order.ID).Error; err != nil || !paid.ReferralFirstOrder {
		t.Fatalf("first order attribution missing: %v", err)
	}
	if _, err := f.orders.UpdateOrderStatus(order.ID, constants.OrderStatusRefunded); !errors.Is(err, orderapp.ErrOrderStatusInvalid) {
		t.Fatalf("refund status without refund record accepted: %v", err)
	}
	_, record, err := f.refunds.AdminManualRefund(refundapp.AdminManualRefundInput{OrderID: order.Children[0].ID, Amount: money.FromDecimal(decimal.New(2833, -2))})
	if err != nil || record.CoinsRefunded != 166 {
		t.Fatalf("child refund = %+v, %v", record, err)
	}
	f.checkCoins(t, 166, 0, 283)
	updated, walletTxn, record, err := f.refunds.AdminRefundToWallet(refundapp.AdminRefundToWalletInput{OrderID: order.ID, Amount: money.FromDecimal(decimal.New(5667, -2))})
	if err != nil || updated.CoinsRefunded != 500 || record.CoinsRefunded != 334 || walletTxn.Amount.String() != "56.67" {
		t.Fatalf("remaining refund = %+v, %v", record, err)
	}
	f.checkCoins(t, 500, 0, 0)
	second, err := f.orders.CreateOrder(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.payments.CreatePayment(paymentapp.CreatePaymentInput{OrderID: second.ID, UseBalance: true}); err != nil {
		t.Fatal(err)
	}
	f.checkCoins(t, 500, 0, 0)
}

func TestCoinOnlinePaymentRetryAndRecovery(t *testing.T) {
	for _, scenario := range []string{"duplicate", "cancel", "expire"} {
		t.Run(scenario, func(t *testing.T) {
			f := newCoinFixture(t)
			order, err := f.orders.CreateOrder(f.input)
			if err != nil {
				t.Fatal(err)
			}
			payment := paymentdomain.Payment{
				OrderID: order.ID, ChannelID: 1, ProviderType: constants.PaymentProviderEpay, ChannelType: "alipay",
				Amount: money.FromDecimal(decimal.NewFromInt(86)), FeeAmount: money.FromDecimal(decimal.NewFromInt(1)),
				Currency: "CNY", Status: constants.PaymentStatusPending,
			}
			if err := f.db.Create(&payment).Error; err != nil {
				t.Fatal(err)
			}
			callback := paymentapp.PaymentCallbackInput{OrderNo: order.OrderNo, PaymentID: payment.ID, ChannelID: 1, Amount: payment.Amount, Currency: "CNY", Status: constants.PaymentStatusSuccess}
			if scenario != "duplicate" {
				if scenario == "cancel" {
					_, err = f.orders.CancelOrder(order.ID, order.UserID)
				} else {
					if err := f.db.Model(order).Update("expires_at", time.Now().Add(-time.Hour)).Error; err != nil {
						t.Fatal(err)
					}
					_, err = f.orders.CancelExpiredOrder(order.ID)
				}
				if err != nil {
					t.Fatal(err)
				}
				f.checkCoins(t, 500, 0, 0)
				confirmation := paymentapp.ManualConfirmPaymentInput{OrderID: order.ID, PaymentID: payment.ID, AdminID: 1}
				other, err := f.orders.CreateOrder(f.input)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.payments.ManualConfirmPayment(confirmation); !errors.Is(err, referralcontract.ErrCoinsChanged) {
					t.Fatalf("reopen must re-reserve spent coins: %v", err)
				}
				if _, err := f.orders.CancelOrder(other.ID, other.UserID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.payments.ManualConfirmPayment(confirmation); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if _, err := f.payments.HandleCallback(callback); err != nil {
					t.Fatal(err)
				}
				f.checkCoins(t, 0, 0, 425)
			}
		})
	}
}

// Synchronize the two quotes before either order starts its write transaction.
type concurrentCoinQuote struct {
	referralcontract.Reader
	ready chan struct{}
	start chan struct{}
}

func (c *concurrentCoinQuote) Quote(userID uint, cents int64) (referralcontract.Quote, error) {
	q, err := c.Reader.Quote(userID, cents)
	c.ready <- struct{}{}
	<-c.start
	return q, err
}

func TestCoinConcurrentReservationsAndFirstPayment(t *testing.T) {
	f := newCoinFixture(t)
	barrier := &concurrentCoinQuote{Reader: f.coins, ready: make(chan struct{}, 2), start: make(chan struct{})}
	f.orders.SetReferrals(barrier)
	type result struct {
		order *orderdomain.Order
		err   error
	}
	created := make(chan result, 2)
	for range 2 {
		go func() {
			o, err := f.orders.CreateOrder(f.input)
			created <- result{o, err}
		}()
	}
	for range 2 {
		select {
		case <-barrier.ready:
		case <-time.After(5 * time.Second):
			close(barrier.start)
			t.Fatal("both quotes must finish")
		}
	}
	close(barrier.start)
	var first *orderdomain.Order
	for range 2 {
		r := <-created
		if r.err == nil && first == nil {
			first = r.order
		} else if !errors.Is(r.err, referralcontract.ErrCoinsChanged) {
			t.Fatalf("expected one reservation conflict, got %v", r.err)
		}
	}
	if first == nil {
		t.Fatal("neither order locked coins")
	}
	f.checkCoins(t, 0, 500, 0)
	var count int64
	if err := f.db.Model(&orderdomain.Order{}).Where("parent_id IS NULL").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("partial order persisted after insufficient coins, count=%d err=%v", count, err)
	}
	in := f.input
	in.UseCoins = false
	second, err := f.orders.CreateOrder(in)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, order := range []*orderdomain.Order{first, second} {
		go func() {
			_, err := f.payments.CreatePayment(paymentapp.CreatePaymentInput{OrderID: order.ID, UseBalance: true})
			results <- err
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var winners []orderdomain.Order
	if err := f.db.Where("parent_id IS NULL AND referral_first_order = ?", true).Find(&winners).Error; err != nil || len(winners) != 1 {
		t.Fatalf("first-payment claims = %d, %v", len(winners), err)
	}
	if winners[0].ID == first.ID {
		f.checkCoins(t, 0, 0, 425)
	} else {
		f.checkCoins(t, 0, 0, 450)
	}
}

func TestCoinLazyExpirationThroughChild(t *testing.T) {
	f := newCoinFixture(t)
	order, err := f.orders.CreateOrder(f.input)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&orderdomain.Order{}).Where("id = ? OR parent_id = ?", order.ID, order.ID).
		Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	child, err := f.orders.GetOrderForAdmin(order.Children[0].ID)
	if err != nil || child.Status != constants.OrderStatusCanceled {
		t.Fatalf("expired child = %+v, err = %v", child, err)
	}
	parent, err := f.orders.CancelExpiredOrder(order.ID)
	if err != nil || parent.Status != constants.OrderStatusCanceled {
		t.Fatalf("expired parent = %+v, err = %v", parent, err)
	}
	f.checkCoins(t, 500, 0, 0)
}

func TestCoinRefundRemainderBelongsToParent(t *testing.T) {
	f := newCoinFixture(t)
	if err := f.db.Model(&f.sku).Update("price_amount", money.FromDecimal(decimal.New(1002, -2))).Error; err != nil {
		t.Fatal(err)
	}
	sku := f.sku
	sku.ID, sku.SKUCode, sku.PriceAmount = 0, "second", money.FromDecimal(decimal.New(998, -2))
	if err := f.db.Create(&sku).Error; err != nil {
		t.Fatal(err)
	}
	in := f.input
	in.CouponCode, in.ExpectedCoins, in.ExpectedTotalCents = "", 400, 1600
	in.Items = append(in.Items, orderapp.CreateOrderItem{ProductID: sku.ProductID, SKUID: sku.ID, Quantity: 1})
	order, err := f.orders.CreateOrder(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(order.Children) != 2 || order.Children[0].CoinsUsed != 200 || order.Children[1].CoinsUsed != 200 {
		t.Fatalf("unexpected allocation: %+v", order.Children)
	}
	if _, err := f.payments.CreatePayment(paymentapp.CreatePaymentInput{OrderID: order.ID, UseBalance: true}); err != nil {
		t.Fatal(err)
	}
	children := order.Children
	if children[0].TotalAmount.Decimal.GreaterThan(children[1].TotalAmount.Decimal) {
		children[0], children[1] = children[1], children[0]
	}
	for i, want := range []int64{199, 201} {
		child, record, err := f.refunds.AdminManualRefund(refundapp.AdminManualRefundInput{
			OrderID: children[i].ID, Amount: children[i].TotalAmount,
		})
		if err != nil || record.CoinsRefunded != want || child.CoinsRefunded != 0 {
			t.Fatalf("refund %d = %+v, err=%v", i, record, err)
		}
	}
	parent, err := f.orders.GetOrderForAdmin(order.ID)
	if err != nil || parent.CoinsRefunded != 400 || parent.CoinsUsed != 400 {
		t.Fatalf("parent refund = %+v, err=%v", parent, err)
	}
	f.checkCoins(t, 500, 0, 0)
}
