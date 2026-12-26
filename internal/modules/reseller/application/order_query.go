package application

import (
	"fmt"
	"strings"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"

	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"

	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

// OrderQueryService 分销销售订单只读查询用例。
type OrderQueryService struct {
	store resellercontract.OrderQueryStore
}

func NewOrderQueryService(store resellercontract.OrderQueryStore) *OrderQueryService {
	return &OrderQueryService{store: store}
}

type pricingItemSnapshot struct {
	BaseUnitAmount      string
	ResellerUnitAmount  string
	BaseTotalAmount     string
	ResellerTotalAmount string
	ProfitAmount        string
}

func (s *OrderQueryService) requireActiveProfileByUser(userID uint) (*resellerdomain.Profile, error) {
	if s == nil || s.store == nil || userID == 0 {
		return nil, resellercontract.ErrNotOpened
	}
	profile, err := s.store.GetProfileByUserID(userID)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return nil, resellercontract.ErrNotOpened
	}
	// 订单只读视角仅要求资料激活，不校验结算冻结（与提现/账务不同）。
	if profile.Status != resellerdomain.ProfileStatusActive {
		return nil, resellercontract.ErrProfileInactive
	}
	return profile, nil
}

func (s *OrderQueryService) ListUserOrders(userID uint, input resellercontract.OrderListInput) ([]resellercontract.OrderListItem, int64, error) {
	profile, err := s.requireActiveProfileByUser(userID)
	if err != nil {
		return nil, 0, err
	}
	rows, total, err := s.store.ListOrderSnapshotsByReseller(orderSnapshotFilter(profile.ID, input))
	if err != nil {
		return nil, 0, err
	}
	out := make([]resellercontract.OrderListItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, buildOrderListItem(row))
	}
	return out, total, nil
}

func (s *OrderQueryService) ListAdminOrders(resellerID uint, input resellercontract.OrderListInput) ([]resellercontract.OrderListItem, int64, error) {
	if s == nil || s.store == nil || resellerID == 0 {
		return nil, 0, productcontract.ErrNotFound
	}
	profile, err := s.store.GetProfileByID(resellerID)
	if err != nil {
		return nil, 0, err
	}
	if profile == nil {
		return nil, 0, productcontract.ErrNotFound
	}
	rows, total, err := s.store.ListOrderSnapshotsByReseller(orderSnapshotFilter(resellerID, input))
	if err != nil {
		return nil, 0, err
	}
	out := make([]resellercontract.OrderListItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, buildOrderListItem(row))
	}
	return out, total, nil
}

func (s *OrderQueryService) GetUserOrderDetail(userID uint, orderNo string) (*resellercontract.OrderDetail, error) {
	profile, err := s.requireActiveProfileByUser(userID)
	if err != nil {
		return nil, err
	}
	row, err := s.store.GetOrderSnapshotByResellerOrderNo(profile.ID, orderNo)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, resellercontract.ErrOrderNotFound
	}
	detail := &resellercontract.OrderDetail{OrderListItem: buildOrderListItem(*row)}
	detail.Items = buildOrderItemDetails(*row)
	return detail, nil
}

func (s *OrderQueryService) StatsUserOrders(userID uint, input resellercontract.OrderListInput) (resellercontract.OrderStats, error) {
	profile, err := s.requireActiveProfileByUser(userID)
	if err != nil {
		return resellercontract.OrderStats{}, err
	}
	row, err := s.store.StatsOrderSnapshotsByReseller(orderSnapshotFilter(profile.ID, input))
	if err != nil {
		return resellercontract.OrderStats{}, err
	}
	return resellercontract.OrderStats(row), nil
}

// ListUserDownlineOrders 列出直属下级带来的订单。
func (s *OrderQueryService) ListUserDownlineOrders(userID, downlineID uint, input resellercontract.OrderListInput) ([]resellercontract.DownlineOrder, int64, error) {
	profile, err := s.requireActiveProfileByUser(userID)
	if err != nil {
		return nil, 0, err
	}
	rows, total, err := s.store.ListDownlineOrders(resellercontract.DownlineOrderFilter{
		Page:        input.Page,
		PageSize:    input.PageSize,
		ResellerID:  profile.ID,
		DownlineID:  downlineID,
		Status:      strings.TrimSpace(input.Status),
		OrderNo:     strings.TrimSpace(input.OrderNo),
		CreatedFrom: input.CreatedFrom,
		CreatedTo:   input.CreatedTo,
	})
	if err != nil {
		return nil, 0, err
	}
	labels := map[uint]string{}
	orders := make([]resellercontract.DownlineOrder, 0, len(rows))
	for _, row := range rows {
		label, ok := labels[row.Share.DownlineID]
		if !ok {
			downline, err := s.store.GetProfileByID(row.Share.DownlineID)
			if err != nil {
				return nil, 0, err
			}
			if downline != nil && downline.User != nil {
				label = downline.User.Email
			}
			labels[row.Share.DownlineID] = label
		}
		orders = append(orders, buildDownlineOrder(row, label))
	}
	return orders, total, nil
}

// GetUserWorkbench 返回工作台首页数据；now 决定“今日”从何时算起。
func (s *OrderQueryService) GetUserWorkbench(userID uint, now time.Time) (resellercontract.Workbench, error) {
	profile, err := s.requireActiveProfileByUser(userID)
	if err != nil {
		return resellercontract.Workbench{}, err
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return s.store.GetWorkbench(profile.ID, dayStart)
}

// ListUserMembers 列出在当前代理店铺注册的会员，邮箱脱敏。
func (s *OrderQueryService) ListUserMembers(userID uint, page, pageSize int) ([]resellercontract.Member, int64, error) {
	profile, err := s.requireActiveProfileByUser(userID)
	if err != nil {
		return nil, 0, err
	}
	members, total, err := s.store.ListMembers(profile.ID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	for i := range members {
		members[i].Email = maskBuyerEmail(members[i].Email)
	}
	return members, total, nil
}

func buildDownlineOrder(row resellercontract.DownlineOrderRow, downlineLabel string) resellercontract.DownlineOrder {
	order := resellercontract.DownlineOrder{
		OrderNo:       row.Order.OrderNo,
		Status:        row.Order.Status,
		Currency:      row.Share.Currency,
		DownlineID:    row.Share.DownlineID,
		DownlineLabel: downlineLabel,
		CostAmount:    row.Share.CostAmount,
		SupplyAmount:  row.Share.SupplyAmount,
		ProfitAmount:  row.Share.ProfitAmount,
		ProfitStatus:  profitStatus(row.Share.ProfitBlockReason == "", row.Share.ProfitAmount.Decimal, row.Order, row.LedgerEntries),
		Items:         make([]resellercontract.DownlineOrderItem, 0, len(row.Items)),
		CreatedAt:     row.Order.CreatedAt,
		PaidAt:        row.Order.PaidAt,
	}
	pricing := map[uint]map[string]interface{}{}
	rawItems, _ := row.Share.ItemsJSON["items"].([]interface{})
	for _, raw := range rawItems {
		if item, ok := raw.(map[string]interface{}); ok {
			pricing[uintFromOrderSnapshotValue(item["order_item_id"])] = item
		}
	}
	for _, item := range row.Items {
		price := pricing[item.ID]
		order.Items = append(order.Items, resellercontract.DownlineOrderItem{
			Title:            item.TitleJSON,
			SKUSnapshot:      item.SKUSnapshotJSON,
			Quantity:         item.Quantity,
			CostUnitAmount:   orderSnapshotStringValue(price["cost_unit_amount"]),
			SupplyUnitAmount: orderSnapshotStringValue(price["supply_unit_amount"]),
			ProfitAmount:     orderSnapshotStringValue(price["profit_amount"]),
		})
	}
	return order
}

func orderSnapshotFilter(resellerID uint, input resellercontract.OrderListInput) resellercontract.OrderSnapshotListFilter {
	return resellercontract.OrderSnapshotListFilter{
		ResellerID:  resellerID,
		Page:        input.Page,
		PageSize:    input.PageSize,
		Status:      strings.TrimSpace(input.Status),
		OrderNo:     strings.TrimSpace(input.OrderNo),
		CreatedFrom: input.CreatedFrom,
		CreatedTo:   input.CreatedTo,
		PaidFrom:    input.PaidFrom,
		PaidTo:      input.PaidTo,
	}
}

func buildOrderListItem(row resellercontract.OrderSnapshotRow) resellercontract.OrderListItem {
	order := row.Order
	snapshot := row.Snapshot
	return resellercontract.OrderListItem{
		OrderNo:      order.OrderNo,
		Status:       order.Status,
		Currency:     snapshot.Currency,
		TotalAmount:  order.TotalAmount,
		BaseAmount:   snapshot.BaseAmount,
		ProfitAmount: snapshot.ProfitAmount,
		ProfitStatus: neutralProfitStatus(snapshot, order, row.LedgerEntries),
		Domain:       snapshot.Domain,
		BuyerLabel:   maskBuyerLabel(order, row.BuyerEmail),
		ItemsCount:   len(row.Items),
		CreatedAt:    order.CreatedAt,
		PaidAt:       order.PaidAt,
	}
}

func neutralProfitStatus(snapshot resellerdomain.OrderSnapshot, order orderdomain.Order, ledgerEntries []resellerdomain.LedgerEntry) string {
	return profitStatus(snapshot.ProfitEligible, snapshot.ProfitAmount.Decimal, order, ledgerEntries)
}

func profitStatus(eligible bool, profit decimal.Decimal, order orderdomain.Order, ledgerEntries []resellerdomain.LedgerEntry) string {
	if !eligible || profit.LessThanOrEqual(decimal.Zero) {
		return resellercontract.ProfitStatusUnavailable
	}
	switch order.Status {
	case constants.OrderStatusCanceled, constants.OrderStatusRefunded, constants.OrderStatusPartiallyRefunded:
		return resellercontract.ProfitStatusUnavailable
	}
	if order.PaidAt == nil || order.Status == constants.OrderStatusPendingPayment {
		return resellercontract.ProfitStatusPending
	}
	for _, entry := range ledgerEntries {
		if entry.Type != resellerdomain.LedgerTypeOrderProfit {
			continue
		}
		switch entry.Status {
		case resellerdomain.LedgerStatusAvailable, resellerdomain.LedgerStatusLocked, resellerdomain.LedgerStatusWithdrawn:
			return resellercontract.ProfitStatusCredited
		case resellerdomain.LedgerStatusPendingConfirm:
			return resellercontract.ProfitStatusPending
		case resellerdomain.LedgerStatusCanceled:
			return resellercontract.ProfitStatusUnavailable
		}
	}
	return resellercontract.ProfitStatusPending
}

func maskBuyerLabel(order orderdomain.Order, buyerEmail string) string {
	if order.UserID > 0 {
		if label := maskBuyerEmail(buyerEmail); label != "" {
			return label
		}
		return fmt.Sprintf("user#%d", order.UserID)
	}
	if label := maskBuyerEmail(order.GuestEmail); label != "" {
		return label
	}
	return "guest"
}

func maskBuyerEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return ""
	}
	prefix := parts[0]
	if len(prefix) > 1 {
		prefix = prefix[:1]
	}
	return prefix + "***@" + parts[1]
}

func buildOrderItemDetails(row resellercontract.OrderSnapshotRow) []resellercontract.OrderItemDetail {
	pricingByItemID := pricingSnapshotByOrderItemID(row.Snapshot.PricingSnapshotJSON)
	out := make([]resellercontract.OrderItemDetail, 0, len(row.Items))
	for i := range row.Items {
		item := row.Items[i]
		itemPricing := pricingByItemID[item.ID]
		out = append(out, resellercontract.OrderItemDetail{
			Title:               item.TitleJSON,
			SKUSnapshot:         item.SKUSnapshotJSON,
			Quantity:            item.Quantity,
			UnitPrice:           item.UnitPrice,
			TotalPrice:          item.TotalPrice,
			BaseUnitAmount:      itemPricing.BaseUnitAmount,
			ResellerUnitAmount:  itemPricing.ResellerUnitAmount,
			BaseTotalAmount:     itemPricing.BaseTotalAmount,
			ResellerTotalAmount: itemPricing.ResellerTotalAmount,
			ProfitAmount:        itemPricing.ProfitAmount,
		})
	}
	return out
}

func pricingSnapshotByOrderItemID(snapshot jsonmap.JSON) map[uint]pricingItemSnapshot {
	out := map[uint]pricingItemSnapshot{}
	rawItems, ok := snapshot["items"].([]interface{})
	if !ok {
		return out
	}
	for _, raw := range rawItems {
		item, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		itemID := uintFromOrderSnapshotValue(item["order_item_id"])
		if itemID == 0 {
			continue
		}
		out[itemID] = pricingItemSnapshot{
			BaseUnitAmount:      orderSnapshotStringValue(item["base_unit_amount"]),
			ResellerUnitAmount:  orderSnapshotStringValue(item["reseller_unit_amount"]),
			BaseTotalAmount:     orderSnapshotStringValue(item["base_total_amount"]),
			ResellerTotalAmount: orderSnapshotStringValue(item["reseller_total_amount"]),
			ProfitAmount:        orderSnapshotStringValue(item["profit_amount"]),
		}
	}
	return out
}

func uintFromOrderSnapshotValue(value interface{}) uint {
	switch v := value.(type) {
	case uint:
		return v
	case int:
		if v > 0 {
			return uint(v)
		}
	case int64:
		if v > 0 {
			return uint(v)
		}
	case float64:
		if v > 0 {
			return uint(v)
		}
	case string:
		parsed, err := decimal.NewFromString(strings.TrimSpace(v))
		if err == nil && parsed.GreaterThan(decimal.Zero) {
			return uint(parsed.IntPart())
		}
	}
	return 0
}

func orderSnapshotStringValue(value interface{}) string {
	switch v := value.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	case float64:
		return decimal.NewFromFloat(v).Round(2).StringFixed(2)
	case int:
		return decimal.NewFromInt(int64(v)).Round(2).StringFixed(2)
	case int64:
		return decimal.NewFromInt(v).Round(2).StringFixed(2)
	case uint:
		return decimal.NewFromInt(int64(v)).Round(2).StringFixed(2)
	}
	return ""
}
