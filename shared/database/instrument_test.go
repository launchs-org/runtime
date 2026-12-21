//go:build dbtest

package database

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/launchs-org/migration/testdb"
)

// TestInstrument_Spans は、DB への問い合わせが親の区間の中の区間になり、SQL の値が属性に入らないことを確かめる。
func TestInstrument_Spans(test *testing.T) {
	db, err := Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	meterProvider := metric.NewMeterProvider()
	if err := Instrument(db, tracerProvider, meterProvider); err != nil {
		test.Fatal(err)
	}

	ctx, parent := tracerProvider.Tracer("test").Start(test.Context(), "親")
	const secretValue = "secret-value-in-query"
	var got string
	if err := db.WithContext(ctx).Raw("SELECT ?::text", secretValue).Scan(&got).Error; err != nil {
		test.Fatal(err)
	}
	parent.End()

	var child sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() != "親" {
			child = span
		}
	}
	if child == nil {
		test.Fatal("DB への問い合わせの区間ができるはずでした")
	}
	if child.Parent().SpanID() != parent.SpanContext().SpanID() {
		test.Error("親の区間の中の区間になるはずでした")
	}
	for _, attribute := range child.Attributes() {
		if strings.Contains(attribute.Value.String(), secretValue) {
			test.Errorf("SQL の値が区間の属性に入りました: %v", attribute)
		}
	}
}

// TestInstrument_PoolMetrics は、接続の数と待ちのメトリクスが出ることを確かめる。
func TestInstrument_PoolMetrics(test *testing.T) {
	db, err := Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	reader := metric.NewManualReader()
	meterProvider := metric.NewMeterProvider(metric.WithReader(reader))
	if err := Instrument(db, sdktrace.NewTracerProvider(), meterProvider); err != nil {
		test.Fatal(err)
	}
	if err := db.WithContext(test.Context()).Exec("SELECT 1").Error; err != nil {
		test.Fatal(err)
	}

	names := collectMetricNames(test, reader)
	for _, want := range []string{"db.client.connection.count", "db.client.connection.wait_count", "db.client.connection.wait_time"} {
		if !names[want] {
			test.Errorf("メトリクス %s が出るはずが %v でした", want, names)
		}
	}
}

// collectMetricNames は、読み取り口から集めたメトリクスの名前の一覧を返す。
func collectMetricNames(test *testing.T, reader metric.Reader) map[string]bool {
	test.Helper()
	var collected metricdata.ResourceMetrics
	if err := reader.Collect(test.Context(), &collected); err != nil {
		test.Fatal(err)
	}
	names := map[string]bool{}
	for _, scope := range collected.ScopeMetrics {
		for _, found := range scope.Metrics {
			names[found.Name] = true
		}
	}
	return names
}

// leaderGaugeValue は、リーダーかどうかのメトリクスの今の値を読む。
func leaderGaugeValue(test *testing.T, reader metric.Reader) int64 {
	test.Helper()
	var collected metricdata.ResourceMetrics
	if err := reader.Collect(test.Context(), &collected); err != nil {
		test.Fatal(err)
	}
	for _, scope := range collected.ScopeMetrics {
		for _, found := range scope.Metrics {
			if gauge, ok := found.Data.(metricdata.Gauge[int64]); ok && found.Name == "launchs.leader.active" && len(gauge.DataPoints) == 1 {
				return gauge.DataPoints[0].Value
			}
		}
	}
	test.Fatal("launchs.leader.active のメトリクスが無い")
	return -1
}

// TestLeader_Observe は、リーダーの間だけ gauge が 1 になり、止まれば 0 に戻ることを確かめる。
func TestLeader_Observe(test *testing.T) {
	db, err := Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	leader, err := NewLeader(db, "observed", testLeaderOptions())
	if err != nil {
		test.Fatal(err)
	}
	reader := metric.NewManualReader()
	if err := leader.Observe(metric.NewMeterProvider(metric.WithReader(reader))); err != nil {
		test.Fatal(err)
	}
	if got := leaderGaugeValue(test, reader); got != 0 {
		test.Fatalf("始める前は 0 のはずが %d でした", got)
	}

	ctx, cancel := context.WithCancel(test.Context())
	became := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- leader.Run(ctx, func(leaderCtx context.Context) error {
			close(became)
			<-leaderCtx.Done()
			return nil
		})
	}()
	select {
	case <-became:
	case <-time.After(5 * time.Second):
		test.Fatal("リーダーになれませんでした")
	}
	if got := leaderGaugeValue(test, reader); got != 1 {
		test.Errorf("リーダーの間は 1 のはずが %d でした", got)
	}

	cancel()
	if err := <-done; err != nil {
		test.Fatal(err)
	}
	if got := leaderGaugeValue(test, reader); got != 0 {
		test.Errorf("止まった後は 0 のはずが %d でした", got)
	}
}
