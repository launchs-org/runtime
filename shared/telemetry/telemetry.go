// Package telemetry は、全サービスの監視(OpenTelemetry のトレース、メトリクス、ログ)の初期化を持つ。
//
// コードは OTel の SDK だけで書き、送り先は OTel の標準の環境変数(OTEL_EXPORTER_OTLP_ENDPOINT など)で決める。
// 送り先が無ければ OTLP では送らず、ログは標準出力の JSON だけにする。
// 部品どうしは、グローバルな提供者(otel.SetTracerProvider)を通さず、受け取った提供者を引数で渡し合う。
package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Telemetry は、サービス1つ分の監視の部品(トレース、メトリクス、ログの提供者)。
type Telemetry struct {
	serviceName    string
	otlpEnabled    bool
	tracerProvider *sdktrace.TracerProvider
	meterProvider  *sdkmetric.MeterProvider
	loggerProvider *sdklog.LoggerProvider // OTLP で送らないときは nil
	logger         *slog.Logger
}

// Setup は監視の部品を作る。
//
// 送り先が無くても、区間は作る(ログに trace_id を入れるため)。送り先があるときだけ、OTLP の送り手を足す。
// 送り手は最初の送信まで接続しないので、送り先が落ちていても Setup は成功し、サービスは起動できる。
// logOutput はログの JSON の出力先(本番は標準出力)。
func Setup(ctx context.Context, config Config, logOutput io.Writer) (*Telemetry, error) {
	instanceID, err := newInstanceID()
	if err != nil {
		return nil, err
	}
	// 環境変数 OTEL_SERVICE_NAME と OTEL_RESOURCE_ATTRIBUTES が、渡された名前より優先される
	res, err := resource.New(ctx,
		resource.WithAttributes(serviceNameAttribute(config.ServiceName), instanceIDAttribute(instanceID)),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, fmt.Errorf("監視の対象の情報の作成: %w", err)
	}

	telemetry := &Telemetry{serviceName: config.ServiceName, otlpEnabled: config.OTLPEnabled}
	traceOptions := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	metricOptions := []sdkmetric.Option{sdkmetric.WithResource(res)}
	handlers := []slog.Handler{traceHandler{next: slog.NewJSONHandler(logOutput, nil)}}

	if config.OTLPEnabled {
		traceExporter, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("トレースの送り手の作成: %w", err)
		}
		metricExporter, err := otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("メトリクスの送り手の作成: %w", err)
		}
		logExporter, err := otlploghttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("ログの送り手の作成: %w", err)
		}
		traceOptions = append(traceOptions, sdktrace.WithBatcher(traceExporter))
		metricOptions = append(metricOptions, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter)))
		telemetry.loggerProvider = sdklog.NewLoggerProvider(
			sdklog.WithResource(res),
			sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)),
		)
		handlers = append(handlers, otelslog.NewHandler(config.ServiceName, otelslog.WithLoggerProvider(telemetry.loggerProvider)))
	}

	telemetry.tracerProvider = sdktrace.NewTracerProvider(traceOptions...)
	telemetry.meterProvider = sdkmetric.NewMeterProvider(metricOptions...)
	telemetry.logger = slog.New(slog.NewMultiHandler(handlers...))
	return telemetry, nil
}

// newInstanceID は、このプロセスを区別する ID を作る。
// reconciler と watcher は複数台で動かすので、台ごとにメトリクスの系列を分けないと、
// リーダーの gauge(1 と 0)が同じ系列に重なり、どの台がリーダーかが見えなくなる。
func newInstanceID() (string, error) {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("インスタンスの ID の作成: %w", err)
	}
	return hex.EncodeToString(buffer), nil
}

// OTLPEnabled は、OTLP でも送っているか(送り先があるか)を返す。
func (telemetry *Telemetry) OTLPEnabled() bool {
	return telemetry.otlpEnabled
}

// TracerProvider はトレースの提供者を返す。
func (telemetry *Telemetry) TracerProvider() trace.TracerProvider {
	return telemetry.tracerProvider
}

// MeterProvider はメトリクスの提供者を返す。
func (telemetry *Telemetry) MeterProvider() metric.MeterProvider {
	return telemetry.meterProvider
}

// Logger は、標準出力の JSON(区間の中なら trace_id 付き)と、送り先があれば OTLP にも出すロガーを返す。
func (telemetry *Telemetry) Logger() *slog.Logger {
	return telemetry.logger
}

// shutdownTimeout は、止めるときに溜まったものを送り切るのを待つ上限。
// 送り先が落ちていても、サービスの停止を長く遅らせないための値。
const shutdownTimeout = 5 * time.Second

// Close は、時間の上限(shutdownTimeout)つきで Shutdown する。
// 止める処理の中で呼ぶためのもので、送り切れなくてもサービスは止める(失敗はログに残す)。
func (telemetry *Telemetry) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := telemetry.Shutdown(ctx); err != nil {
		slog.WarnContext(ctx, "監視のデータを送り切れませんでした", "error", err)
	}
}

// Shutdown は、溜まったトレース、メトリクス、ログを送り切ってから止める。
// 時間の上限は ctx で決める。送り先が落ちていると送り切れないが、ctx が終われば戻る。
func (telemetry *Telemetry) Shutdown(ctx context.Context) error {
	errs := []error{
		telemetry.tracerProvider.Shutdown(ctx),
		telemetry.meterProvider.Shutdown(ctx),
	}
	if telemetry.loggerProvider != nil {
		errs = append(errs, telemetry.loggerProvider.Shutdown(ctx))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("監視の送り切り: %w", err)
	}
	return nil
}
