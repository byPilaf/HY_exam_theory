package db

import (
	"context"

	"gorm.io/gorm"
)

type txContextKey struct{}

// TxManager 统一事务管理接口，Service 层无需感知 *gorm.DB。
type TxManager interface {
	// InTx 在单个数据库事务内执行 fn，返回非 nil 错误时自动回滚。
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// GormTxManager 基于 GORM v2 的 Context 事务透传实现。
type GormTxManager struct {
	db *gorm.DB // 底层 GORM 连接实例
}

// NewTxManager 创建事务管理器实例。
func NewTxManager(db *gorm.DB) *GormTxManager {
	return &GormTxManager{db: db}
}

// InTx 在事务内执行 fn；若 ctx 已携带事务则直接复用，不额外开启 SAVEPOINT。
func (m *GormTxManager) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txContextKey{}, tx))
	})
}

// FromContext 从 ctx 取出当前事务连接；若不在事务中则返回 baseDB.WithContext(ctx)。
func FromContext(ctx context.Context, baseDB *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok && tx != nil {
		return tx.WithContext(ctx)
	}
	return baseDB.WithContext(ctx)
}
