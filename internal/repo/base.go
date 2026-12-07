package repo

import (
	"context"
	"strings"

	"exam-theory/internal/db"

	"gorm.io/gorm"
)

// BaseRepo 所有 Repository 嵌入此结构体，统一从 ctx 透明获取事务或普通连接。
type BaseRepo struct {
	base *gorm.DB // 基础数据库连接实例
}

// NewBaseRepo 创建基础 Repository。
func NewBaseRepo(base *gorm.DB) BaseRepo {
	return BaseRepo{base: base}
}

// DB 返回绑定了 ctx（及其中可能存在的事务）的 *gorm.DB。
func (r BaseRepo) DB(ctx context.Context) *gorm.DB {
	return db.FromContext(ctx, r.base)
}

// PageQuery 通用分页入参。
type PageQuery struct {
	Page     int `json:"page"`      // 页码（从 1 开始）
	PageSize int `json:"page_size"` // 每页条数（默认 20，最大 200）
}

// Normalize 规范化页码与每页条数，并计算数据库查询偏移量 offset。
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

// PageResult 通用分页返回结构。
type PageResult[T any] struct {
	List     []T   `json:"list"`      // 当前页数据列表
	Total    int64 `json:"total"`     // 总记录数
	Page     int   `json:"page"`      // 当前页码
	PageSize int   `json:"page_size"` // 每页条数
}

// LikePattern 构造跨库兼容的模糊查询匹配模式（配合 SQL `LIKE ? ESCAPE '!'` 使用），
// 防止用户输入 `%`、`_`、`!` 通配符导致意外全表匹配。
func LikePattern(keyword string) string {
	s := strings.ToLower(strings.TrimSpace(keyword))
	s = strings.ReplaceAll(s, "!", "!!")
	s = strings.ReplaceAll(s, "%", "!%")
	s = strings.ReplaceAll(s, "_", "!_")
	return "%" + s + "%"
}

// ChunkStrings 将字符串切片按指定批大小分片，避免大批量 IN 查询触及参数上限。
func ChunkStrings(items []string, chunkSize int) [][]string {
	if len(items) == 0 {
		return nil
	}
	if chunkSize <= 0 {
		chunkSize = 500
	}
	chunks := make([][]string, 0, (len(items)+chunkSize-1)/chunkSize)
	for start := 0; start < len(items); start += chunkSize {
		end := start + chunkSize
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[start:end])
	}
	return chunks
}
