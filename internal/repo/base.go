package repo

import (
	"context"

	"exam-theory/internal/db"

	"gorm.io/gorm"
)

// BaseRepo 所有 Repository 嵌入此结构体，统一从 ctx 透明获取事务或普通连接。
type BaseRepo struct {
	base *gorm.DB
}

func NewBaseRepo(base *gorm.DB) BaseRepo {
	return BaseRepo{base: base}
}

func (r BaseRepo) DB(ctx context.Context) *gorm.DB {
	return db.FromContext(ctx, r.base)
}

// PageQuery 通用分页入参。
type PageQuery struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

func (p PageQuery) Normalize() (page, size, offset int) {
	page = p.Page
	if page <= 0 {
		page = 1
	}
	size = p.PageSize
	if size <= 0 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	return page, size, (page - 1) * size
}

// PageResult 通用分页返回。
type PageResult[T any] struct {
	List     []T   `json:"list"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}
