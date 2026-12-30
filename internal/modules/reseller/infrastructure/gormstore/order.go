package gormstore

import (
	"errors"
	"strings"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/money"
	"gorm.io/gorm"
)

func (r *Store) ListRegistrations(resellerID uint, page, pageSize int, email string) ([]resellercontract.MemberRegistration, int64, error) {
	rows := []resellercontract.MemberRegistration{}
	if resellerID == 0 {
		return rows, 0, nil
	}
	q := r.db.Model(&userdomain.User{}).Where("registered_reseller_id = ? AND deleted_at IS NULL", resellerID)
	if email != "" {
		q = q.Where("email = ?", email)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := applyPagination(q, page, pageSize).Select("email, created_at").Order("created_at DESC, id DESC").Scan(&rows).Error
	return rows, total, err
}

// ListSupplyOrders 只投影上级自己的供货数据，避免暴露下级的客户、零售价与交付内容。
func (r *Store) ListSupplyOrders(parentID, childID uint, page int) ([]resellercontract.SupplyOrder, int64, error) {
	rows := []resellercontract.SupplyOrder{}
	q := r.db.Table("reseller_order_snapshots s").Joins("JOIN orders o ON o.id=s.order_id AND o.deleted_at IS NULL").
		Joins("LEFT JOIN reseller_order_shares sh ON sh.order_id=s.order_id AND sh.reseller_id=? AND sh.downline_id=?", parentID, childID).
		Where("s.deleted_at IS NULL AND o.paid_at IS NOT NULL").
		Where("sh.id IS NOT NULL OR (s.share_count=0 AND s.parent_reseller_id=? AND s.reseller_id=?)", parentID, childID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := applyPagination(q, page, 20).Select(`o.order_no,o.status,s.currency,s.created_at,COALESCE(sh.cost_amount,s.parent_base_amount) AS base,COALESCE(sh.supply_amount,s.base_amount) AS supply,
		CASE WHEN s.profit_eligible THEN COALESCE(sh.profit_amount,s.parent_profit_amount) ELSE 0 END AS profit,
		(SELECT COALESCE(SUM(l.amount),0) FROM reseller_ledger_entries l WHERE l.order_id=s.order_id AND l.reseller_id=COALESCE(sh.reseller_id,s.parent_reseller_id)
		AND l.type IN ('order_profit','refund_deduct') AND l.deleted_at IS NULL) AS net`).Order("s.id DESC").Scan(&rows).Error
	return rows, total, err
}

// CreateOrderSnapshot 创建订单分销快照。
func (r *Store) CreateOrderSnapshot(snapshot *resellerdomain.OrderSnapshot) error {
	if snapshot == nil || snapshot.OrderID == 0 || snapshot.ResellerID == 0 {
		return errors.New("invalid reseller order snapshot")
	}
	profitEligible := snapshot.ProfitEligible
	if err := r.db.Create(snapshot).Error; err != nil {
		return err
	}
	if len(snapshot.Shares) > 0 {
		if err := r.db.Create(&snapshot.Shares).Error; err != nil {
			return err
		}
	}
	if !profitEligible {
		if err := r.db.Model(&resellerdomain.OrderSnapshot{}).
			Where("id = ? AND deleted_at IS NULL", snapshot.ID).
			Update("profit_eligible", false).Error; err != nil {
			return err
		}
		snapshot.ProfitEligible = false
	}
	return nil
}

// GetOrderSnapshotByOrderID 按订单 ID 获取订单分销快照。
func (r *Store) GetOrderSnapshotByOrderID(orderID uint) (*resellerdomain.OrderSnapshot, error) {
	if orderID == 0 {
		return nil, nil
	}
	var snapshot resellerdomain.OrderSnapshot
	if err := r.db.Where("order_id = ? AND deleted_at IS NULL", orderID).First(&snapshot).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if snapshot.ShareCount != 0 {
		if err := r.db.Where("order_id = ?", orderID).Order("position").Find(&snapshot.Shares).Error; err != nil {
			return nil, err
		}
		if len(snapshot.Shares) != snapshot.ShareCount {
			return nil, resellercontract.ErrLedgerInvalidSnapshot
		}
	}
	return &snapshot, nil
}

func applyResellerOrderSnapshotFilter(query *gorm.DB, filter resellercontract.OrderSnapshotListFilter) *gorm.DB {
	query = query.Joins("JOIN orders ON orders.id = reseller_order_snapshots.order_id AND orders.deleted_at IS NULL").
		Where("reseller_order_snapshots.deleted_at IS NULL").
		Where("reseller_order_snapshots.reseller_id = ?", filter.ResellerID).
		Where("orders.parent_id IS NULL").
		Where("orders.reseller_id = reseller_order_snapshots.reseller_id")
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("orders.status = ?", status)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		query = query.Where("orders.order_no LIKE ?", "%"+orderNo+"%")
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		// 与商品展示一致：优先查主单商品，没有时再查本店子单。多行命中也只计一单。
		number, _ := gormutil.BuildLocalizedLikeCondition(query, []string{"orders.order_no"}, nil)
		title, n := gormutil.BuildLocalizedLikeCondition(query, nil, []string{"oi.title_json"})
		query = query.Where(`(`+number+` OR EXISTS (
			SELECT 1 FROM order_items oi WHERE oi.deleted_at IS NULL AND oi.order_id IN (
				SELECT orders.id
				UNION ALL
				SELECT child.id FROM orders child
				WHERE child.parent_id = orders.id AND child.reseller_id = orders.reseller_id AND child.deleted_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM order_items p WHERE p.order_id = orders.id AND p.deleted_at IS NULL)
			) AND (`+title+`)
		))`, gormutil.RepeatLikeArgs("%"+keyword+"%", n+1)...)
	}
	if domain := strings.TrimSpace(filter.Domain); domain != "" {
		query = query.Where("reseller_order_snapshots.domain = ?", domain)
	}
	if currency := strings.TrimSpace(filter.Currency); currency != "" {
		query = query.Where("reseller_order_snapshots.currency = ?", currency)
	}
	if filter.CreatedFrom != nil {
		query = query.Where("orders.created_at >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("orders.created_at <= ?", *filter.CreatedTo)
	}
	if filter.PaidFrom != nil {
		query = query.Where("orders.paid_at >= ?", *filter.PaidFrom)
	}
	if filter.PaidTo != nil {
		query = query.Where("orders.paid_at <= ?", *filter.PaidTo)
	}
	return query
}

// ListOrderSnapshotsByReseller 分页列出分销商订单快照并补齐订单展示数据。
func (r *Store) ListOrderSnapshotsByReseller(filter resellercontract.OrderSnapshotListFilter) ([]resellercontract.OrderSnapshotRow, int64, error) {
	rows := make([]resellerdomain.OrderSnapshot, 0)
	if filter.ResellerID == 0 {
		return []resellercontract.OrderSnapshotRow{}, 0, nil
	}
	query := applyResellerOrderSnapshotFilter(r.db.Model(&resellerdomain.OrderSnapshot{}), filter)
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := applyPagination(query.Session(&gorm.Session{}), filter.Page, filter.PageSize).
		Select("reseller_order_snapshots.*").
		Preload("Order", "deleted_at IS NULL").
		Preload("Order.Items", "deleted_at IS NULL").
		Preload("Order.Children", "deleted_at IS NULL AND reseller_id = ?", filter.ResellerID).
		Preload("Order.Children.Items", "deleted_at IS NULL").
		Order("orders.id DESC").
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out, err := r.buildResellerOrderSnapshotRows(filter.ResellerID, rows)
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// StatsOrderSnapshotsByReseller 汇总分销商订单快照统计。
func (r *Store) StatsOrderSnapshotsByReseller(filter resellercontract.OrderSnapshotListFilter) (resellercontract.OrderStatsRow, error) {
	result := resellercontract.OrderStatsRow{ByStatus: map[string]int64{}, ByCurrency: map[string]int64{}, Amounts: map[string]resellercontract.SalesAmounts{}}
	if filter.ResellerID == 0 {
		return result, nil
	}
	// 先按订单汇总本店流水，避免分次退款、提现拆分或上级供货收益放大订单数及销售额。
	commissions := r.db.Model(&resellerdomain.LedgerEntry{}).
		Select("order_id, currency, ROUND(SUM(amount), 2) AS net").
		Where("reseller_id = ? AND deleted_at IS NULL AND status <> ? AND supply_income = ?", filter.ResellerID, resellerdomain.LedgerStatusCanceled, false).
		Where("type IN ?", []string{resellerdomain.LedgerTypeOrderProfit, resellerdomain.LedgerTypeRefundDeduct}).
		Group("order_id, currency")
	var rows []struct {
		Currency, Status                    string
		Count, PaidOrders, CommissionOrders int64
		NetSales, Refunds, NetCommission    money.Amount
	}
	// 取消单仍可在明细里查到，但不参与统计。已全退的订单保留在分布图，成交和佣金归零。
	paid := "orders.paid_at IS NOT NULL AND orders.status IN ? AND orders.total_amount > orders.refunded_amount"
	statuses := resellerOperationsPaidStatuses()
	err := applyResellerOrderSnapshotFilter(r.db.Model(&resellerdomain.OrderSnapshot{}), filter).
		Where("orders.status <> ?", constants.OrderStatusCanceled).
		Joins(`LEFT JOIN (?) AS ledger ON ledger.order_id = orders.id AND ledger.currency = reseller_order_snapshots.currency
			AND reseller_order_snapshots.profit_eligible AND (orders.status <> ? OR orders.refunded_amount > 0)`, commissions, constants.OrderStatusPartiallyRefunded).
		Select(`orders.status AS status, reseller_order_snapshots.currency AS currency, COUNT(*) AS count,
			SUM(CASE WHEN `+paid+` THEN 1 ELSE 0 END) AS paid_orders,
			SUM(CASE WHEN `+paid+` THEN orders.total_amount - orders.refunded_amount ELSE 0 END) AS net_sales,
			SUM(CASE WHEN orders.paid_at IS NOT NULL THEN orders.refunded_amount ELSE 0 END) AS refunds,
			SUM(CASE WHEN `+paid+` THEN COALESCE(ledger.net, 0) ELSE 0 END) AS net_commission,
			SUM(CASE WHEN `+paid+` AND ledger.net > 0 THEN 1 ELSE 0 END) AS commission_orders`, statuses, statuses, statuses, statuses).
		Group("orders.status, reseller_order_snapshots.currency").
		Scan(&rows).Error
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		result.Total += row.Count
		result.PaidOrders += row.PaidOrders
		result.ByStatus[row.Status] += row.Count
		result.ByCurrency[row.Currency] += row.Count
		a := result.Amounts[row.Currency]
		a.NetSales = money.FromDecimal(a.NetSales.Decimal.Add(row.NetSales.Decimal))
		a.Refunds = money.FromDecimal(a.Refunds.Decimal.Add(row.Refunds.Decimal))
		a.NetCommission = money.FromDecimal(a.NetCommission.Decimal.Add(row.NetCommission.Decimal))
		a.CommissionOrders += row.CommissionOrders
		result.Amounts[row.Currency] = a
	}
	return result, nil
}

// GetOrderSnapshotByResellerOrderNo 按订单号获取分销商自己的订单快照。
func (r *Store) GetOrderSnapshotByResellerOrderNo(resellerID uint, orderNo string) (*resellercontract.OrderSnapshotRow, error) {
	orderNo = strings.TrimSpace(orderNo)
	if resellerID == 0 || orderNo == "" {
		return nil, nil
	}
	var snapshot resellerdomain.OrderSnapshot
	err := r.db.Model(&resellerdomain.OrderSnapshot{}).
		Joins("JOIN orders ON orders.id = reseller_order_snapshots.order_id AND orders.deleted_at IS NULL").
		Select("reseller_order_snapshots.*").
		Where("reseller_order_snapshots.deleted_at IS NULL").
		Where("reseller_order_snapshots.reseller_id = ?", resellerID).
		Where("orders.parent_id IS NULL").
		Where("orders.reseller_id = reseller_order_snapshots.reseller_id").
		Where("orders.order_no = ?", orderNo).
		Preload("Order", "deleted_at IS NULL").
		Preload("Order.Items", "deleted_at IS NULL").
		Preload("Order.Children", "deleted_at IS NULL AND reseller_id = ?", resellerID).
		Preload("Order.Children.Items", "deleted_at IS NULL").
		First(&snapshot).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	rows, err := r.buildResellerOrderSnapshotRows(resellerID, []resellerdomain.OrderSnapshot{snapshot})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (r *Store) buildResellerOrderSnapshotRows(resellerID uint, snapshots []resellerdomain.OrderSnapshot) ([]resellercontract.OrderSnapshotRow, error) {
	orderIDs := make([]uint, 0, len(snapshots))
	buyerUserIDs := make([]uint, 0, len(snapshots))
	buyerSeen := map[uint]struct{}{}
	for i := range snapshots {
		if snapshots[i].OrderID > 0 {
			orderIDs = append(orderIDs, snapshots[i].OrderID)
		}
		buyerUserID := snapshots[i].Order.UserID
		if buyerUserID > 0 {
			if _, ok := buyerSeen[buyerUserID]; !ok {
				buyerSeen[buyerUserID] = struct{}{}
				buyerUserIDs = append(buyerUserIDs, buyerUserID)
			}
		}
	}
	ledgerByOrderID := map[uint][]resellerdomain.LedgerEntry{}
	if len(orderIDs) > 0 {
		var ledgerRows []resellerdomain.LedgerEntry
		if err := r.db.Where("reseller_id = ? AND order_id IN ? AND deleted_at IS NULL", resellerID, orderIDs).
			Order("id DESC").
			Find(&ledgerRows).Error; err != nil {
			return nil, err
		}
		for i := range ledgerRows {
			if ledgerRows[i].OrderID == nil {
				continue
			}
			ledgerByOrderID[*ledgerRows[i].OrderID] = append(ledgerByOrderID[*ledgerRows[i].OrderID], ledgerRows[i])
		}
	}
	buyerEmailByID := map[uint]string{}
	if len(buyerUserIDs) > 0 {
		var users []userdomain.User
		if err := r.db.Select("id", "email").Where("id IN ? AND deleted_at IS NULL", buyerUserIDs).Find(&users).Error; err != nil {
			return nil, err
		}
		for i := range users {
			buyerEmailByID[users[i].ID] = users[i].Email
		}
	}
	out := make([]resellercontract.OrderSnapshotRow, 0, len(snapshots))
	for i := range snapshots {
		items := resellerOrderItemsFromParentOrChildren(snapshots[i].Order)
		out = append(out, resellercontract.OrderSnapshotRow{
			Snapshot:      snapshots[i],
			Order:         snapshots[i].Order,
			Items:         items,
			LedgerEntries: ledgerByOrderID[snapshots[i].OrderID],
			BuyerEmail:    buyerEmailByID[snapshots[i].Order.UserID],
		})
	}
	return out, nil
}

func resellerOrderItemsFromParentOrChildren(order orderdomain.Order) []orderdomain.OrderItem {
	if len(order.Items) > 0 {
		return order.Items
	}
	items := make([]orderdomain.OrderItem, 0)
	for i := range order.Children {
		items = append(items, order.Children[i].Items...)
	}
	return items
}
