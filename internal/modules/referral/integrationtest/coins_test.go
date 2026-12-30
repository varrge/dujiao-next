package integrationtest

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	"github.com/dujiao-next/internal/modules/referral/application"
	"github.com/dujiao-next/internal/modules/referral/contract"
	"github.com/dujiao-next/internal/modules/referral/domain"
	"github.com/dujiao-next/internal/modules/referral/infrastructure/gormstore"
	"github.com/glebarez/sqlite"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func referralDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	var db *gorm.DB
	var err error
	if dsn == "" {
		db, err = gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
		require.NoError(t, err)
		conn, err := db.DB()
		require.NoError(t, err)
		conn.SetMaxOpenConns(1)
		t.Cleanup(func() { conn.Close() })
	} else {
		// Separate search_path per test, including every connection used concurrently.
		cfg, err := pgx.ParseConfig(dsn)
		require.NoError(t, err)
		schema := fmt.Sprintf("referral_test_%d", time.Now().UnixNano())
		cfg.RuntimeParams["search_path"] = schema
		conn := stdlib.OpenDB(*cfg)
		db, err = gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
		require.NoError(t, err)
		require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
		t.Cleanup(func() {
			defer conn.Close()
			require.NoError(t, db.Exec("DROP SCHEMA "+schema+" CASCADE").Error)
		})
	}
	require.NoError(t, db.AutoMigrate(&userdomain.User{}, &domain.Account{}, &domain.Binding{}, &domain.Policy{}, &domain.Entry{}, &domain.Reservation{}))
	require.NoError(t, db.Create(&userdomain.User{ID: 1, Email: "inviter@example.test", Status: "active"}).Error)
	return db
}

func transaction(db *gorm.DB, fn func(*gormstore.Store) error) error {
	return db.Transaction(func(tx *gorm.DB) error { return fn(gormstore.New(tx)) })
}

func invite(t *testing.T, db *gorm.DB, inviter, invitee uint, now time.Time) {
	t.Helper()
	a, err := gormstore.New(db).Account(inviter, true)
	require.NoError(t, err)
	require.NoError(t, transaction(db, func(s *gormstore.Store) error { return s.Bind(invitee, 0, a.Code, now) }))
}

func check(t *testing.T, s *gormstore.Store, id uint, pending, available, locked, debt int64) {
	t.Helper()
	a, err := s.Account(id, false)
	require.NoError(t, err)
	require.Equal(t, []int64{pending, available, locked, debt}, []int64{a.Pending, a.Available, a.Locked, a.Debt})
}

func TestReferralBalances(t *testing.T) {
	for _, dialect := range []string{"sqlite", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var dsn string
			if dialect == "postgres" {
				dsn = os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not set")
				}
			}
			for _, test := range []struct {
				name string
				run  func(*testing.T, *gorm.DB)
			}{
				{"lifecycle", lifecycle},
				{"siteIsolation", siteIsolation},
				{"concurrent", concurrent},
				{"policy", policy},
				{"combined", combined},
				{"refundDuringSettlement", refundDuringSettlement},
			} {
				t.Run(test.name, func(t *testing.T) {
					db := referralDB(t, dsn)
					p := domain.DefaultPolicy()
					p.Enabled = true
					require.NoError(t, gormstore.New(db).SetPolicy(p))
					test.run(t, db)
				})
			}
		})
	}
}

func lifecycle(t *testing.T, db *gorm.DB) {
	s := gormstore.New(db)
	now := time.Now()
	invite(t, db, 1, 2, now)
	stop := errors.New("rollback")
	require.ErrorIs(t, transaction(db, func(tx *gormstore.Store) error {
		if _, err := tx.Paid(2, 8, 20000, 0, now); err != nil {
			return err
		}
		return stop
	}), stop)
	check(t, s, 1, 0, 0, 0, 0)
	for _, order := range []uint{10, 10, 11} {
		require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
			first, err := tx.Paid(2, order, 10000, 0, now)
			require.Equal(t, order == 10, first)
			return err
		}))
	}
	check(t, s, 1, 500, 0, 0, 0)
	require.NoError(t, s.SettleDue(0, now.Add(24*time.Hour-time.Second)))
	check(t, s, 1, 500, 0, 0, 0)
	for range 2 {
		require.NoError(t, s.SettleDue(0, now.Add(24*time.Hour).In(time.FixedZone("UTC-8", -8*3600))))
	}
	check(t, s, 1, 0, 500, 0, 0)
	q, err := s.Quote(1, 1000)
	require.NoError(t, err)
	require.Equal(t, contract.Quote{Available: 500, MaxCoins: 200}, q)
	check(t, s, 1, 0, 500, 0, 0)
	for range 2 {
		require.NoError(t, transaction(db, func(tx *gormstore.Store) error { return tx.LockCoins(1, 20, 500, now) }))
		check(t, s, 1, 0, 0, 500, 0)
		require.NoError(t, transaction(db, func(tx *gormstore.Store) error { return tx.ReleaseCoins(1, 20, 500, now) }))
		check(t, s, 1, 0, 500, 0, 0)
	}
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		if err := tx.LockCoins(1, 20, 500, now); err != nil {
			return err
		}
		_, err := tx.Paid(1, 20, 2500, 500, now)
		return err
	}))
	check(t, s, 1, 0, 0, 0, 0)
	for _, amount := range []int64{4000, 4000, 10000} {
		require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
			_, err := tx.Refund(2, 10, uint(amount), 10000, amount, 0, now)
			return err
		}))
		check(t, s, 1, 0, 0, 0, amount/20)
	}
	for i, amount := range []int64{833, 1666, 2500, 2500} {
		require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
			returned, err := tx.Refund(1, 20, uint(i+1), 2500, amount, 500, now)
			require.Equal(t, []int64{166, 333, 500, 500}[i], returned)
			return err
		}))
		check(t, s, 1, 0, 0, 0, 500-amount/5)
	}
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		first, err := tx.Paid(2, 11, 10000, 0, now)
		require.False(t, first)
		return err
	}))
	d, err := application.Summary(s, contract.Filter{UserID: 1, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, "reversed", d.Invitations[0].Status)
	require.EqualValues(t, 1, d.PaidCount)
	require.EqualValues(t, 0, d.TotalEarned)
}

func concurrent(t *testing.T, db *gorm.DB) {
	s := gormstore.New(db)
	now := time.Now()
	invite(t, db, 1, 2, now)
	var wg sync.WaitGroup
	var first [2]bool
	var errs [2]error
	run := func(fn func(int) error) {
		for i := range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = fn(i) }()
		}
		wg.Wait()
	}
	run(func(i int) error {
		return transaction(db, func(tx *gormstore.Store) error {
			var err error
			first[i], err = tx.Paid(2, uint(21+i), 10000, 0, now)
			return err
		})
	})
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.NotEqual(t, first[0], first[1])
	run(func(_ int) error { return s.SettleDue(1, now.Add(25*time.Hour)) })
	for _, err := range errs {
		require.NoError(t, err)
	}
	check(t, s, 1, 0, 500, 0, 0)
	run(func(i int) error {
		return transaction(db, func(tx *gormstore.Store) error { return tx.LockCoins(1, uint(31+i), 500, now) })
	})
	require.NotEqual(t, errs[0] == nil, errs[1] == nil)
	require.ErrorIs(t, errors.Join(errs[:]...), contract.ErrCoinsChanged)
	check(t, s, 1, 0, 0, 500, 0)
}

func policy(t *testing.T, db *gorm.DB) {
	s := gormstore.New(db)
	now := time.Now()
	invite(t, db, 1, 2, now)
	a, err := s.Account(1, false)
	require.NoError(t, err)
	require.ErrorIs(t, s.Bind(1, 0, a.Code, now), contract.ErrInvalidCode)
	require.NoError(t, s.SetFrozen(1, 77, true, "hold for review"))
	require.ErrorIs(t, s.Bind(3, 0, a.Code, now), contract.ErrInvalidCode)
	accounts, total, err := s.Accounts(contract.Filter{Page: 1, PageSize: 20, ReviewOnly: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.EqualValues(t, 1, accounts[0].RecentInvites)
	require.NoError(t, s.SetFrozen(1, 77, false, "reviewed"))
	p := domain.DefaultPolicy()
	p.Enabled = false
	p.RewardPercent = 10
	p.HoldHours = 0
	require.NoError(t, s.SetPolicy(p))
	require.ErrorIs(t, s.Bind(3, 0, a.Code, now), contract.ErrInvalidCode)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		_, err := tx.Paid(2, 1, 1999, 0, now)
		return err
	}))
	check(t, s, 1, 0, 0, 0, 0)
	_, err = application.Summary(s, contract.Filter{UserID: 1, Page: 1, PageSize: 20})
	require.ErrorIs(t, err, contract.ErrDisabled)
	p.Enabled = true
	require.NoError(t, s.SetPolicy(p))
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		first, err := tx.Paid(2, 3, 1999, 0, now)
		require.False(t, first)
		return err
	}))
	d, err := application.Summary(s, contract.Filter{UserID: 1, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, "skipped", d.Invitations[0].Status)
	require.Empty(t, d.Ledger)
	invite(t, db, 1, 3, now)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error { _, err := tx.Paid(3, 2, 1000, 0, now); return err }))
	check(t, s, 1, 0, 100, 0, 0)
	require.NoError(t, s.SettleDue(0, now.Add(24*time.Hour).In(time.FixedZone("UTC-8", -8*3600))))
	check(t, s, 1, 0, 100, 0, 0)
}

func combined(t *testing.T, db *gorm.DB) {
	s := gormstore.New(db)
	now := time.Now()
	require.NoError(t, db.Create(&userdomain.User{ID: 2, Email: "b@example.test", Status: "active"}).Error)
	invite(t, db, 1, 2, now)
	invite(t, db, 2, 3, now)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error { _, err := tx.Paid(3, 3, 10000, 0, now); return err }))
	require.NoError(t, s.SettleDue(0, now.Add(24*time.Hour).In(time.FixedZone("UTC-8", -8*3600))))
	check(t, s, 1, 0, 0, 0, 0)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		if err := tx.LockCoins(2, 2, 500, now); err != nil {
			return err
		}
		_, err := tx.Paid(2, 2, 2500, 500, now)
		return err
	}))
	check(t, s, 1, 125, 0, 0, 0)
	for range 2 {
		require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
			_, err := tx.Refund(2, 2, 1, 2500, 1250, 500, now)
			return err
		}))
	}
	check(t, s, 1, 62, 0, 0, 0)
	check(t, s, 2, 0, 250, 0, 0)
}

// A refund racing the due task must have the same result whichever commits first.
func refundDuringSettlement(t *testing.T, db *gorm.DB) {
	now := time.Now()
	s := gormstore.New(db)
	invite(t, db, 1, 2, now)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		_, err := tx.Paid(2, 11, 10000, 0, now)
		return err
	}))
	due := now.Add(25 * time.Hour)
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		results <- s.SettleDue(1, due)
	}()
	go func() {
		<-start
		results <- transaction(db, func(tx *gormstore.Store) error {
			_, err := tx.Refund(2, 11, 3, 10000, 4000, 0, due)
			return err
		})
	}()
	close(start)
	first, second := <-results, <-results
	require.NoError(t, errors.Join(first, second))
	check(t, s, 1, 0, 300, 0, 0)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		return tx.LockCoins(1, 12, 300, due)
	}))
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		_, err := tx.Refund(2, 11, 4, 10000, 10000, 0, due)
		return err
	}))
	check(t, s, 1, 0, 0, 300, 300)
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		return tx.ReleaseCoins(1, 12, 300, due)
	}))
	check(t, s, 1, 0, 0, 0, 0)
}

// 共享账号在每个域名独立计奖、锁币、冻结；关闭活动不能影响已有订单的解锁和退款。
func siteIsolation(t *testing.T, db *gorm.DB) {
	main := gormstore.New(db)
	site := main.ForSite(7)
	now := time.Now()
	p, err := site.Policy()
	require.NoError(t, err)
	require.False(t, p.Enabled)
	p.Enabled, p.RewardPercent = true, 10
	require.NoError(t, site.SetPolicy(p))
	a, err := site.Account(1, true)
	require.NoError(t, err)
	other, err := main.Account(1, true)
	require.NoError(t, err)
	require.NotEqual(t, a.Code, other.Code)
	inSite := func(fn func(contract.Transaction) error) error {
		return db.Transaction(func(tx *gorm.DB) error { return fn(gormstore.UseTransaction(tx, 7)) })
	}
	require.ErrorIs(t, inSite(func(tx contract.Transaction) error { return tx.Bind(2, 0, other.Code, now) }), contract.ErrInvalidCode)
	require.NoError(t, inSite(func(tx contract.Transaction) error { return tx.Bind(2, 0, a.Code, now) }))
	require.NoError(t, transaction(db, func(tx *gormstore.Store) error {
		first, err := tx.Paid(2, 11, 10000, 0, now)
		require.False(t, first)
		return err
	}))
	require.NoError(t, inSite(func(tx contract.Transaction) error {
		first, err := tx.Paid(2, 12, 10000, 0, now)
		require.True(t, first)
		return err
	}))
	require.NoError(t, main.SetFrozen(1, 99, true, "main only"))
	require.NoError(t, main.SettleDue(1, now.Add(25*time.Hour)))
	a, err = site.Account(1, false)
	require.NoError(t, err)
	require.False(t, a.Frozen)
	require.EqualValues(t, 1000, a.Pending)
	p.Enabled = false
	require.NoError(t, site.SetPolicy(p))
	require.NoError(t, main.SettleDue(0, now.Add(25*time.Hour)))
	a, err = site.Account(1, false)
	require.NoError(t, err)
	require.EqualValues(t, 1000, a.Pending)
	p.Enabled = true
	require.NoError(t, site.SetPolicy(p))
	require.NoError(t, main.SettleDue(0, now.Add(25*time.Hour)))
	q, err := main.QuoteForSite(7, 1, 10000)
	require.NoError(t, err)
	require.EqualValues(t, 1000, q.MaxCoins)
	require.NoError(t, inSite(func(tx contract.Transaction) error { return tx.LockCoins(1, 13, 400, now) }))
	require.ErrorIs(t, transaction(db, func(tx *gormstore.Store) error { return tx.ReleaseCoins(1, 13, 400, now) }), contract.ErrCoinsChanged)
	p.Enabled = false
	require.NoError(t, site.SetPolicy(p))
	require.ErrorIs(t, inSite(func(tx contract.Transaction) error { return tx.LockCoins(1, 14, 100, now) }), contract.ErrCoinsChanged)
	require.NoError(t, inSite(func(tx contract.Transaction) error { return tx.ReleaseCoins(1, 13, 400, now) }))
	require.NoError(t, inSite(func(tx contract.Transaction) error {
		_, err := tx.Refund(2, 12, 1, 10000, 5000, 0, now)
		return err
	}))
	a, err = site.Account(1, false)
	require.NoError(t, err)
	require.EqualValues(t, 500, a.Available)
	require.Zero(t, a.Locked)
	check(t, main, 1, 0, 0, 0, 0)
}
