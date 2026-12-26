package application

import (
	"fmt"
	"strings"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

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
	// 快照和分账都挂在父订单上；子订单退款只扣它自己那部分商品的差价。
	rootOrderID, childOrderID := order.ID, uint(0)
	if order.ParentID != nil && *order.ParentID != 0 {
		rootOrderID, childOrderID = *order.ParentID, order.ID
	}
	earnings, snapshot, err := loadOrderEarnings(store, rootOrderID, order.OrderNo)
	if err != nil || snapshot == nil {
		return err
	}
	orderAmount := order.TotalAmount.Decimal.Round(2)
	if amount := snapshot.ResellerAmount.Decimal.Round(2); childOrderID == 0 && amount.GreaterThan(decimal.Zero) {
		orderAmount = amount
	}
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
	refund := refundScope{
		record:         refundRecord,
		rootOrderID:    rootOrderID,
		childOrderID:   childOrderID,
		amount:         refundAmount,
		refundedBefore: refundedBefore,
		orderAmount:    orderAmount,
	}
	for i := range earnings {
		if err := s.deductEarning(store, order, refund, &earnings[i]); err != nil {
			return err
		}
	}
	return nil
}

// refundScope 是一次退款中对所有代理都相同的部分。
type refundScope struct {
	record         *orderdomain.OrderRefundRecord
	rootOrderID    uint
	childOrderID   uint
	amount         decimal.Decimal
	refundedBefore decimal.Decimal
	orderAmount    decimal.Decimal
}

// deduction 计算本次应扣差价；remaining 是该代理在整笔订单里尚未扣回的差价。
func (r refundScope) deduction(earning *orderEarning, remaining decimal.Decimal) decimal.Decimal {
	refundedAfter := r.refundedBefore.Add(r.amount)
	var deduct decimal.Decimal
	if r.childOrderID != 0 {
		// 用累计值相减，多次部分退款后不会因四舍五入多扣或少扣。
		profit := earning.childProfit(r.childOrderID)
		deduct = profit.Mul(refundedAfter).Div(r.orderAmount).Round(2).
			Sub(profit.Mul(r.refundedBefore).Div(r.orderAmount).Round(2))
	} else {
		deduct = earning.profit.Mul(r.amount.Div(r.orderAmount)).Round(2)
		if refundedAfter.GreaterThanOrEqual(r.orderAmount) {
			return remaining
		}
	}
	if deduct.GreaterThan(remaining) {
		return remaining
	}
	return deduct
}

// deductEarning 按退款比例扣回一个代理的差价，累计扣减不超过原差价。
func (s *AccountingLedgerService) deductEarning(
	store resellercontract.AccountingLedgerStore,
	order *orderdomain.Order,
	refund refundScope,
	earning *orderEarning,
) error {
	if !earning.payable() {
		return nil
	}
	currency, err := earningCurrency(earning, refund.record.Currency, order.Currency)
	if err != nil {
		return err
	}
	deductedSoFar, err := store.SumLedgerAmountByOrderAndType(refund.rootOrderID, earning.resellerID, resellerdomain.LedgerTypeRefundDeduct)
	if err != nil {
		return err
	}
	remainingProfit := earning.profit.Sub(deductedSoFar.Abs().Round(2)).Round(2)
	if remainingProfit.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	deduct := refund.deduction(earning, remainingProfit)
	if deduct.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	allocBase := earning.profit
	if refund.childOrderID != 0 {
		allocBase = earning.childProfit(refund.childOrderID)
	}
	allocRatio := deduct.Div(allocBase)
	allocation := refundAllocation{
		RefundRecordID: refund.record.ID,
		OrderID:        order.ID,
		RefundAmount:   refund.amount.StringFixed(2),
		OrderAmount:    refund.orderAmount.StringFixed(2),
		Items:          make([]refundAllocationItem, 0),
	}
	for _, raw := range earning.pricingItems {
		itemMap, ok := raw.(map[string]interface{})
		if !ok || (refund.childOrderID != 0 && uintFromOrderSnapshotValue(itemMap["child_order_id"]) != refund.childOrderID) {
			continue
		}
		itemProfit := decimalFromSnapshotValue(itemMap["profit_amount"])
		itemDeduct := itemProfit.Mul(allocRatio).Round(2)
		if itemDeduct.LessThanOrEqual(decimal.Zero) {
			continue
		}
		allocation.Items = append(allocation.Items, refundAllocationItem{
			OrderItemID:          stringFromSnapshotValue(itemMap["order_item_id"]),
			RefundRatio:          refund.amount.Div(refund.orderAmount).StringFixed(8),
			OriginalProfitAmount: itemProfit.StringFixed(2),
			DeductAmount:         itemDeduct.StringFixed(2),
		})
	}
	now := time.Now()
	orderID := refund.rootOrderID

	deductStatus := resellerdomain.LedgerStatusAvailable
	var deductAvailableAt *time.Time
	profitEntry, err := store.GetLedgerEntryByIdempotencyKey(orderProfitKey(refund.rootOrderID, earning))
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

	metadata := jsonmap.JSON{
		"refund_record_id":       refund.record.ID,
		"refund_type":            refund.record.Type,
		"refund_amount":          refund.amount.StringFixed(2),
		"refunded_before":        refund.refundedBefore.StringFixed(2),
		"refund_allocation_json": allocation,
		"deduct_status":          deductStatus,
	}
	for _, key := range []string{"snapshot_id", "share_id", "downline_id"} {
		if value, ok := earning.metadata[key]; ok {
			metadata[key] = value
		}
	}
	if _, err := store.CreateLedgerEntryIfNotExists(&resellerdomain.LedgerEntry{
		ResellerID:     earning.resellerID,
		OrderID:        &orderID,
		Type:           resellerdomain.LedgerTypeRefundDeduct,
		Amount:         money.FromDecimal(deduct.Neg()),
		Currency:       currency,
		Status:         deductStatus,
		AvailableAt:    deductAvailableAt,
		MetadataJSON:   metadata,
		IdempotencyKey: fmt.Sprintf("refund_deduct:%d%s", refund.record.ID, earning.keySuffix),
		CreatedAt:      now,
		UpdatedAt:      now,
	}); err != nil {
		return err
	}
	return RefreshBalanceAccount(store, earning.resellerID, currency, now)
}
