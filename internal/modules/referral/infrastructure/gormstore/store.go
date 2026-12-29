package gormstore

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/dujiao-next/internal/modules/referral/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Store struct{ db *gorm.DB }

var _ contract.Transaction = (*Store)(nil)
var _ contract.Reader = (*Store)(nil)

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) Policy() (domain.Policy, error) {
	var p domain.Policy
	result := s.db.Where("id = 1").Limit(1).Find(&p)
	if result.Error != nil {
		return p, result.Error
	}
	if result.RowsAffected == 0 {
		return domain.DefaultPolicy(), nil
	}
	if !p.Valid() {
		return p, contract.ErrInvalidPolicy
	}
	return p, nil
}

func (s *Store) SetPolicy(p domain.Policy) error {
	if !p.Valid() {
		return contract.ErrInvalidPolicy
	}
	p.ID = 1
	return s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, UpdateAll: true}).Create(&p).Error
}

func (s *Store) inviter(code string, lock bool) (domain.Account, domain.Policy, error) {
	var a domain.Account
	p, err := s.Policy()
	if err != nil {
		return a, p, err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if !p.Enabled || code == "" || len(code) > 32 {
		return a, p, contract.ErrInvalidCode
	}
	// Keep the registration check on the caller's connection, including for SQLite.
	active := s.db.Table("users").Select("id").Where("site_reseller_id = 0 AND status = ? AND deleted_at IS NULL", constants.UserStatusActive)
	q := s.db.Where("code = ? AND frozen = ? AND user_id IN (?)", code, false, active)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	result := q.Limit(1).Find(&a)
	if result.Error != nil {
		return a, p, result.Error
	}
	if a.UserID == 0 {
		return a, p, contract.ErrInvalidCode
	}
	return a, p, nil
}

func (s *Store) IsUsable(code string) (bool, error) {
	_, _, err := s.inviter(code, false)
	if errors.Is(err, contract.ErrInvalidCode) {
		return false, nil
	}
	return err == nil, err
}

// Bind is called only during account creation. Snapshot the terms promised at registration.
func (s *Store) Bind(inviteeID uint, code string, now time.Time) error {
	a, p, err := s.inviter(code, true)
	if err != nil {
		return err
	}
	if inviteeID == 0 || a.UserID == inviteeID {
		return contract.ErrInvalidCode
	}
	return s.db.Create(&domain.Binding{InviteeID: inviteeID, InviterID: a.UserID, RewardPercent: p.RewardPercent, HoldHours: p.HoldHours, CreatedAt: now}).Error
}

func (s *Store) Account(userID uint, create bool) (domain.Account, error) {
	var a domain.Account
	if userID == 0 {
		return a, contract.ErrAccountNotFound
	}
	for attempt := 0; attempt < 4; attempt++ {
		if err := s.db.Where("user_id = ?", userID).Limit(1).Find(&a).Error; err != nil {
			return a, err
		}
		if a.UserID != 0 || !create {
			return a, nil
		}
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return a, err
		}
		account := domain.Account{UserID: userID, Code: base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])}
		result := s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&account)
		if result.Error != nil {
			return a, result.Error
		}
		if result.RowsAffected == 1 {
			return account, nil
		}
	}
	return a, errors.New("unable to allocate referral code")
}

func (s *Store) Quote(userID uint, totalCents int64) (contract.Quote, error) {
	var q contract.Quote
	if userID == 0 || totalCents <= 0 {
		return q, nil
	}
	a, err := s.Account(userID, false)
	if err != nil || a.Frozen || a.UserID == 0 {
		return q, err
	}
	// A delayed worker must not make a due reward unusable at checkout.
	if a.Pending > 0 {
		if err := s.SettleDue(userID, time.Now()); err != nil {
			return q, err
		}
		a, err = s.Account(userID, false)
		if err != nil || a.Frozen {
			return q, err
		}
	}
	p, err := s.Policy()
	if err != nil {
		return q, err
	}
	q.Available = a.Available
	q.MaxCoins = min(a.Available, domain.Portion(totalCents, p.RedeemPercent, 100))
	return q, nil
}
