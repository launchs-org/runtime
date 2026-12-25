package service

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// IngestMetrics は、受け取りのメトリクスを OTel に出す(IngestObserver の実装)。
// ラベルは、捨てた理由(決まった値だけ)に限る。Tenant や Workload の ID は、数が多く保存先が重くなるので入れない。
type IngestMetrics struct {
	received      metric.Int64Counter
	dropped       metric.Int64Counter
	truncated     metric.Int64Counter
	writeFailures metric.Int64Counter
	writeDuration metric.Float64Histogram
	writeLag      metric.Float64Histogram
}

// NewIngestMetrics は、メトリクスを作る。prefix は名前の先頭で、ログとアクセスログを分ける(launchs.logger と launchs.logger.access)。
func NewIngestMetrics(meterProvider metric.MeterProvider, prefix string) (*IngestMetrics, error) {
	meter := meterProvider.Meter("launchs.logger")
	metrics := &IngestMetrics{}
	var err error
	if metrics.received, err = meter.Int64Counter(prefix+".lines.received", metric.WithDescription("受け取ったログの行数")); err != nil {
		return nil, fmt.Errorf("受け取った行数のメトリクスの作成: %w", err)
	}
	if metrics.dropped, err = meter.Int64Counter(prefix+".lines.dropped", metric.WithDescription("捨てたログの行数(理由ごと)")); err != nil {
		return nil, fmt.Errorf("捨てた行数のメトリクスの作成: %w", err)
	}
	if metrics.truncated, err = meter.Int64Counter(prefix+".lines.truncated", metric.WithDescription("長すぎて切ったログの行数")); err != nil {
		return nil, fmt.Errorf("切った行数のメトリクスの作成: %w", err)
	}
	if metrics.writeFailures, err = meter.Int64Counter(prefix+".write.failures", metric.WithDescription("書き込みに失敗した回数")); err != nil {
		return nil, fmt.Errorf("書き込みの失敗のメトリクスの作成: %w", err)
	}
	if metrics.writeDuration, err = meter.Float64Histogram(prefix+".write.duration", metric.WithUnit("s"), metric.WithDescription("1回の書き込みにかかった時間")); err != nil {
		return nil, fmt.Errorf("書き込みの時間のメトリクスの作成: %w", err)
	}
	if metrics.writeLag, err = meter.Float64Histogram(prefix+".write.lag", metric.WithUnit("s"), metric.WithDescription("書いた行のうち、いちばん古い行の時刻から書けるまでの遅れ")); err != nil {
		return nil, fmt.Errorf("書き込みの遅れのメトリクスの作成: %w", err)
	}
	return metrics, nil
}

// Received は、受け取った件数を数える。
func (metrics *IngestMetrics) Received(count int) {
	metrics.received.Add(context.Background(), int64(count))
}

// Dropped は、捨てた件数を、理由ごとに数える。
func (metrics *IngestMetrics) Dropped(reason string, count int) {
	metrics.dropped.Add(context.Background(), int64(count), metric.WithAttributes(attribute.String("reason", reason)))
}

// Truncated は、切った件数を数える。
func (metrics *IngestMetrics) Truncated(count int) {
	metrics.truncated.Add(context.Background(), int64(count))
}

// WriteFailed は、書き込みの失敗を数える。
func (metrics *IngestMetrics) WriteFailed() {
	metrics.writeFailures.Add(context.Background(), 1)
}

// Written は、書き込みにかかった時間と遅れを記録する。
func (metrics *IngestMetrics) Written(duration, lag time.Duration) {
	metrics.writeDuration.Record(context.Background(), duration.Seconds())
	metrics.writeLag.Record(context.Background(), lag.Seconds())
}
