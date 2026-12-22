// Package httpobserve は、HTTP の呼び出しの計測(区間、数、応答時間、エラーの数)を持つ。
// runner と logger が同じ計測を使えるよう、shared に置く。
package httpobserve

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// healthPath は、監視の対象から外すパス。ヘルスチェックは頻繁に呼ばれ、区間とログで埋まってしまうため。
const healthPath = "/healthz"

// unmatchedRoute は、どのパスのひな形にも当たらなかったときの、メトリクスと区間の route の値。
// 実際のパスをそのまま入れると、ID や任意の文字列でメトリクスの種類が際限なく増えてしまうため、固定の値にする。
const unmatchedRoute = "unmatched"

// Observer は API の呼び出しを計測する。1回の呼び出しごとに区間を作り、呼び出しの数、応答時間、エラーの数を記録する。
//
// メトリクスの route には、パスのひな形(`GET /api/v1/tenants/{id}` など)だけを入れる。
// Tenant や Workload の ID を入れると、メトリクスの種類が増えて保存先が重くなる。
type Observer struct {
	tracer   trace.Tracer
	requests metric.Int64Counter
	errors   metric.Int64Counter
	duration metric.Float64Histogram
	now      func() time.Time // 応答時間を測る時計(テストで決められるように外から渡す)
	// longLived は、長くつなぎ続ける呼び出し(ログの追尾など)かを返す。nil なら、どれも普通の呼び出し
	longLived func(*http.Request) bool
}

// Option は Observer の追加の設定。
type Option func(observer *Observer)

// WithLongLived は、longLived が true を返す呼び出しを、区間と応答時間の対象から外す。
// 何分も続く呼び出しを混ぜると応答時間が意味を持たなくなり、区間も終わらないまま溜まるため。
// 呼び出しの数、エラーの数、ログは残す。
func WithLongLived(longLived func(*http.Request) bool) Option {
	return func(observer *Observer) { observer.longLived = longLived }
}

// NewObserver は Observer を作る。scope は計測の範囲の名前(サービスごと)、now は応答時間を測る時計。
func NewObserver(scope string, tracerProvider trace.TracerProvider, meterProvider metric.MeterProvider, now func() time.Time, options ...Option) (*Observer, error) {
	meter := meterProvider.Meter(scope)
	requests, err := meter.Int64Counter("launchs.api.requests",
		metric.WithDescription("API の呼び出しの数(パスのひな形と HTTP の番号ごと)"))
	if err != nil {
		return nil, fmt.Errorf("呼び出しの数のメトリクスの作成: %w", err)
	}
	errorCount, err := meter.Int64Counter("launchs.api.errors",
		metric.WithDescription("エラーで終わった API の呼び出しの数(HTTP の番号が 400 以上)"))
	if err != nil {
		return nil, fmt.Errorf("エラーの数のメトリクスの作成: %w", err)
	}
	duration, err := meter.Float64Histogram("launchs.api.request.duration",
		metric.WithUnit("s"), metric.WithDescription("API の応答時間"))
	if err != nil {
		return nil, fmt.Errorf("応答時間のメトリクスの作成: %w", err)
	}
	observer := &Observer{
		tracer:   tracerProvider.Tracer(scope),
		requests: requests,
		errors:   errorCount,
		duration: duration,
		now:      now,
	}
	for _, option := range options {
		option(observer)
	}
	return observer, nil
}

// Wrap は next を計測つきの handler にして返す。
// 受け取った traceparent があれば、その続きの区間にする(PaaS のトレースとつなげるため)。
// 認証の前でも信用するのは、鍵の違いで断った呼び出しも、PaaS のトレースに残すため。形式が正しくない値は無視される。
// 相手が任意のトレースの ID を指定できる点は、dev-docs/specs/00b-observability.md の「リスクと注意」で受け入れた。
// 区間の属性とログには、メソッド、パスのひな形、番号だけを入れる。Authorization などのヘッダーと本文は入れない。
func (observer *Observer) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == healthPath {
			next.ServeHTTP(writer, request)
			return
		}
		ctx := propagation.TraceContext{}.Extract(request.Context(), propagation.HeaderCarrier(request.Header))
		longLived := observer.longLived != nil && observer.longLived(request)
		var span trace.Span // 長くつなぎ続ける呼び出しでは nil
		if !longLived {
			ctx, span = observer.tracer.Start(ctx, normalizeMethod(request.Method), trace.WithSpanKind(trace.SpanKindServer))
			defer span.End()
		}

		recorder := &statusRecorder{ResponseWriter: writer, status: http.StatusOK}
		started := observer.now()
		// ルーターは当たったパスのひな形を、渡された request の Pattern に書く。
		// context を付け替えた写しに書かれるので、読むのも同じ写しから行う
		observed := request.WithContext(ctx)

		// handler が panic で抜けても、呼び出しを記録に残す(net/http が接続を閉じるので、500 として数える)
		completed := false
		defer func() {
			status := recorder.status
			if !completed {
				status = http.StatusInternalServerError
			}
			observer.record(ctx, span, apiCall{
				method: normalizeMethod(request.Method), route: routeOf(observed),
				status: status, elapsed: observer.now().Sub(started),
			})
		}()
		next.ServeHTTP(recorder, observed)
		completed = true
	})
}

// apiCall は、計測する1回の API の呼び出しの結果。
type apiCall struct {
	method  string        // HTTP のメソッド
	route   string        // パスのひな形(実際の ID の入ったパスではない)
	status  int           // 応答の HTTP の番号
	elapsed time.Duration // 応答にかかった時間
}

// record は、1回の呼び出しの結果を、区間、メトリクス、ログに残す。
func (observer *Observer) record(ctx context.Context, span trace.Span, call apiCall) {
	attributes := []attribute.KeyValue{
		attribute.String("http.request.method", call.method),
		attribute.String("http.route", call.route),
		attribute.Int("http.response.status_code", call.status),
	}
	if span != nil {
		span.SetName(call.method + " " + call.route)
		span.SetAttributes(attributes...)
		if call.status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, http.StatusText(call.status))
		}
	}

	options := metric.WithAttributes(attributes...)
	observer.requests.Add(ctx, 1, options)
	if span != nil {
		observer.duration.Record(ctx, call.elapsed.Seconds(), options)
	}
	if call.status >= http.StatusBadRequest {
		observer.errors.Add(ctx, 1, options)
	}
	slog.InfoContext(ctx, "API を処理しました",
		"method", call.method, "route", call.route, "status", call.status, "duration_ms", call.elapsed.Milliseconds())
}

// normalizeMethod は、HTTP のメソッドを、知っているものだけにそろえる。
// 認証の前の相手も任意の文字列をメソッドとして送れるので、そのまま属性にすると、
// メトリクスの種類が送った分だけ増える。知らないものは固定の値(_OTHER)にまとめる。
func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return method
	default:
		return "_OTHER"
	}
}

// routeOf は、当たったパスのひな形を返す。どれにも当たらなければ固定の値を返す。
func routeOf(request *http.Request) string {
	// 知らないパスは "/" のひな形(404 を返す手)に当たるので、実際のパスを入れずに固定の値にする
	if request.Pattern == "" || request.Pattern == "/" {
		return unmatchedRoute
	}
	return request.Pattern
}

// statusRecorder は、応答の HTTP の番号を覚えておく。計測のために、あとで読むだけで、応答の中身は変えない。
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader は、番号を覚えてから、元の ResponseWriter に渡す。
func (recorder *statusRecorder) WriteHeader(status int) {
	recorder.status = status
	recorder.ResponseWriter.WriteHeader(status)
}

// Unwrap は、元の ResponseWriter を返す(http.ResponseController が Flush などを使えるようにするため)。
func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}
