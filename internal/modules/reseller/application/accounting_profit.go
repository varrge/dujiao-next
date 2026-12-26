package application

import (
	"fmt"
	"strings"
	"time"

	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

// AccountingLedgerService 分销利润入账、退款扣减与到期确认用例。
type AccountingLedgerService struct {
	store       resellercontract.AccountingLedgerStore
	confirmDays int
}

func NewAccountingLedgerService(store resellercontract.AccountingLedgerStore, confirmDays int) *AccountingLedgerService {
	const maxConfirmDays = 3650
	if confirmDays < 0 {
		confirmDays = 0
	}
	if confirmDays > maxConfirmDays {
		confirmDays = maxConfirmDays
	}
	return &AccountingLedgerService{store: store, confirmDays: confirmDays}
}

// PostOrderProfit 在调用方已开启的事务 store 上写入订单利润流水。
func (s *AccountingLedgerService) PostOrderProfit(store resellercontract.AccountingLedgerStore, order *orderdomain.Order, payment *paymentdomain.Payment) error {
	if s == nil || store == nil || order == nil || order.ID == 0 {
		return nil
	}
	if order.ResellerID == nil || *order.ResellerID == 0 {
		return nil
	}
	earnings, _, err := loadOrderEarnings(store, order.ID, order.OrderNo)
	if err != nil {
		return err
	}
	for i := range earnings {
		if err := s.postEarning(store, order, payment, &earnings[i]); err != nil {
			return err
		}
	}
	return nil
}

// orderEarning 是一个代理在一笔订单里的差价。
// 售卖方（快照）和各级上级（分账记录）共用同一套入账与退款规则。
type orderEarning struct {
	resellerID   uint
	currency     string
	profit       decimal.Decimal
	blockReason  string
	keySuffix    string
	pricingItems []interface{}
	metadata     jsonmap.JSON
}

func (e *orderEarning) payable() bool {
	return e.blockReason == "" && e.profit.GreaterThan(decimal.Zero)
}

// childProfit 汇总某个子订单对应订单行的差价。
func (e *orderEarning) childProfit(childOrderID uint) decimal.Decimal {
	total := decimal.Zero
	for _, raw := range e.pricingItems {
		item, ok := raw.(map[string]interface{})
		if ok && uintFromOrderSnapshotValue(item["child_order_id"]) == childOrderID {
			total = total.Add(decimalFromSnapshotValue(item["profit_amount"]))
		}
	}
	return total.Round(2)
}

// loadOrderEarnings 读取订单的全部差价，由售卖方到最上级；没有快照的订单返回空。
func loadOrderEarnings(store resellercontract.AccountingLedgerStore, orderID uint, orderNo string) ([]orderEarning, *resellerdomain.OrderSnapshot, error) {
	snapshot, err := store.GetOrderSnapshotByOrderID(orderID)
	if err != nil || snapshot == nil {
		if err == nil {
			logger.Warnw("reseller_accounting_missing_snapshot_skip", "order_id", orderID, "order_no", orderNo)
		}
		return nil, nil, err
	}
	shares, err := store.ListOrderSharesByOrderID(orderID)
	if err != nil {
		return nil, nil, err
	}
	seller := orderEarning{
		resellerID:  snapshot.ResellerID,
		currency:    snapshot.Currency,
		profit:      snapshot.ProfitAmount.Decimal.Round(2),
		blockReason: snapshot.ProfitBlockReason,
		metadata: jsonmap.JSON{
			"reseller_domain":     snapshot.Domain,
			"snapshot_id":         snapshot.ID,
			"profit_block_reason": snapshot.ProfitBlockReason,
		},
	}
	if !snapshot.ProfitEligible && seller.blockReason == "" {
		seller.blockReason = "ineligible"
	}
	if items, ok := snapshot.PricingSnapshotJSON["items"].([]interface{}); ok {
		seller.pricingItems = items
	}
	earnings := make([]orderEarning, 0, len(shares)+1)
	earnings = append(earnings, seller)
	for _, share := range shares {
		upline := orderEarning{
			resellerID:  share.ResellerID,
			currency:    share.Currency,
			profit:      share.ProfitAmount.Decimal.Round(2),
			blockReason: share.ProfitBlockReason,
			keySuffix:   fmt.Sprintf(":%d", share.ResellerID),
			metadata:    jsonmap.JSON{"share_id": share.ID, "downline_id": share.DownlineID},
		}
		if items, ok := share.ItemsJSON["items"].([]interface{}); ok {
			upline.pricingItems = items
		}
		earnings = append(earnings, upline)
	}
	return earnings, snapshot, nil
}

func earningCurrency(earning *orderEarning, fallbacks ...string) (string, error) {
	for _, currency := range append([]string{earning.currency}, fallbacks...) {
		if currency = strings.TrimSpace(currency); currency != "" {
			return currency, nil
		}
	}
	return "", resellercontract.ErrLedgerInvalidSnapshot
}

func (s *AccountingLedgerService) postEarning(store resellercontract.AccountingLedgerStore, order *orderdomain.Order, payment *paymentdomain.Payment, earning *orderEarning) error {
	if !earning.payable() {
		return nil
	}
	currency, err := earningCurrency(earning, order.Currency)
	if err != nil {
		return err
	}
	now := time.Now()
	availableAt := now.AddDate(0, 0, s.confirmDays)
	orderID := order.ID
	metadata := jsonmap.JSON{
		"order_no":           order.OrderNo,
		"wallet_paid_amount": order.WalletPaidAmount.String(),
		"online_paid_amount": order.OnlinePaidAmount.String(),
	}
	for key, value := range earning.metadata {
		metadata[key] = value
	}
	if payment != nil {
		metadata["payment_id"] = payment.ID
		metadata["payment_channel_id"] = payment.ChannelID
		metadata["payment_amount"] = payment.Amount.String()
		metadata["payment_status"] = payment.Status
	}
	created, err := store.CreateLedgerEntryIfNotExists(&resellerdomain.LedgerEntry{
		ResellerID:     earning.resellerID,
		OrderID:        &orderID,
		Type:           resellerdomain.LedgerTypeOrderProfit,
		Amount:         money.FromDecimal(earning.profit),
		Currency:       currency,
		IdempotencyKey: orderProfitKey(order.ID, earning),
		MetadataJSON:   metadata,
		Status:         resellerdomain.LedgerStatusPendingConfirm,
		AvailableAt:    &availableAt,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil || !created {
		return err
	}
	return RefreshBalanceAccount(store, earning.resellerID, currency, now)
}

func orderProfitKey(orderID uint, earning *orderEarning) string {
	return fmt.Sprintf("order_profit:%d%s", orderID, earning.keySuffix)
}

// PostOrderProfitForOrder 在订单状态流转事务中入账分销利润。
// 订单用例不需要感知尚未迁移的支付持久化实体。
func (s *AccountingLedgerService) PostOrderProfitForOrder(store resellercontract.AccountingLedgerStore, order *orderdomain.Order) error {
	return s.PostOrderProfit(store, order, nil)
}

// ConfirmDueLedgerEntries 将到期待确认流水转为可用并刷新余额缓存。
func (s *AccountingLedgerService) ConfirmDueLedgerEntries(now time.Time) (int64, error) {
	if s == nil || s.store == nil {
		return 0, nil
	}
	var affected int64
	err := s.store.WithinLedgerTransaction(func(store resellercontract.AccountingLedgerStore) error {
		scopes, err := store.ListDueLedgerScopes(now)
		if err != nil {
			return err
		}
		marked, err := store.MarkDueLedgerEntriesAvailable(now)
		if err != nil {
			return err
		}
		affected = marked
		for _, scope := range scopes {
			if err := RefreshBalanceAccount(store, scope.ResellerID, scope.Currency, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}
