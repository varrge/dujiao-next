package refund

import (
	"time"

	orderapp "github.com/dujiao-next/internal/modules/order/application"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
)

// root is the locked parent snapshot from before reserveParentRefund.
// Both refund paths must reverse the reward and return spent coins exactly once.
func (s *Service) refundCoins(tx ordercontract.Transaction, root *orderdomain.Order, record *orderdomain.OrderRefundRecord, now time.Time) error {
	if root.CoinsUsed == 0 && !root.ReferralFirstOrder {
		return nil
	}
	ledger := tx.Referrals(root.ResellerID)
	if ledger == nil || root.ParentID != nil || root.UserID == 0 || root.Currency != "CNY" {
		return ErrOrderStatusInvalid
	}
	total, err := orderapp.CoinCents(root.TotalAmount.Decimal)
	if err != nil {
		return err
	}
	refunded, err := orderapp.CoinCents(root.RefundedAmount.Decimal.Add(record.Amount.Decimal))
	if err != nil {
		return err
	}
	returned, err := ledger.Refund(root.UserID, root.ID, record.ID, total, refunded, root.CoinsUsed, now)
	if err != nil {
		return err
	}
	if returned < root.CoinsRefunded || returned > root.CoinsUsed {
		return ErrOrderUpdateFailed
	}
	record.CoinsRefunded = returned - root.CoinsRefunded
	if record.CoinsRefunded == 0 {
		return nil
	}
	orders := tx.Orders()
	if err := orders.UpdateRefundRecordCoins(record.ID, record.CoinsRefunded); err != nil {
		return err
	}
	// 一笔退款可能吸收其他子单的小数尾差。只在主单记录累计值，退款明细记录本次实际退币。
	return orders.UpdateFields(root.ID, map[string]interface{}{"coins_refunded": returned})
}
