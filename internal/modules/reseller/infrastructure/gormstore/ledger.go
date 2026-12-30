package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ClaimOrderEmail 通过条件更新抢占一条新流水。失败或进程中断时在租期后重试。
// 通知更新不改流水的业务时间；历史流水和提现拆分的 email_next_at 均为空。
func (r *Store) ClaimOrderEmail(now time.Time) (uint, int, error) {
	var row resellerdomain.LedgerEntry
	result := r.db.Select("id", "email_attempts").
		Where("email_next_at <= ? AND deleted_at IS NULL", now).
		Order("email_next_at, id").Limit(1).Find(&row)
	if result.Error != nil || result.RowsAffected == 0 {
		return 0, 0, result.Error
	}
	attempt := row.EmailAttempts + 1
	var retryAt *time.Time
	if attempt < 5 {
		at := now.Add(time.Minute * 2 << (attempt - 1))
		retryAt = &at
	}
	result = r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("id = ? AND email_attempts = ? AND email_next_at <= ? AND deleted_at IS NULL", row.ID, row.EmailAttempts, now).
		UpdateColumns(map[string]any{"email_attempts": attempt, "email_next_at": retryAt})
	if result.Error != nil || result.RowsAffected == 0 {
		return 0, 0, result.Error
	}
	return row.ID, attempt, nil
}

func (r *Store) GetOrderEmail(id uint) (*resellercontract.OrderEmail, error) {
	var row struct {
		resellercontract.OrderEmail
		Type         string
		SupplyIncome bool
		RetailAmount money.Amount
		Amount       money.Amount
		MetadataJSON jsonmap.JSON `gorm:"type:json"`
	}
	result := r.db.Table("reseller_ledger_entries AS l").
		Select(`l.type,l.amount,l.currency,l.available_at,l.metadata_json,l.supply_income,CASE WHEN o.coins_used > 0 THEN o.total_amount ELSE s.reseller_amount END AS retail_amount,o.order_no,u.email,u.locale,
			CASE WHEN sh.position > 0 THEN COALESCE((SELECT d.domain FROM reseller_domains d WHERE d.reseller_id=sh.downline_id AND d.status='active' AND d.verification_status='verified' AND d.deleted_at IS NULL ORDER BY d.is_primary DESC,d.id LIMIT 1),'-') ELSE s.domain END AS domain,
			CASE WHEN l.supply_income THEN COALESCE(sh.cost_amount,s.parent_base_amount) ELSE s.base_amount END AS base_amount,
			CASE WHEN l.supply_income THEN COALESCE(sh.supply_amount,s.base_amount) ELSE s.reseller_amount END AS reseller_amount,
			CASE WHEN l.supply_income THEN COALESCE(sh.profit_amount,s.parent_profit_amount) ELSE s.profit_amount END AS profit_amount`).
		Joins("JOIN orders o ON o.id = l.order_id AND o.deleted_at IS NULL").
		Joins("JOIN reseller_order_snapshots s ON s.order_id = l.order_id AND s.reseller_id=o.reseller_id AND s.deleted_at IS NULL").
		Joins("LEFT JOIN reseller_order_shares sh ON l.supply_income AND sh.order_id=l.order_id AND sh.reseller_id=l.reseller_id").
		Joins(`JOIN reseller_profiles p ON p.id = l.reseller_id AND p.deleted_at IS NULL AND
			((NOT l.supply_income AND p.id=s.reseller_id AND p.user_id=s.reseller_user_id) OR
			 (l.supply_income AND ((s.share_count=0 AND p.id=s.parent_reseller_id AND p.user_id=s.parent_user_id) OR (s.share_count>0 AND p.user_id=sh.user_id))))`).
		Joins("JOIN users u ON u.id = p.user_id AND u.deleted_at IS NULL").
		Where("l.id = ? AND l.deleted_at IS NULL AND l.email_sent_at IS NULL", id).
		Where("p.status = ? AND u.status = ? AND u.email_verified_at IS NOT NULL", resellerdomain.ProfileStatusActive, constants.UserStatusActive).
		Where("p.order_email_disabled = ? AND (p.order_email_enabled_at IS NULL OR l.created_at >= p.order_email_enabled_at)", false).
		Scan(&row)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	switch row.Type {
	case resellerdomain.LedgerTypeOrderProfit:
		if row.AvailableAt == nil {
			return nil, nil
		}
	case resellerdomain.LedgerTypeRefundDeduct:
		row.RefundAmount, _ = row.MetadataJSON["refund_amount"].(string)
		row.Deduction = money.FromDecimal(row.Amount.Decimal.Abs())
		if row.RefundAmount == "" {
			return nil, nil
		}
		if row.SupplyIncome {
			if own, ok := row.MetadataJSON["supply_refund_amount"].(string); ok && own != "" {
				row.RefundAmount = own
				break
			}
			// 只按退款比例换算收件人自己的供货金额，不能把终端退款额发给上级。
			refund, err := decimal.NewFromString(row.RefundAmount)
			if err != nil || !refund.IsPositive() || refund.GreaterThan(row.RetailAmount.Decimal) || !row.ResellerAmount.IsPositive() {
				return nil, nil
			}
			row.RefundAmount = row.ResellerAmount.Decimal.Mul(refund).DivRound(row.RetailAmount.Decimal, 2).StringFixed(2)
		}
	default:
		return nil, nil
	}
	return &row.OrderEmail, nil
}

func (r *Store) FinishOrderEmail(id uint, attempt int, sentAt *time.Time) error {
	return r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("id = ? AND email_attempts = ?", id, attempt).
		UpdateColumns(map[string]any{"email_next_at": nil, "email_sent_at": sentAt}).Error
}

// CreateLedgerEntryIfNotExists 按幂等键创建分销账务流水。
func (r *Store) CreateLedgerEntryIfNotExists(entry *resellerdomain.LedgerEntry) (bool, error) {
	if entry == nil {
		return false, errors.New("reseller ledger entry is nil")
	}
	key := strings.TrimSpace(entry.IdempotencyKey)
	if key == "" {
		return false, errors.New("reseller ledger idempotency key is empty")
	}
	existing, err := r.GetLedgerEntryByIdempotencyKey(key)
	if err != nil {
		return false, err
	}
	if existing != nil {
		return false, nil
	}
	now := time.Now()
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = now
	}
	entry.UpdatedAt = now
	if err := r.db.Create(entry).Error; err != nil {
		var again resellerdomain.LedgerEntry
		if lookupErr := r.db.Where("idempotency_key = ? AND deleted_at IS NULL", key).First(&again).Error; lookupErr == nil {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// GetLedgerEntryByIdempotencyKey 按幂等键获取分销账务流水。
func (r *Store) GetLedgerEntryByIdempotencyKey(key string) (*resellerdomain.LedgerEntry, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	var row resellerdomain.LedgerEntry
	if err := r.db.Where("idempotency_key = ? AND deleted_at IS NULL", key).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *Store) dueLedger(now time.Time) *gorm.DB {
	return r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("status = ? AND available_at IS NOT NULL AND available_at <= ? AND deleted_at IS NULL", resellerdomain.LedgerStatusPendingConfirm, now).
		Where(`order_id IS NULL OR EXISTS (SELECT 1 FROM orders o WHERE o.id=reseller_ledger_entries.order_id AND o.deleted_at IS NULL AND
		(o.status IN ('delivered','completed') OR (o.status='partially_refunded' AND o.refunded_amount>0 AND
		(EXISTS (SELECT 1 FROM fulfillments f WHERE f.order_id=o.id AND f.status='delivered' AND f.deleted_at IS NULL)
		 OR (EXISTS (SELECT 1 FROM orders c WHERE c.parent_id=o.id AND c.deleted_at IS NULL) AND NOT EXISTS (
		 SELECT 1 FROM orders c WHERE c.parent_id=o.id AND c.deleted_at IS NULL AND c.status NOT IN ('delivered','completed')
		 AND c.refunded_amount<c.total_amount AND NOT EXISTS (SELECT 1 FROM fulfillments f WHERE f.order_id=c.id AND f.status='delivered' AND f.deleted_at IS NULL)))))))`)
}

// MarkDueLedgerEntriesAvailable 将到期确认流水转为可提现。
func (r *Store) MarkDueLedgerEntriesAvailable(now time.Time, scope resellercontract.LedgerScope) (int64, error) {
	res := r.dueLedger(now).
		Where("reseller_id = ? AND currency = ?", scope.ResellerID, scope.Currency).
		Updates(map[string]interface{}{
			"status":     resellerdomain.LedgerStatusAvailable,
			"updated_at": now,
		})
	return res.RowsAffected, res.Error
}

// ListDueLedgerScopes 列出到期待确认流水涉及的分销商与币种组合。
func (r *Store) ListDueLedgerScopes(now time.Time) ([]resellercontract.LedgerScope, error) {
	scopes := make([]resellercontract.LedgerScope, 0)
	err := r.dueLedger(now).
		Group("reseller_id, currency").
		Select("reseller_id, currency").
		Scan(&scopes).Error
	if err != nil {
		return nil, err
	}
	return scopes, nil
}

func (r *Store) commissionEntries(resellerID uint) *gorm.DB {
	return r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("reseller_id = ? AND status <> ? AND deleted_at IS NULL", resellerID, resellerdomain.LedgerStatusCanceled).
		Where("type IN ?", []string{resellerdomain.LedgerTypeOrderProfit, resellerdomain.LedgerTypeRefundDeduct})
}

// CommissionSummary 按当前收款方汇总本店和供货佣金，提现拆分只改变状态。
func (r *Store) CommissionSummary(resellerID uint) ([]resellercontract.CommissionSummary, error) {
	var rows []resellercontract.CommissionSummary
	err := r.commissionEntries(resellerID).
		Select(`currency, SUM(amount) AS net,
			SUM(CASE WHEN supply_income THEN amount ELSE 0 END) AS supply_net,
			SUM(CASE WHEN status = ? THEN amount ELSE 0 END) AS pending,
			SUM(CASE WHEN status = ? THEN amount ELSE 0 END) AS withdrawn`, resellerdomain.LedgerStatusPendingConfirm, resellerdomain.LedgerStatusWithdrawn).
		Group("currency").Order("currency").Scan(&rows).Error
	return rows, err
}

// CommissionPeriodTotals 一次汇总所有日、周及同期区间，每个币种的金额顺序与 periods 一致。
func (r *Store) CommissionPeriodTotals(resellerID uint, periods []resellercontract.CommissionPeriod) (map[string][]money.Amount, error) {
	totals := make(map[string][]money.Amount)
	if len(periods) == 0 {
		return totals, nil
	}
	inPeriod := "created_at >= ? AND created_at < ?"
	if gormutil.DialectName(r.db) == "sqlite" {
		// SQLite 存储带时区的文本，直接比较字符串会把跨时区流水分到错误日期。
		inPeriod = "julianday(created_at) >= julianday(?) AND julianday(created_at) < julianday(?)"
	}
	start, end := periods[0].Start, periods[0].End
	args := make([]any, 0, len(periods)*2)
	for _, period := range periods {
		args = append(args, period.Start, period.End)
		if period.Start.Before(start) {
			start = period.Start
		}
		if period.End.After(end) {
			end = period.End
		}
	}
	columns := strings.Repeat(", SUM(CASE WHEN "+inPeriod+" THEN amount ELSE 0 END)", len(periods))
	rows, err := r.commissionEntries(resellerID).
		Where(inPeriod, start, end).
		Select("currency"+columns, args...).
		Group("currency").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var currency string
		values := make([]money.Amount, len(periods))
		dest := []any{&currency}
		for i := range values {
			dest = append(dest, &values[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		totals[currency] = values
	}
	return totals, rows.Err()
}

// ListLedgerEntries 分页列出分销账务流水。
func (r *Store) ListLedgerEntries(filter resellercontract.LedgerListFilter) ([]resellerdomain.LedgerEntry, int64, error) {
	rows := make([]resellerdomain.LedgerEntry, 0)
	query := r.db.Model(&resellerdomain.LedgerEntry{}).Where("deleted_at IS NULL")
	if filter.ResellerID != 0 {
		query = query.Where("reseller_id = ?", filter.ResellerID)
	}
	if currency := strings.TrimSpace(filter.Currency); currency != "" {
		query = query.Where("currency = ?", currency)
	}
	if typ := strings.TrimSpace(filter.Type); typ != "" {
		query = query.Where("type = ?", typ)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("status = ?", status)
	}
	if filter.OrderID != 0 {
		query = query.Where("order_id = ?", filter.OrderID)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := applyPagination(query.Session(&gorm.Session{}), filter.Page, filter.PageSize).
		Order("id DESC").
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// SumLedgerAmount 汇总指定状态的分销账务金额。
func (r *Store) SumLedgerAmount(resellerID uint, currency string, statuses []string) (decimal.Decimal, error) {
	currency = strings.TrimSpace(currency)
	if resellerID == 0 || currency == "" || len(statuses) == 0 {
		return decimal.Zero, nil
	}
	var total decimal.Decimal
	err := r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("reseller_id = ? AND currency = ? AND status IN ? AND deleted_at IS NULL", resellerID, currency, statuses).
		Select("COALESCE(SUM(amount), 0)").
		Scan(&total).Error
	if err != nil {
		return decimal.Zero, err
	}
	return total.Round(2), nil
}

// CancelOffsetOrderEntries 仅成组取消已完全冲抵的收益和扣减。提现中或已付的流水保留原状，由负数流水追扣。
func (r *Store) CancelOffsetOrderEntries(orderID, resellerID uint, currency string) error {
	var rows []resellerdomain.LedgerEntry
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "type", "status", "amount", "withdraw_request_id").
		Where("order_id = ? AND reseller_id = ? AND currency = ? AND deleted_at IS NULL", orderID, resellerID, currency).
		Where("type IN ?", []string{resellerdomain.LedgerTypeOrderProfit, resellerdomain.LedgerTypeRefundDeduct}).
		Order("id").Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) < 2 {
		return nil
	}
	ids := make([]uint, 0, len(rows))
	net := decimal.Zero
	for _, row := range rows {
		if row.WithdrawRequestID != nil || (row.Status != resellerdomain.LedgerStatusPendingConfirm && row.Status != resellerdomain.LedgerStatusAvailable) {
			return nil
		}
		ids = append(ids, row.ID)
		net = net.Add(row.Amount.Decimal)
	}
	if !net.IsZero() {
		return nil
	}
	return r.db.Model(&resellerdomain.LedgerEntry{}).Where("id IN ?", ids).
		Updates(map[string]any{"status": resellerdomain.LedgerStatusCanceled, "available_at": nil}).Error
}

func (r *Store) ChildRefundTotals(orderID uint) (map[uint]decimal.Decimal, error) {
	var rows []struct {
		ID             uint
		RefundedAmount money.Amount
	}
	err := r.db.Table("orders").Select("id", "refunded_amount").Where("parent_id=? AND refunded_amount>0 AND deleted_at IS NULL", orderID).Scan(&rows).Error
	totals := make(map[uint]decimal.Decimal, len(rows))
	for _, row := range rows {
		totals[row.ID] = row.RefundedAmount.Decimal
	}
	return totals, err
}

func (r *Store) SumPayeeRefunds(orderID, resellerID uint) (decimal.Decimal, error) {
	var total decimal.Decimal
	err := r.db.Model(&resellerdomain.LedgerEntry{}).Where("order_id=? AND reseller_id=? AND type=? AND deleted_at IS NULL", orderID, resellerID, resellerdomain.LedgerTypeRefundDeduct).
		Select("COALESCE(SUM(amount),0)").Scan(&total).Error
	return total.Round(2), err
}

func (r *Store) RefundedOrdersForWithdrawal(withdrawID uint) ([]uint, error) {
	var ids []uint
	err := r.db.Table("reseller_ledger_entries l").
		Joins("JOIN orders o ON o.id = l.order_id AND o.deleted_at IS NULL").
		Where("l.withdraw_request_id = ? AND l.deleted_at IS NULL AND o.refunded_amount >= o.total_amount", withdrawID).
		Distinct().Pluck("l.order_id", &ids).Error
	return ids, err
}

func (r *Store) HoldRefundWithdrawals(orderID, resellerID uint) error {
	locked := r.db.Model(&resellerdomain.LedgerEntry{}).Select("withdraw_request_id").
		Where("order_id=? AND reseller_id=? AND status=? AND deleted_at IS NULL AND withdraw_request_id IS NOT NULL", orderID, resellerID, resellerdomain.LedgerStatusLocked)
	return r.db.Model(&resellerdomain.WithdrawRequest{}).Where("id IN (?) AND reseller_id=? AND status=? AND deleted_at IS NULL", locked, resellerID, resellerdomain.WithdrawStatusPending).Update("refund_hold", true).Error
}

// SumLedgerAmountByOrderAndType 汇总指定订单、指定类型的流水金额（含正负号），用于退款扣减的累计上限保护。
func (r *Store) SumLedgerAmountByOrderAndType(orderID uint, ledgerType string) (decimal.Decimal, error) {
	ledgerType = strings.TrimSpace(ledgerType)
	if orderID == 0 || ledgerType == "" {
		return decimal.Zero, nil
	}
	var total decimal.Decimal
	err := r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("order_id = ? AND type = ? AND deleted_at IS NULL", orderID, ledgerType).
		Select("COALESCE(SUM(amount), 0)").
		Scan(&total).Error
	if err != nil {
		return decimal.Zero, err
	}
	return total.Round(2), nil
}

// SumLedgerAmountGroupedByStatus 一次性按状态分组汇总分销账务金额，避免逐状态多次查询。
func (r *Store) SumLedgerAmountGroupedByStatus(resellerID uint, currency string, statuses []string) (map[string]decimal.Decimal, error) {
	currency = strings.TrimSpace(currency)
	result := make(map[string]decimal.Decimal, len(statuses))
	if resellerID == 0 || currency == "" || len(statuses) == 0 {
		return result, nil
	}
	type sumRow struct {
		Status string
		Total  decimal.Decimal
	}
	var rows []sumRow
	err := r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("reseller_id = ? AND currency = ? AND status IN ? AND deleted_at IS NULL", resellerID, currency, statuses).
		Group("status").
		Select("status, COALESCE(SUM(amount), 0) AS total").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.Status] = row.Total.Round(2)
	}
	return result, nil
}

// ListAvailableLedgerEntriesForUpdate 锁定指定币种可提现正向流水。
func (r *Store) ListAvailableLedgerEntriesForUpdate(resellerID uint, currency string) ([]resellerdomain.LedgerEntry, error) {
	rows := make([]resellerdomain.LedgerEntry, 0)
	currency = strings.TrimSpace(currency)
	if resellerID == 0 || currency == "" {
		return rows, nil
	}
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("reseller_id = ? AND currency = ? AND status = ? AND withdraw_request_id IS NULL AND amount > 0 AND deleted_at IS NULL",
			resellerID,
			currency,
			resellerdomain.LedgerStatusAvailable,
		).
		Order("available_at ASC, id ASC").
		Find(&rows).Error
	return rows, err
}

// UpdateLedgerEntry 更新单条分销账务流水。
func (r *Store) UpdateLedgerEntry(entry *resellerdomain.LedgerEntry) error {
	if entry == nil {
		return errors.New("reseller ledger entry is nil")
	}
	entry.UpdatedAt = time.Now()
	return r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("id = ? AND deleted_at IS NULL", entry.ID).
		Select("*").Omit("EmailNextAt", "EmailAttempts", "EmailSentAt").
		Updates(entry).Error
}

// BatchUpdateLedgerEntries 批量更新分销账务流水。
func (r *Store) BatchUpdateLedgerEntries(ids []uint, updates map[string]interface{}) error {
	if len(ids) == 0 {
		return nil
	}
	if updates == nil {
		updates = map[string]interface{}{}
	}
	updates["updated_at"] = time.Now()
	return r.db.Model(&resellerdomain.LedgerEntry{}).Where("id IN ? AND deleted_at IS NULL", ids).Updates(updates).Error
}

// BatchUpdateLedgerEntriesByWithdrawID 按提现单 ID 批量更新分销账务流水。
func (r *Store) BatchUpdateLedgerEntriesByWithdrawID(withdrawID uint, updates map[string]interface{}) error {
	if withdrawID == 0 {
		return nil
	}
	if updates == nil {
		updates = map[string]interface{}{}
	}
	updates["updated_at"] = time.Now()
	return r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("withdraw_request_id = ? AND deleted_at IS NULL", withdrawID).
		Updates(updates).Error
}
