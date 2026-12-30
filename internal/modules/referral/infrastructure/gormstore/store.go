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

type Store struct {
	db     *gorm.DB
	siteID uint
}

var _ contract.Transaction = (*Store)(nil)
var _ contract.Reader = (*Store)(nil)

func New(db *gorm.DB) *Store { return &Store{db: db} }

// UseTransaction 由装配层注入，复用注册、下单、支付或退款正在使用的事务连接。
func UseTransaction(tx *gorm.DB, siteID uint) contract.Transaction {
	return &Store{db: tx, siteID: siteID}
}

// ForSite 不修改共享仓储。租户只来自已解析的请求或订单快照。
func (s *Store) ForSite(siteID uint) contract.Store {
	return &Store{db: s.db, siteID: siteID}
}

func (s *Store) Enabled(siteID uint) bool {
	p, err := s.ForSite(siteID).Policy()
	return err == nil && p.Enabled
}

func (s *Store) Policy() (domain.Policy, error) {
	var p domain.Policy
	result := s.db.Where("site_id = ?", s.siteID).Limit(1).Find(&p)
	if result.Error != nil {
		return p, result.Error
	}
	if result.RowsAffected == 0 {
		p = domain.DefaultPolicy()
		p.SiteID = s.siteID
		return p, nil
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
	p.SiteID = s.siteID
	return s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "site_id"}}, UpdateAll: true}).Create(&p).Error
}

func (s *Store) inviter(accountSiteID uint, code string, lock bool) (domain.Account, domain.Policy, error) {
	var a domain.Account
	p, err := s.Policy()
	if err != nil {
		return a, p, err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if (accountSiteID != 0 && accountSiteID != s.siteID) || !p.Enabled || code == "" || len(code) > 32 {
		return a, p, contract.ErrInvalidCode
	}
	// Keep the registration check on the caller's connection, including for SQLite.
	active := s.db.Table("users").Select("id").Where("site_reseller_id = ? AND status = ? AND deleted_at IS NULL", accountSiteID, constants.UserStatusActive)
	q := s.db.Where("site_id = ? AND code = ? AND frozen = ? AND user_id IN (?)", s.siteID, code, false, active)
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

func (s *Store) IsUsableAt(siteID, accountSiteID uint, code string) (bool, error) {
	scoped := Store{db: s.db, siteID: siteID}
	_, _, err := scoped.inviter(accountSiteID, code, false)
	if errors.Is(err, contract.ErrInvalidCode) {
		return false, nil
	}
	return err == nil, err
}

// Bind is called only during account creation. Snapshot the terms promised at registration.
func (s *Store) Bind(inviteeID, accountSiteID uint, code string, now time.Time) error {
	a, p, err := s.inviter(accountSiteID, code, true)
	if err != nil {
		return err
	}
	if inviteeID == 0 || a.UserID == inviteeID {
		return contract.ErrInvalidCode
	}
	return s.db.Create(&domain.Binding{SiteID: s.siteID, InviteeID: inviteeID, InviterID: a.UserID, RewardPercent: p.RewardPercent, HoldHours: p.HoldHours, CreatedAt: now}).Error
}

func (s *Store) Account(userID uint, create bool) (domain.Account, error) {
	var a domain.Account
	if userID == 0 {
		return a, contract.ErrAccountNotFound
	}
	for attempt := 0; attempt < 4; attempt++ {
		if err := s.db.Where("site_id = ? AND user_id = ?", s.siteID, userID).Limit(1).Find(&a).Error; err != nil {
			return a, err
		}
		if a.UserID != 0 || !create {
			return a, nil
		}
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return a, err
		}
		account := domain.Account{SiteID: s.siteID, UserID: userID, Code: base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:])}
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

func (s *Store) QuoteForSite(siteID, userID uint, totalCents int64) (contract.Quote, error) {
	scoped := Store{db: s.db, siteID: siteID}
	return scoped.Quote(userID, totalCents)
}

func (s *Store) Quote(userID uint, totalCents int64) (contract.Quote, error) {
	var q contract.Quote
	if userID == 0 || totalCents <= 0 {
		return q, nil
	}
	p, err := s.Policy()
	if err != nil || !p.Enabled {
		return q, err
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
	q.Available = a.Available
	q.MaxCoins = min(a.Available, domain.Portion(totalCents, p.RedeemPercent, 100))
	return q, nil
}
