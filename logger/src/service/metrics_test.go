package service

import (
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// TestIngestMetrics は、受け取りのメトリクスが、決めた名前で、捨てた理由だけをラベルにして出ることを確かめる。
func TestIngestMetrics_Record(test *testing.T) {
	reader := sdkmetric.NewManualReader()
	metrics, err := NewIngestMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), "launchs.logger")
	if err != nil {
		test.Fatal(err)
	}
	metrics.Received(5)
	metrics.Dropped("too_old", 2)
	metrics.Truncated(1)
	metrics.WriteFailed()
	metrics.Written(time.Second, 3*time.Second)

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(test.Context(), &collected); err != nil {
		test.Fatal(err)
	}
	found := map[string]bool{}
	for _, scope := range collected.ScopeMetrics {
		for _, metric := range scope.Metrics {
			found[metric.Name] = true
			if metric.Name != "launchs.logger.lines.dropped" {
				continue
			}
			sum, ok := metric.Data.(metricdata.Sum[int64])
			if !ok || len(sum.DataPoints) != 1 {
				test.Fatalf("捨てた行数は 1 点の合計のはずが %v でした", metric.Data)
			}
			point := sum.DataPoints[0]
			reason, _ := point.Attributes.Value("reason")
			if point.Value != 2 || reason.AsString() != "too_old" || point.Attributes.Len() != 1 {
				test.Errorf("値かラベルが違います: %+v", point)
			}
		}
	}
	for _, name := range []string{
		"launchs.logger.lines.received", "launchs.logger.lines.dropped", "launchs.logger.lines.truncated",
		"launchs.logger.write.failures", "launchs.logger.write.duration", "launchs.logger.write.lag",
	} {
		if !found[name] {
			test.Errorf("メトリクス %s が出ていません", name)
		}
	}
}
