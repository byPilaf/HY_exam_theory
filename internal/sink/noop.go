package sink

import (
	"context"

	"exam-theory/internal/port"
)

// NoopResultSink 独立模式默认实现：交卷/作废成绩仅保留在本系统，不向外推送。
type NoopResultSink struct{}

// NewNoopResultSink 创建空操作成绩通知器。
func NewNoopResultSink() *NoopResultSink {
	return &NoopResultSink{}
}

// PublishAttemptResult 独立模式下不执行外部回调，直接返回 nil。
func (s *NoopResultSink) PublishAttemptResult(_ context.Context, _ port.AttemptResultEvent) error {
	return nil
}
