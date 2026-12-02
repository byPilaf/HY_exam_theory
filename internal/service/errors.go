package service

import (
	"errors"
	"time"
)

// TimeLayout 系统统一对外输出的时间格式（YYYY-MM-DD HH:mm:ss）。
const TimeLayout = "2006-01-02 15:04:05"

// FormatTime 将时间格式化为标准字符串，零值返回空串。
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(TimeLayout)
}

// BizError 表示面向调用方的明确业务错误，可附带底层原因与可选结构化数据。
type BizError struct {
	Message string // 面向前端展示的中文提示
	Err     error  // 可选底层错误（供日志或调试输出）
	Data    any    // 可选附加数据（例如 Excel 导入逐行错误明细）
}

// Error 实现 error 接口。
func (e *BizError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap 支持 errors.Is / errors.As 解包底层错误。
func (e *BizError) Unwrap() error {
	return e.Err
}

// NewBizError 构造纯业务提示错误。
func NewBizError(msg string) *BizError {
	return &BizError{Message: msg}
}

// WrapBizError 构造带底层原因的业务错误。
func WrapBizError(msg string, err error) *BizError {
	return &BizError{Message: msg, Err: err}
}

// NewBizDataError 构造带附加数据的业务错误。
func NewBizDataError(msg string, data any) *BizError {
	return &BizError{Message: msg, Data: data}
}

// AsBizError 尝试将任意错误提取为 *BizError。
func AsBizError(err error) (*BizError, bool) {
	var bizErr *BizError
	if errors.As(err, &bizErr) {
		return bizErr, true
	}
	return nil, false
}
