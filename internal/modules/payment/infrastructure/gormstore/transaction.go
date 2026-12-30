package gormstore

import (
	"strings"

	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"

	"gorm.io/gorm"
)

type transaction struct {
	ordercontract.Transaction
	store *Store
}

var _ paymentcontract.Transaction = transaction{}

// UseTransaction 将调用方已打开的数据库事务适配为支付工作单元。
func UseTransaction(tx *gorm.DB, guestCredentialSecret string) paymentcontract.Transaction {
	if tx == nil {
		return nil
	}
	secret := strings.TrimSpace(guestCredentialSecret)
	if secret == "" {
		panic("payment transaction: guest credential secret is required")
	}
	return New(tx, secret).inTransaction(tx)
}

// WithOrderTransaction 复用订单工作单元的装配，使支付与下单使用相同的账本。
func (s *Store) WithOrderTransaction(factory func(*gorm.DB) ordercontract.Transaction) *Store {
	s.orders = factory
	return s
}

func (s *Store) inTransaction(tx *gorm.DB) paymentcontract.Transaction {
	bound := *s
	bound.db = tx
	if s.orders != nil {
		return transaction{Transaction: s.orders(tx), store: &bound}
	}
	return transaction{Transaction: ordergormstore.UseTransaction(tx, s.guestCredentialSecret), store: &bound}
}

func (tx transaction) Payments() paymentcontract.Store {
	return tx.store
}

func (tx transaction) PaymentChannels() paymentcontract.ChannelStore {
	return NewChannelStore(tx.store.db)
}

func (s *Store) WithinTransaction(fn func(paymentcontract.Transaction) error) error {
	if s == nil || s.db == nil || fn == nil {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return fn(s.inTransaction(tx))
	})
}
