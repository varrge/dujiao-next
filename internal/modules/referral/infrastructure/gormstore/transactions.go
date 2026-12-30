package gormstore

import (
	"fmt"
	"time"

	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/dujiao-next/internal/modules/referral/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Transaction methods below never open another connection. Callers lock the root
// order first, then its binding, reservation and affected accounts in ID order.
func (s *Store) accounts(ids ...uint) (map[uint]*domain.Account, error) {
	var rows []domain.Account
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("site_id = ? AND user_id IN ?", s.siteID, ids).Order("user_id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[uint]*domain.Account, len(rows))
	for i := range rows {
		out[rows[i].UserID] = &rows[i]
	}
	for _, id := range ids {
		if out[id] == nil {
			return nil, contract.ErrAccountNotFound
		}
	}
	return out, nil
}

func (s *Store) post(a *domain.Account, kind string, coins int64, orderID, seq uint, now time.Time, pending bool) error {
	if coins == 0 {
		return nil
	}
	before := *a
	if err := a.Apply(kind, coins, pending); err != nil {
		return err
	}
	if err := s.db.Model(a).Where("site_id = ? AND user_id = ?", s.siteID, a.UserID).Select("Available", "Pending", "Locked", "Debt", "TotalEarned", "UpdatedAt").Updates(a).Error; err != nil {
		return err
	}
	return s.db.Create(&domain.Entry{
		SiteID:    s.siteID,
		Reference: fmt.Sprintf("%s:%d:%d", kind, orderID, seq), UserID: a.UserID, OrderID: orderID, Kind: kind, Coins: coins, CreatedAt: now,
		AvailableBefore: before.Available, AvailableAfter: a.Available, PendingBefore: before.Pending, PendingAfter: a.Pending,
		LockedBefore: before.Locked, LockedAfter: a.Locked, DebtBefore: before.Debt, DebtAfter: a.Debt,
	}).Error
}

func (s *Store) reservation(userID, orderID uint, coins int64) (domain.Reservation, error) {
	var r domain.Reservation
	if userID == 0 || orderID == 0 || coins <= 0 {
		return r, contract.ErrCoinsChanged
	}
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("order_id = ?", orderID).Limit(1).Find(&r).Error; err != nil {
		return r, err
	}
	if r.OrderID != 0 && (r.SiteID != s.siteID || r.UserID != userID || r.Coins != coins) {
		return r, contract.ErrCoinsChanged
	}
	return r, nil
}

func (s *Store) LockCoins(userID, orderID uint, coins int64, now time.Time) error {
	if coins == 0 {
		return nil
	}
	r, err := s.reservation(userID, orderID, coins)
	if err != nil {
		return err
	}
	if r.State == "locked" {
		return nil
	}
	if r.OrderID != 0 && r.State != "released" {
		return contract.ErrCoinsChanged
	}
	// 只允许已经锁定过的订单在关闭后恢复履约，不再接受新抵扣。
	if r.OrderID == 0 {
		p, err := s.Policy()
		if err != nil {
			return err
		}
		if !p.Enabled {
			return contract.ErrCoinsChanged
		}
	}
	ids := []uint{userID}
	if r.State == "released" {
		// 人工恢复在同一事务内紧接着核销。主单已锁，先锁邀请关系，
		// 再按 ID 一起锁定买家和邀请人，避免与另一笔首单支付互相等待。
		b, err := s.binding(userID)
		if err != nil {
			return err
		}
		if b.InviterID != 0 && b.OrderID == nil {
			ids = append(ids, b.InviterID)
		}
	}
	accounts, err := s.accounts(ids...)
	if err != nil {
		return err
	}
	a := accounts[userID]
	if a.Frozen || a.Available < coins {
		return contract.ErrCoinsChanged
	}
	r = domain.Reservation{SiteID: s.siteID, OrderID: orderID, UserID: userID, Coins: coins, State: "locked", Cycle: r.Cycle + 1}
	if err := s.db.Save(&r).Error; err != nil {
		return err
	}
	return s.post(a, "lock", coins, orderID, r.Cycle, now, false)
}

func (s *Store) ReleaseCoins(userID, orderID uint, coins int64, now time.Time) error {
	if coins == 0 {
		return nil
	}
	r, err := s.reservation(userID, orderID, coins)
	if err != nil {
		return err
	}
	if r.State == "released" {
		return nil
	}
	if r.State != "locked" {
		return contract.ErrCoinsChanged
	}
	accounts, err := s.accounts(userID)
	if err != nil {
		return err
	}
	if err := s.db.Model(&r).Update("state", "released").Error; err != nil {
		return err
	}
	return s.post(accounts[userID], "release", coins, orderID, r.Cycle, now, false)
}

func (s *Store) binding(userID uint) (domain.Binding, error) {
	var b domain.Binding
	err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("site_id = ? AND invitee_id = ?", s.siteID, userID).Limit(1).Find(&b).Error
	return b, err
}

// Paid records the first actual parent payment before any asynchronous commission work.
func (s *Store) Paid(userID, orderID uint, totalCents, coins int64, now time.Time) (bool, error) {
	if userID == 0 || orderID == 0 || totalCents <= 0 || coins < 0 {
		return false, contract.ErrCoinsChanged
	}
	b, err := s.binding(userID)
	if err != nil {
		return false, err
	}
	first := b.InviterID != 0 && b.OrderID == nil && b.SkippedAt == nil
	if first {
		p, err := s.Policy()
		if err != nil {
			return false, err
		}
		if !p.Enabled {
			// 首单发生在关闭期间，后续订单不能在重新开启时冒充首单。
			if err := s.db.Model(&b).Update("skipped_at", now).Error; err != nil {
				return false, err
			}
			first = false
		}
	}
	ids := make([]uint, 0, 2)
	if first {
		ids = append(ids, b.InviterID)
	}
	var r domain.Reservation
	if coins > 0 {
		r, err = s.reservation(userID, orderID, coins)
		if err != nil {
			return false, err
		}
		if r.State != "spent" && r.State != "locked" {
			return false, contract.ErrCoinsChanged
		}
		if r.State == "locked" {
			ids = append(ids, userID)
		}
	}
	if len(ids) == 0 {
		return b.OrderID != nil && *b.OrderID == orderID, nil
	}
	accounts, err := s.accounts(ids...)
	if err != nil {
		return false, err
	}
	if r.State == "locked" {
		if err := s.post(accounts[userID], "spend", coins, orderID, r.Cycle, now, false); err != nil {
			return false, err
		}
		if err := s.db.Model(&r).Update("state", "spent").Error; err != nil {
			return false, err
		}
	}
	if !first {
		return b.OrderID != nil && *b.OrderID == orderID, nil
	}
	due := now.UTC().Add(time.Duration(b.HoldHours) * time.Hour)
	b.OrderID, b.PaidAt, b.AvailableAt, b.TotalCents = &orderID, &now, &due, totalCents
	b.Coins = domain.Portion(totalCents, b.RewardPercent, 100)
	a := accounts[b.InviterID]
	if err := s.post(a, "pending", b.Coins, orderID, 0, now, false); err != nil {
		return false, err
	}
	if b.HoldHours == 0 || b.Coins == 0 {
		b.SettledAt = &now
		if err := s.post(a, "earn", b.Coins, orderID, 0, now, false); err != nil {
			return false, err
		}
	}
	return true, s.db.Save(&b).Error
}

func (s *Store) Refund(userID, orderID, refundID uint, totalCents, refundedCents, coins int64, now time.Time) (int64, error) {
	if userID == 0 || orderID == 0 || refundID == 0 || totalCents <= 0 || refundedCents < 0 || refundedCents > totalCents || coins < 0 {
		return 0, contract.ErrCoinsChanged
	}
	b, err := s.binding(userID)
	if err != nil {
		return 0, err
	}
	var reverse, returned int64
	ids := make([]uint, 0, 2)
	if b.OrderID != nil && *b.OrderID == orderID {
		if b.TotalCents != totalCents {
			return 0, contract.ErrCoinsChanged
		}
		reverse = b.Coins - domain.Portion(totalCents-refundedCents, b.RewardPercent, 100)
		if reverse > 0 {
			ids = append(ids, b.InviterID)
		}
	}
	var r domain.Reservation
	if coins > 0 {
		r, err = s.reservation(userID, orderID, coins)
		if err != nil {
			return 0, err
		}
		if r.State != "spent" {
			return 0, contract.ErrCoinsChanged
		}
		returned = max(r.Returned, domain.Portion(coins, refundedCents, totalCents))
		if returned > r.Returned {
			ids = append(ids, userID)
		}
	}
	if len(ids) == 0 {
		return returned, nil
	}
	accounts, err := s.accounts(ids...)
	if err != nil {
		return 0, err
	}
	if reverse > 0 {
		if err := s.post(accounts[b.InviterID], "reverse", reverse, orderID, refundID, now, b.SettledAt == nil); err != nil {
			return 0, err
		}
		b.Coins -= reverse
		if b.Coins == 0 && b.SettledAt == nil {
			b.SettledAt = &now
		}
		if err := s.db.Save(&b).Error; err != nil {
			return 0, err
		}
	}
	if returned > r.Returned {
		if err := s.post(accounts[userID], "refund", returned-r.Returned, orderID, refundID, now, false); err != nil {
			return 0, err
		}
		if err := s.db.Model(&r).Update("returned", returned).Error; err != nil {
			return 0, err
		}
	}
	return returned, nil
}

// SettleDue processes bounded batches. Re-read each binding under lock because a
// refund or another worker may have changed it since the initial scan.
func (s *Store) SettleDue(userID uint, now time.Time) error {
	var due []domain.Binding
	enabled := s.db.Model(&domain.Policy{}).Select("site_id").Where("enabled = ?", true)
	q := s.db.Model(&domain.Binding{}).Where("site_id IN (?) AND settled_at IS NULL AND available_at <= ?", enabled, now.UTC())
	if userID != 0 {
		q = q.Where("site_id = ? AND inviter_id = ?", s.siteID, userID)
	}
	if err := q.Select("site_id, invitee_id").Order("available_at, invitee_id").Limit(500).Find(&due).Error; err != nil {
		return err
	}
	for _, item := range due {
		err := s.db.Transaction(func(tx *gorm.DB) error {
			store := &Store{db: tx, siteID: item.SiteID}
			b, err := store.binding(item.InviteeID)
			if err != nil {
				return err
			}
			if b.SettledAt != nil || b.OrderID == nil || b.AvailableAt == nil || b.AvailableAt.After(now) {
				return nil
			}
			p, err := store.Policy()
			if err != nil || !p.Enabled {
				return err
			}
			accounts, err := store.accounts(b.InviterID)
			if err != nil {
				return err
			}
			if err := store.post(accounts[b.InviterID], "earn", b.Coins, *b.OrderID, 0, now, false); err != nil {
				return err
			}
			return tx.Model(&b).Update("settled_at", now).Error
		})
		if err != nil {
			return err
		}
	}
	return nil
}
