package telemetry

import (
	"context"
	"testing"
	"time"
)

// contextWithTimeout は、テストの context に時間の上限を付ける。
func contextWithTimeout(test *testing.T, timeout time.Duration) (context.Context, context.CancelFunc) {
	test.Helper()
	return context.WithTimeout(test.Context(), timeout)
}
