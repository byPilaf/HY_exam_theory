package idgen

import (
	"testing"

	"github.com/google/uuid"
)

func TestNewReturnsMonotonicUUIDv7(t *testing.T) {
	const count = 200
	prev := ""
	for i := 0; i < count; i++ {
		raw := New()
		parsed, err := uuid.Parse(raw)
		if err != nil {
			t.Fatalf("第 %d 次生成的 UUID 无效 (%q): %v", i, raw, err)
		}
		if parsed.Version() != 7 {
			t.Fatalf("期望 UUID 版本为 7，实际为 %d (%s)", parsed.Version(), raw)
		}
		if prev != "" && raw <= prev {
			t.Fatalf("UUID v7 未保持严格单调递增: prev=%s, curr=%s", prev, raw)
		}
		prev = raw
	}
}
