package database

import (
	"context"
	"database/sql"
	"fmt"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
	"gorm.io/plugin/opentelemetry/tracing"
)

// Instrument は DB への問い合わせを計測する。
//
//   - 問い合わせごとに、親の区間の中の区間を作る。SQL の値(引数)は属性に入れない(秘密の値が入りうるため)。
//   - 接続の数と、接続を待った時間のメトリクスを出す。
//
// 接続先のアドレスを区間に入れないのは、接続文字列にパスワードが入りうるためではなく、
// 同じ DB への問い合わせを区別する必要が無いため。
func Instrument(db *gorm.DB, tracerProvider trace.TracerProvider, meterProvider metric.MeterProvider) error {
	plugin := tracing.NewPlugin(
		tracing.WithTracerProvider(tracerProvider),
		tracing.WithoutQueryVariables(),
		tracing.WithoutServerAddress(),
		// メトリクスは下で、接続の数と待ち時間だけを自分で出す
		tracing.WithoutMetrics(),
	)
	if err := db.Use(plugin); err != nil {
		return fmt.Errorf("DB の計測の登録: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("コネクションプールの取得: %w", err)
	}
	return registerPoolMetrics(sqlDB, meterProvider.Meter("launchs.database"))
}

// registerPoolMetrics は、コネクションプールの接続の数と、接続を待った回数と時間のメトリクスを登録する。
// 接続の待ちが増えるのは、DB かサービスが詰まっている印になる。
func registerPoolMetrics(sqlDB *sql.DB, meter metric.Meter) error {
	connections, err := meter.Int64ObservableGauge("db.client.connection.count",
		metric.WithDescription("コネクションプールの接続の数(state が idle か used)"))
	if err != nil {
		return fmt.Errorf("接続の数のメトリクスの作成: %w", err)
	}
	waitCount, err := meter.Int64ObservableCounter("db.client.connection.wait_count",
		metric.WithDescription("接続が空くのを待った回数"))
	if err != nil {
		return fmt.Errorf("接続の待ちの回数のメトリクスの作成: %w", err)
	}
	waitTime, err := meter.Float64ObservableCounter("db.client.connection.wait_time",
		metric.WithUnit("s"), metric.WithDescription("接続が空くのを待った時間の合計"))
	if err != nil {
		return fmt.Errorf("接続の待ち時間のメトリクスの作成: %w", err)
	}
	_, err = meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		stats := sqlDB.Stats()
		observer.ObserveInt64(connections, int64(stats.Idle), metric.WithAttributes(stateAttribute("idle")))
		observer.ObserveInt64(connections, int64(stats.InUse), metric.WithAttributes(stateAttribute("used")))
		observer.ObserveInt64(waitCount, stats.WaitCount)
		observer.ObserveFloat64(waitTime, stats.WaitDuration.Seconds())
		return nil
	}, connections, waitCount, waitTime)
	if err != nil {
		return fmt.Errorf("接続のメトリクスの登録: %w", err)
	}
	return nil
}
