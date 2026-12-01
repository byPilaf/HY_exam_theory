package sink

import (
	"context"

	"exam-theory/internal/port"
)

// NoopResultSink 独立模式默认实现：交卷/作废成绩仅保留在本系统，不向外推送。
type NoopResultSink struct{}

func NewNoopResultSink() *NoopResultSink {
	return &NoopResultSink{}
}

func (s *NoopResultSink) PublishAttemptResult(_ context.Context, _ port.AttemptResultEvent) error {
	return nil
}
