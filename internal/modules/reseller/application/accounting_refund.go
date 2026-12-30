package application

import (
	"fmt"
	"strings"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type refundAllocationItem struct {
	OrderItemID          string `json:"order_item_id"`
	RefundRatio          string `json:"refund_ratio"`
	OriginalProfitAmount string `json:"original_profit_amount"`
	DeductAmount         string `json:"deduct_amount"`
}

type refundAllocation struct {
	RefundRecordID uint                   `json:"refund_record_id"`
	OrderID        uint                   `json:"order_id"`
	RefundAmount   string                 `json:"refund_amount"`
	OrderAmount    string                 `json:"order_amount"`
	Items          []refundAllocationItem `json:"items"`
}

func decimalFromSnapshotValue(v interface{}) decimal.Decimal {
	switch val := v.(type) {
	case string:
		d, err := decimal.NewFromString(strings.TrimSpace(val))
		if err == nil {
			return d.Round(2)
		}
	case float64:
		return decimal.NewFromFloat(val).Round(2)
	case int:
		return decimal.NewFromInt(int64(val)).Round(2)
	case int64:
		return decimal.NewFromInt(val).Round(2)
	case decimal.Decimal:
		return val.Round(2)
	}
	return decimal.Zero
}

func stringFromSnapshotValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		return decimal.NewFromFloat(val).StringFixed(0)
	case int:
		return fmt.Sprintf("%d", val)
	case int64:
		return fmt.Sprintf("%d", val)
	}
	return ""
}

// HandleRefundDeduct 在调用方已开启的事务 store 上写入退款利润扣减流水。
func (s *AccountingLedgerService) HandleRefundDeduct(
	store resellercontract.AccountingLedgerStore,
	order *orderdomain.Order,
	refundRecord *orderdomain.OrderRefundRecord,
	refundedBefore decimal.Decimal,
) error {
	if s == nil || store == nil || order == nil || refundRecord == nil || refundRecord.ID == 0 {
		return nil
	}
	if order.ResellerID == nil || *order.ResellerID == 0 {
		return nil
	}
	refundAmount := refundRecord.Amount.Decimal.Round(2)
	if refundAmount.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	snapshot, err := store.GetOrderSnapshotByOrderID(order.ID)
	if err != nil {
		return err
	}
	if snapshot == nil {
		logger.Warnw("reseller_refund_missing_snapshot_skip", "order_id", order.ID, "order_no", order.OrderNo, "refund_record_id", refundRecord.ID)
		return nil
	}
	if !snapshot.ProfitEligible {
		return nil
	}
	var childRefunds map[uint]decimal.Decimal
	// 只有未记录子订单 ID 的旧快照才无法归属明细。直属店也按实际退款行冲抵。
	items, _ := snapshot.PricingSnapshotJSON["items"].([]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if uintFromOrderSnapshotValue(item["child_order_id"]) == 0 {
			continue
		}
		childRefunds, err = store.ChildRefundTotals(order.ID)
		if err != nil {
			return err
		}
		if refundRecord.OrderID != 0 && refundRecord.OrderID != order.ID && !childRefunds[refundRecord.OrderID].IsPositive() {
			return resellercontract.ErrLedgerInvalidSnapshot
		}
		break
	}
	total := snapshot.ResellerAmount.Decimal
	// 硬币由平台补贴：价差按原价结算，但退款比例以买家的现金实付为分母。
	if order.CoinsUsed > 0 || !total.IsPositive() {
		total = order.TotalAmount.Decimal
	}
	targets, err := refundTargets(snapshot, childRefunds, total, refundedBefore.Add(refundAmount))
	if err != nil {
		return err
	}
	index := 0
	return forEachPayee(snapshot, func(payee *resellerdomain.OrderSnapshot, suffix string) error {
		if index >= len(targets) {
			return resellercontract.ErrLedgerInvalidSnapshot
		}
		target := targets[index]
		index++
		return s.deductPayeeRefund(store, order, refundRecord, refundedBefore, payee, suffix, childRefunds, target, total)
	})
}

// 对累计应扣总额只取整一次，按上级到销售方的固定顺序分配，余数留给后续收款人。
// 每一步分出的金额和剩余金额都随累计退款单调不减，且总额守恒。
func splitReversal(profits []decimal.Decimal, sale, refunded decimal.Decimal) []decimal.Decimal {
	parts := make([]decimal.Decimal, len(profits))
	total := decimal.Sum(decimal.Zero, profits...)
	target := total.Mul(refunded).DivRound(sale, 2)
	for i, profit := range profits {
		if total.IsZero() {
			break
		}
		parts[i] = target.Mul(profit).DivRound(total, 2)
		target = target.Sub(parts[i])
		total = total.Sub(profit)
	}
	return parts
}

// 旧两级快照沿用原字段；多级按每件商品当时的价差计算，不读取今天的上级关系。
func refundProfits(s *resellerdomain.OrderSnapshot, item map[string]any, idx int) ([]decimal.Decimal, error) {
	values := make([]decimal.Decimal, 0, len(s.Shares)+2)
	if len(s.Shares) > 0 {
		for i := len(s.Shares) - 1; i >= 0; i-- {
			share := s.Shares[i]
			v := share.ProfitAmount.Decimal
			if item != nil {
				if idx >= len(share.ItemProfits) {
					return nil, resellercontract.ErrLedgerInvalidSnapshot
				}
				n, err := decimal.NewFromString(share.ItemProfits[idx])
				if err != nil || n.IsNegative() {
					return nil, resellercontract.ErrLedgerInvalidSnapshot
				}
				v = n
			}
			values = append(values, v)
		}
	} else if s.ParentResellerID != 0 {
		v := s.ParentProfitAmount.Decimal
		if item != nil {
			v = decimalFromSnapshotValue(item["parent_profit_amount"])
		}
		values = append(values, v)
	}
	v := s.ProfitAmount.Decimal
	if item != nil {
		v = decimalFromSnapshotValue(item["profit_amount"])
	}
	return append(values, v), nil
}

func refundTargets(s *resellerdomain.OrderSnapshot, children map[uint]decimal.Decimal, total, refunded decimal.Decimal) ([]decimal.Decimal, error) {
	profits, err := refundProfits(s, nil, 0)
	if err != nil || !total.IsPositive() {
		return nil, resellercontract.ErrLedgerInvalidSnapshot
	}
	if refunded.GreaterThanOrEqual(total) {
		return profits, nil
	}
	if len(children) == 0 {
		return splitReversal(profits, total, refunded), nil
	}
	items, _ := s.PricingSnapshotJSON["items"].([]interface{})
	targets := make([]decimal.Decimal, len(profits))
	allocated := decimal.Zero
	seen := map[uint]bool{}
	for i, raw := range items {
		item, _ := raw.(map[string]any)
		id := uintFromOrderSnapshotValue(item["child_order_id"])
		amount, ok := children[id]
		if !ok {
			continue
		}
		sale := decimalFromSnapshotValue(item["reseller_total_amount"]).Sub(decimalFromSnapshotValue(item["platform_discount"]))
		if seen[id] || !sale.IsPositive() || amount.GreaterThan(sale) {
			return nil, resellercontract.ErrLedgerInvalidSnapshot
		}
		seen[id] = true
		line, err := refundProfits(s, item, i)
		if err != nil {
			return nil, err
		}
		for j, v := range splitReversal(line, sale, amount) {
			targets[j] = targets[j].Add(v)
			profits[j] = profits[j].Sub(v)
			if profits[j].IsNegative() {
				return nil, resellercontract.ErrLedgerInvalidSnapshot
			}
		}
		allocated = allocated.Add(amount)
	}
	if len(seen) != len(children) || allocated.GreaterThan(refunded) {
		return nil, resellercontract.ErrLedgerInvalidSnapshot
	}
	for j, v := range splitReversal(profits, total.Sub(allocated), refunded.Sub(allocated)) {
		targets[j] = targets[j].Add(v)
	}
	return targets, nil
}

func (s *AccountingLedgerService) deductPayeeRefund(store resellercontract.AccountingLedgerStore, order *orderdomain.Order, refundRecord *orderdomain.OrderRefundRecord, refundedBefore decimal.Decimal, snapshot *resellerdomain.OrderSnapshot, suffix string, childRefunds map[uint]decimal.Decimal, target, orderAmount decimal.Decimal) error {
	refundAmount := refundRecord.Amount.Decimal.Round(2)
	profit := snapshot.ProfitAmount.Decimal.Round(2)
	if profit.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	orderAmount = orderAmount.Round(2)
	if orderAmount.LessThanOrEqual(decimal.Zero) {
		return resellercontract.ErrLedgerInvalidSnapshot
	}
	refundedBefore = refundedBefore.Round(2)
	remainingBefore := orderAmount.Sub(refundedBefore).Round(2)
	if remainingBefore.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	if refundAmount.GreaterThan(remainingBefore) {
		refundAmount = remainingBefore
	}
	key := fmt.Sprintf("refund_deduct:%d", refundRecord.ID) + suffix
	existing, err := store.GetLedgerEntryByIdempotencyKey(key)
	if err != nil || existing != nil {
		return err
	}
	currency := strings.TrimSpace(snapshot.Currency)
	if currency == "" {
		currency = strings.TrimSpace(refundRecord.Currency)
	}
	if currency == "" {
		currency = strings.TrimSpace(order.Currency)
	}
	if currency == "" {
		return resellercontract.ErrLedgerInvalidSnapshot
	}
	// 确认任务、提现与退款串行读取同一账户的流水状态。
	if _, err := store.GetOrCreateBalanceAccountForUpdate(snapshot.ResellerID, currency); err != nil {
		return err
	}
	deductedSoFar, err := store.SumPayeeRefunds(order.ID, snapshot.ResellerID)
	if err != nil {
		return err
	}
	remainingProfit := profit.Sub(deductedSoFar.Abs().Round(2)).Round(2)
	fullyRefunded := refundedBefore.Add(refundAmount).GreaterThanOrEqual(orderAmount)
	if remainingProfit.LessThanOrEqual(decimal.Zero) {
		// 分次退款时，按分取整可能在最后一笔之前已扣完收益。
		if fullyRefunded {
			return settleRefund(store, snapshot, order.ID, currency, true, time.Now())
		}
		return nil
	}
	ratio := refundAmount.Div(orderAmount)
	deduct := target.Sub(deductedSoFar.Abs())
	if fullyRefunded || deduct.GreaterThan(remainingProfit) {
		deduct = remainingProfit
	}
	if deduct.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	allocRatio := deduct.Div(profit)
	allocation := refundAllocation{
		RefundRecordID: refundRecord.ID,
		OrderID:        order.ID,
		RefundAmount:   refundAmount.StringFixed(2),
		OrderAmount:    orderAmount.StringFixed(2),
		Items:          make([]refundAllocationItem, 0),
	}
	var supplyRefund string
	if rawItems, ok := snapshot.PricingSnapshotJSON["items"].([]interface{}); ok {
		for itemIndex, raw := range rawItems {
			itemMap, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			if len(childRefunds) > 0 && refundRecord.OrderID != order.ID && uintFromOrderSnapshotValue(itemMap["child_order_id"]) != refundRecord.OrderID {
				continue
			}
			itemProfit := decimalFromSnapshotValue(itemMap["profit_amount"])
			if suffix != "" {
				// 子单的供货金额等于该行成交额扣除销售方和本级以下各级的价差。
				sale := decimalFromSnapshotValue(itemMap["reseller_total_amount"])
				supply := sale.Sub(itemProfit)
				sale = sale.Sub(decimalFromSnapshotValue(itemMap["platform_discount"]))
				itemProfit = decimalFromSnapshotValue(itemMap["parent_profit_amount"])
				for _, share := range snapshot.Shares {
					if share.ResellerID == snapshot.ResellerID {
						itemProfit = decimalFromSnapshotValue(share.ItemProfits[itemIndex])
						break
					}
					supply = supply.Sub(decimalFromSnapshotValue(share.ItemProfits[itemIndex]))
				}
				if len(childRefunds) > 0 && refundRecord.OrderID != order.ID && sale.IsPositive() && supply.IsPositive() {
					after := childRefunds[refundRecord.OrderID]
					before := after.Sub(refundAmount)
					if !before.IsNegative() {
						supplyRefund = supply.Mul(after).DivRound(sale, 2).Sub(supply.Mul(before).DivRound(sale, 2)).StringFixed(2)
					}
				}
			}
			itemDeduct := itemProfit.Mul(allocRatio).Round(2)
			if len(childRefunds) > 0 && refundRecord.OrderID != order.ID {
				itemDeduct = deduct
			}
			if itemDeduct.LessThanOrEqual(decimal.Zero) {
				continue
			}
			allocation.Items = append(allocation.Items, refundAllocationItem{
				OrderItemID:          stringFromSnapshotValue(itemMap["order_item_id"]),
				RefundRatio:          ratio.StringFixed(8),
				OriginalProfitAmount: itemProfit.StringFixed(2),
				DeductAmount:         itemDeduct.StringFixed(2),
			})
		}
	}
	now := time.Now()
	orderID := order.ID

	deductStatus := resellerdomain.LedgerStatusAvailable
	var deductAvailableAt *time.Time
	profitEntry, err := store.GetLedgerEntryByIdempotencyKey(fmt.Sprintf("order_profit:%d", order.ID) + suffix)
	if err != nil {
		return err
	}
	if profitEntry != nil && profitEntry.Status == resellerdomain.LedgerStatusPendingConfirm {
		deductStatus = resellerdomain.LedgerStatusPendingConfirm
		if profitEntry.AvailableAt != nil {
			deductAvailableAt = profitEntry.AvailableAt
		} else {
			at := now.AddDate(0, 0, s.confirmDays)
			deductAvailableAt = &at
		}
	}

	entry := &resellerdomain.LedgerEntry{
		ResellerID:  snapshot.ResellerID,
		OrderID:     &orderID,
		Type:        resellerdomain.LedgerTypeRefundDeduct,
		Amount:      money.FromDecimal(deduct.Neg()),
		Currency:    currency,
		Status:      deductStatus,
		AvailableAt: deductAvailableAt,
		EmailNextAt: &now,
		MetadataJSON: jsonmap.JSON{
			"refund_record_id":       refundRecord.ID,
			"refund_type":            refundRecord.Type,
			"refund_amount":          refundAmount.StringFixed(2),
			"refunded_before":        refundedBefore.Round(2).StringFixed(2),
			"refund_allocation_json": allocation,
			"snapshot_id":            snapshot.ID,
			"deduct_status":          deductStatus,
		},
		IdempotencyKey: key,
		SupplyIncome:   suffix != "",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if supplyRefund != "" {
		entry.MetadataJSON["supply_refund_amount"] = supplyRefund
	}
	_, err = store.CreateLedgerEntryIfNotExists(entry)
	if err != nil {
		return err
	}
	if err := store.HoldRefundWithdrawals(order.ID, snapshot.ResellerID); err != nil {
		return err
	}
	return settleRefund(store, snapshot, order.ID, entry.Currency, fullyRefunded, now)
}

func settleRefund(store resellercontract.AccountingLedgerStore, snapshot *resellerdomain.OrderSnapshot, orderID uint, currency string, full bool, now time.Time) error {
	if full {
		if err := store.CancelOffsetOrderEntries(orderID, snapshot.ResellerID, currency); err != nil {
			return err
		}
	}
	return RefreshBalanceAccount(store, snapshot.ResellerID, currency, now)
}
