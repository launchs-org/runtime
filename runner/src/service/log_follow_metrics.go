package service

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/metric"
)

// FollowMetrics は、ログの追尾の数と時間を記録する。
// 追尾は長く続くので、API の応答時間とは別にする。
type FollowMetrics struct {
	connected metric.Int64UpDownCounter
	duration  metric.Float64Histogram
}

// NewFollowMetrics は FollowMetrics を作る。
func NewFollowMetrics(meter metric.Meter) (*FollowMetrics, error) {
	connected, err := meter.Int64UpDownCounter("launchs.log.follows",
		metric.WithDescription("つながっているログの追尾の数"))
	if err != nil {
		return nil, fmt.Errorf("追尾の数のメトリクスの作成: %w", err)
	}
	duration, err := meter.Float64Histogram("launchs.log.follow.duration",
		metric.WithUnit("s"), metric.WithDescription("ログの追尾をつないでいた時間"))
	if err != nil {
		return nil, fmt.Errorf("追尾の時間のメトリクスの作成: %w", err)
	}
	return &FollowMetrics{connected: connected, duration: duration}, nil
}

// opened は、追尾が始まったことを記録する。
func (metrics *FollowMetrics) opened(ctx context.Context) {
	metrics.connected.Add(ctx, 1)
}

// closed は、追尾が終わったことと、つないでいた時間を記録する。
func (metrics *FollowMetrics) closed(ctx context.Context, elapsed time.Duration) {
	metrics.connected.Add(ctx, -1)
	metrics.duration.Record(ctx, elapsed.Seconds())
}
