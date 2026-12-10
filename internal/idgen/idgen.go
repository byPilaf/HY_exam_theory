package idgen

import "github.com/google/uuid"

// New 生成按时间单调递增的 UUID v7 字符串，用于数据库主键以减少 B-Tree 索引页分裂。
// 极端情况下若系统熵源异常导致 v7 生成失败，则自动回退为 UUID v4，保证不返回空值。
func New() string {
	u, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return u.String()
}
