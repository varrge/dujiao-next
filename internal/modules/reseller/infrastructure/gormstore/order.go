package gormstore

import (
	"errors"
	"strings"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// CreateOrderSnapshot 创建订单分销快照。
func (r *Store) CreateOrderSnapshot(snapshot *resellerdomain.OrderSnapshot) error {
	if snapshot == nil || snapshot.OrderID == 0 || snapshot.ResellerID == 0 {
		return errors.New("invalid reseller order snapshot")
	}
	profitEligible := snapshot.ProfitEligible
	if err := r.db.Create(snapshot).Error; err != nil {
		return err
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

// CreateOrderShares 写入订单在各级上级产生的供货收益。
func (r *Store) CreateOrderShares(shares []resellerdomain.OrderShare) error {
	if len(shares) == 0 {
		return nil
	}
	return r.db.Create(&shares).Error
}

// ListOrderSharesByOrderID 返回订单的各级上级收益。
// 代理 ID 总是大于其上级 ID，按 ID 倒序即由近到远，也让多行余额加锁顺序保持一致。
func (r *Store) ListOrderSharesByOrderID(orderID uint) ([]resellerdomain.OrderShare, error) {
	rows := make([]resellerdomain.OrderShare, 0)
	if orderID == 0 {
		return rows, nil
	}
	err := r.db.Where("order_id = ?", orderID).Order("reseller_id DESC").Find(&rows).Error
	return rows, err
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
		Preload("Order.Children", "deleted_at IS NULL").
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
	result := resellercontract.OrderStatsRow{ByStatus: map[string]int64{}, ByCurrency: map[string]int64{}}
	if filter.ResellerID == 0 {
		return result, nil
	}
	query := applyResellerOrderSnapshotFilter(r.db.Model(&resellerdomain.OrderSnapshot{}), filter)
	type statusRow struct {
		Status string
		Count  int64
	}
	var statuses []statusRow
	if err := query.Session(&gorm.Session{}).
		Select("orders.status AS status, COUNT(1) AS count").
		Group("orders.status").
		Scan(&statuses).Error; err != nil {
		return result, err
	}
	for _, row := range statuses {
		result.ByStatus[row.Status] = row.Count
		result.Total += row.Count
	}
	type currencyRow struct {
		Currency string
		Count    int64
	}
	var currencies []currencyRow
	if err := query.Session(&gorm.Session{}).
		Select("reseller_order_snapshots.currency AS currency, COUNT(1) AS count").
		Group("reseller_order_snapshots.currency").
		Scan(&currencies).Error; err != nil {
		return result, err
	}
	for _, row := range currencies {
		result.ByCurrency[row.Currency] = row.Count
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
		Preload("Order.Children", "deleted_at IS NULL").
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
	ledgerByOrderID, err := r.ledgerEntriesByOrderID(resellerID, orderIDs)
	if err != nil {
		return nil, err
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

func (r *Store) ledgerEntriesByOrderID(resellerID uint, orderIDs []uint) (map[uint][]resellerdomain.LedgerEntry, error) {
	result := make(map[uint][]resellerdomain.LedgerEntry, len(orderIDs))
	if len(orderIDs) == 0 {
		return result, nil
	}
	var rows []resellerdomain.LedgerEntry
	if err := r.db.Where("reseller_id = ? AND order_id IN ? AND deleted_at IS NULL", resellerID, orderIDs).
		Order("id DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].OrderID == nil {
			continue
		}
		result[*rows[i].OrderID] = append(result[*rows[i].OrderID], rows[i])
	}
	return result, nil
}

// ListDownlineOrders 分页列出由直属下级带来的订单，数据口径是当前代理自己的供货收益。
func (r *Store) ListDownlineOrders(filter resellercontract.DownlineOrderFilter) ([]resellercontract.DownlineOrderRow, int64, error) {
	if filter.ResellerID == 0 {
		return []resellercontract.DownlineOrderRow{}, 0, nil
	}
	query := r.db.Model(&resellerdomain.OrderShare{}).
		Joins("JOIN orders ON orders.id = reseller_order_shares.order_id AND orders.deleted_at IS NULL").
		Where("reseller_order_shares.reseller_id = ?", filter.ResellerID)
	if filter.DownlineID > 0 {
		query = query.Where("reseller_order_shares.downline_id = ?", filter.DownlineID)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("orders.status = ?", status)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		query = query.Where("orders.order_no LIKE ?", "%"+orderNo+"%")
	}
	if filter.CreatedFrom != nil {
		query = query.Where("orders.created_at >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("orders.created_at <= ?", *filter.CreatedTo)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	shares := make([]resellerdomain.OrderShare, 0)
	if err := applyPagination(query.Session(&gorm.Session{}), filter.Page, filter.PageSize).
		Select("reseller_order_shares.*").
		Order("reseller_order_shares.order_id DESC").
		Find(&shares).Error; err != nil {
		return nil, 0, err
	}
	orderIDs := make([]uint, 0, len(shares))
	for _, share := range shares {
		orderIDs = append(orderIDs, share.OrderID)
	}
	orders := make([]orderdomain.Order, 0, len(orderIDs))
	if len(orderIDs) > 0 {
		if err := r.db.Where("id IN ? AND deleted_at IS NULL", orderIDs).
			Preload("Items", "deleted_at IS NULL").
			Preload("Children", "deleted_at IS NULL").
			Preload("Children.Items", "deleted_at IS NULL").
			Find(&orders).Error; err != nil {
			return nil, 0, err
		}
	}
	orderByID := make(map[uint]orderdomain.Order, len(orders))
	for _, order := range orders {
		orderByID[order.ID] = order
	}
	ledgerByOrderID, err := r.ledgerEntriesByOrderID(filter.ResellerID, orderIDs)
	if err != nil {
		return nil, 0, err
	}
	rows := make([]resellercontract.DownlineOrderRow, 0, len(shares))
	for _, share := range shares {
		order := orderByID[share.OrderID]
		rows = append(rows, resellercontract.DownlineOrderRow{
			Share:         share,
			Order:         order,
			Items:         resellerOrderItemsFromParentOrChildren(order),
			LedgerEntries: ledgerByOrderID[share.OrderID],
		})
	}
	return rows, total, nil
}

// GetWorkbench 汇总代理工作台首页的数据；dayStart 是“今日”的起点。
func (r *Store) GetWorkbench(resellerID uint, dayStart time.Time) (resellercontract.Workbench, error) {
	var result resellercontract.Workbench
	if resellerID == 0 {
		return result, nil
	}
	domains, err := r.ListPrimaryDomains([]uint{resellerID})
	if err != nil {
		return result, err
	}
	result.StoreDomain = domains[resellerID]
	if result.Total, err = r.workbenchTotals(resellerID, nil); err != nil {
		return result, err
	}
	if result.Today, err = r.workbenchTotals(resellerID, &dayStart); err != nil {
		return result, err
	}
	if err := r.db.Model(&orderdomain.Order{}).
		Where("reseller_id = ? AND parent_id IS NULL AND deleted_at IS NULL", resellerID).
		Where("status IN ?", []string{constants.OrderStatusPaid, constants.OrderStatusFulfilling, constants.OrderStatusPartiallyDelivered}).
		Count(&result.PendingShipments).Error; err != nil {
		return result, err
	}
	var statuses []struct {
		Status string
		Count  int64
	}
	if err := r.db.Model(&resellerdomain.Profile{}).
		Where("parent_id = ? AND deleted_at IS NULL", resellerID).
		Select("status, COUNT(1) AS count").Group("status").
		Scan(&statuses).Error; err != nil {
		return result, err
	}
	for _, row := range statuses {
		switch row.Status {
		case resellerdomain.ProfileStatusActive:
			result.ActiveDownlines = row.Count
		case resellerdomain.ProfileStatusPendingReview:
			result.PendingDownlines = row.Count
		}
	}
	err = r.db.Model(&userdomain.User{}).
		Where("site_reseller_id = ? AND deleted_at IS NULL", resellerID).
		Count(&result.Members).Error
	return result, err
}

func (r *Store) workbenchTotals(resellerID uint, since *time.Time) ([]resellercontract.WorkbenchTotals, error) {
	type totalsRow struct {
		Currency string
		Orders   int64
		Amount   decimal.Decimal
	}
	orders := r.db.Model(&orderdomain.Order{}).
		Where("reseller_id = ? AND parent_id IS NULL AND paid_at IS NOT NULL AND deleted_at IS NULL", resellerID)
	ledger := r.db.Model(&resellerdomain.LedgerEntry{}).
		Where("reseller_id = ? AND type IN ? AND status <> ? AND deleted_at IS NULL", resellerID,
			[]string{resellerdomain.LedgerTypeOrderProfit, resellerdomain.LedgerTypeRefundDeduct}, resellerdomain.LedgerStatusCanceled)
	if since != nil {
		orders = orders.Where("paid_at >= ?", *since)
		ledger = ledger.Where("created_at >= ?", *since)
	}
	var sales, commissions []totalsRow
	if err := orders.Select("currency, COUNT(1) AS orders, COALESCE(SUM(total_amount - refunded_amount), 0) AS amount").
		Group("currency").Scan(&sales).Error; err != nil {
		return nil, err
	}
	if err := ledger.Select("currency, COALESCE(SUM(amount), 0) AS amount").
		Group("currency").Order("currency").Scan(&commissions).Error; err != nil {
		return nil, err
	}
	totals := make([]resellercontract.WorkbenchTotals, 0, len(sales))
	index := make(map[string]int, len(sales))
	for _, row := range sales {
		index[row.Currency] = len(totals)
		totals = append(totals, resellercontract.WorkbenchTotals{Currency: row.Currency, Orders: row.Orders, Revenue: row.Amount.Round(2)})
	}
	for _, row := range commissions {
		i, ok := index[row.Currency]
		if !ok {
			i = len(totals)
			totals = append(totals, resellercontract.WorkbenchTotals{Currency: row.Currency})
		}
		totals[i].Commission = row.Amount.Round(2)
	}
	return totals, nil
}

// ListMembers 分页列出在代理店铺注册的会员。
func (r *Store) ListMembers(resellerID uint, page, pageSize int) ([]resellercontract.Member, int64, error) {
	members := make([]resellercontract.Member, 0)
	if resellerID == 0 {
		return members, 0, nil
	}
	query := r.db.Model(&userdomain.User{}).Where("site_reseller_id = ? AND deleted_at IS NULL", resellerID)
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := applyPagination(query.Session(&gorm.Session{}), page, pageSize).
		Select("email", "display_name", "created_at").
		Order("id DESC").
		Scan(&members).Error
	return members, total, err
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
