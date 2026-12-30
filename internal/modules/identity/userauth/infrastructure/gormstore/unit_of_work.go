package gormstore

import (
	"context"
	"errors"
	"strings"
	"time"

	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	externalidentitystore "github.com/dujiao-next/internal/modules/identity/externalidentity/infrastructure/gormstore"
	invitecodestore "github.com/dujiao-next/internal/modules/identity/invitecode/infrastructure/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	referralcontract "github.com/dujiao-next/internal/modules/referral/contract"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UnitOfWork implements the cross-aggregate authentication transaction port.
type UnitOfWork struct {
	db        *gorm.DB
	referrals func(*gorm.DB, uint) referralcontract.Transaction
}

// New constructs an authentication unit of work.
func New(db *gorm.DB) *UnitOfWork {
	return &UnitOfWork{db: db}
}

func (u *UnitOfWork) WithReferrals(factory func(*gorm.DB, uint) referralcontract.Transaction) *UnitOfWork {
	u.referrals = factory
	return u
}

// WithinTransaction runs all authentication persistence operations on one
// connection and transaction.
func (u *UnitOfWork) WithinTransaction(ctx context.Context, fn func(userauthapp.AuthTransaction) error) error {
	if u == nil || u.db == nil {
		return errors.New("user auth unit of work is not configured")
	}
	if fn == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	const maxAttempts = 3
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		err = u.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(&transaction{db: tx, referrals: u.referrals})
		})
		if err == nil || !isRetryableTransactionError(err) || attempt == maxAttempts-1 {
			return err
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

func isRetryableTransactionError(err error) bool {
	if err == nil {
		return false
	}
	var postgresErr *pgconn.PgError
	if errors.As(err, &postgresErr) {
		return postgresErr.Code == "40001" || postgresErr.Code == "40P01"
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") ||
		strings.Contains(message, "database table is locked") ||
		strings.Contains(message, "database is deadlocked")
}

type transaction struct {
	db        *gorm.DB
	referrals func(*gorm.DB, uint) referralcontract.Transaction
}

func (t *transaction) GetUserByEmail(siteResellerID uint, email string) (*userdomain.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil, nil
	}
	var user userdomain.User
	err := t.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("site_reseller_id = ? AND email = ? AND deleted_at IS NULL", siteResellerID, email).
		First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (t *transaction) GetUserByIDForUpdate(userID uint) (*userdomain.User, error) {
	if userID == 0 {
		return nil, nil
	}
	var user userdomain.User
	err := t.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND deleted_at IS NULL", userID).
		First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (t *transaction) CreateUser(user *userdomain.User) error {
	if user == nil {
		return nil
	}
	return t.db.Create(user).Error
}

func (t *transaction) ConsumeInviteCode(code string, now time.Time) (uint, error) {
	return invitecodestore.Consume(t.db, code, now)
}

func (t *transaction) BindReferral(siteID, accountSiteID, inviteeID uint, code string, now time.Time) error {
	if t.referrals == nil {
		return referralcontract.ErrInvalidCode
	}
	return t.referrals(t.db, siteID).Bind(inviteeID, accountSiteID, code, now)
}

func (t *transaction) UpdateUser(user *userdomain.User) error {
	return userstore.New(t.db).Update(user)
}

func (t *transaction) GetIdentityByProviderUserID(siteResellerID uint, provider, providerUserID string) (*externalidentitydomain.Identity, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	providerUserID = strings.TrimSpace(providerUserID)
	if provider == "" || providerUserID == "" {
		return nil, nil
	}
	var identity externalidentitydomain.Identity
	err := t.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("site_reseller_id = ? AND provider = ? AND provider_user_id = ?", siteResellerID, provider, providerUserID).
		First(&identity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

func (t *transaction) GetIdentityByUserProvider(userID uint, provider string) (*externalidentitydomain.Identity, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if userID == 0 || provider == "" {
		return nil, nil
	}
	var identity externalidentitydomain.Identity
	err := t.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND provider = ?", userID, provider).
		Order("id ASC").
		First(&identity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

func (t *transaction) ListIdentitiesByUserID(userID uint) ([]externalidentitydomain.Identity, error) {
	if userID == 0 {
		return []externalidentitydomain.Identity{}, nil
	}
	var identities []externalidentitydomain.Identity
	err := t.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ?", userID).
		Order("id ASC").
		Find(&identities).Error
	return identities, err
}

func (t *transaction) CreateIdentity(identity *externalidentitydomain.Identity) error {
	return externalidentitystore.New(t.db).Create(identity)
}

func (t *transaction) UpdateIdentity(identity *externalidentitydomain.Identity) error {
	return externalidentitystore.New(t.db).Update(identity)
}

func (t *transaction) DeleteIdentityByID(identityID uint) error {
	if identityID == 0 {
		return nil
	}
	return t.db.Delete(&externalidentitydomain.Identity{}, identityID).Error
}

var _ userauthapp.AuthUnitOfWork = (*UnitOfWork)(nil)
var _ userauthapp.AuthTransaction = (*transaction)(nil)
