package gormstore

import (
	"fmt"
	"time"

	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/dujiao-next/internal/modules/referral/domain"
	"gorm.io/gorm"
)

var _ contract.Store = (*Store)(nil)

func (s *Store) SetFrozen(userID, adminID uint, frozen bool, reason string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		scoped := Store{db: tx, siteID: s.siteID}
		accounts, err := scoped.accounts(userID)
		if err != nil {
			return err
		}
		a := accounts[userID]
		if a.Frozen == frozen {
			return nil
		}
		if err := tx.Model(a).Where("site_id = ? AND user_id = ?", s.siteID, userID).Updates(map[string]any{"frozen": frozen, "reason": reason}).Error; err != nil {
			return err
		}
		kind := "freeze"
		if !frozen {
			kind = "unfreeze"
		}
		now := time.Now()
		return tx.Create(&domain.Entry{SiteID: s.siteID, UserID: userID, AdminID: adminID, Reason: reason, Kind: kind,
			Reference: fmt.Sprintf("%s:%d:%d:%d", kind, s.siteID, userID, now.UnixNano()), CreatedAt: now,
			PendingBefore: a.Pending, PendingAfter: a.Pending, AvailableBefore: a.Available, AvailableAfter: a.Available,
			LockedBefore: a.Locked, LockedAfter: a.Locked, DebtBefore: a.Debt, DebtAfter: a.Debt,
		}).Error
	})
}

func list[T any](q *gorm.DB, f contract.Filter, order string) ([]T, int64, error) {
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]T, 0)
	err := q.Order(order).Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error
	return rows, total, err
}

func (s *Store) Accounts(f contract.Filter) ([]contract.AccountInfo, int64, error) {
	now := time.Now()
	// These are review signals only. Neither a shared network nor a large number
	// of invitations automatically freezes a customer's balance.
	invites := s.db.Model(&domain.Binding{}).Where("site_id = ?", s.siteID).Select("inviter_id, COUNT(*) AS recent_invites").Where("created_at >= ?", now.Add(-time.Hour)).Group("inviter_id")
	reversals := s.db.Model(&domain.Entry{}).Where("site_id = ?", s.siteID).Select("user_id, COUNT(DISTINCT order_id) AS recent_reversals").Where("kind = ? AND created_at >= ?", "reverse", now.Add(-24*time.Hour)).Group("user_id")
	q := s.db.Table("referral_accounts AS a").Where("a.site_id = ?", s.siteID).
		Select("a.*, COALESCE(i.recent_invites,0) AS recent_invites, COALESCE(r.recent_reversals,0) AS recent_reversals").
		Joins("LEFT JOIN (?) AS i ON i.inviter_id = a.user_id", invites).
		Joins("LEFT JOIN (?) AS r ON r.user_id = a.user_id", reversals)
	if f.UserID != 0 {
		q = q.Where("a.user_id = ?", f.UserID)
	}
	if f.ReviewOnly {
		q = q.Where("i.recent_invites >= 10 OR r.recent_reversals >= 3 OR a.debt > 0 OR a.frozen = ?", true)
	}
	return list[contract.AccountInfo](q, f, "a.updated_at DESC, a.user_id DESC")
}

func (s *Store) Bindings(f contract.Filter) ([]domain.Binding, int64, error) {
	q := s.db.Model(&domain.Binding{}).Where("site_id = ?", s.siteID)
	if f.UserID != 0 {
		q = q.Where("inviter_id = ?", f.UserID)
	}
	return list[domain.Binding](q, f, "created_at DESC, invitee_id DESC")
}

func (s *Store) PaidCount(userID uint) (int64, error) {
	var count int64
	err := s.db.Model(&domain.Binding{}).Where("site_id = ?", s.siteID).Where("inviter_id = ? AND order_id IS NOT NULL", userID).Count(&count).Error
	return count, err
}

func (s *Store) Entries(f contract.Filter) ([]domain.Entry, int64, error) {
	q := s.db.Model(&domain.Entry{}).Where("site_id = ?", s.siteID)
	if f.UserID != 0 {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.Customer {
		q = q.Where("admin_id = 0")
	}
	return list[domain.Entry](q, f, "id DESC")
}
