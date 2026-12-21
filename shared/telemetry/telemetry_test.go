package telemetry

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// clearEndpoints は、OTLP の送り先の環境変数をすべて空にする(実行する環境の設定に影響されないため)。
func clearEndpoints(test *testing.T) {
	test.Helper()
	for _, name := range otlpEndpointVariables() {
		test.Setenv(name, "")
	}
	test.Setenv("OTEL_SERVICE_NAME", "")
	test.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
}

func TestLoadConfig_Endpoint(test *testing.T) {
	cases := []struct {
		name     string
		variable string
		want     bool
	}{
		{"送り先が1つも無ければ OTLP では送らない", "", false},
		{"共通の送り先があれば送る", "OTEL_EXPORTER_OTLP_ENDPOINT", true},
		{"トレースだけの送り先でも送る", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", true},
		{"メトリクスだけの送り先でも送る", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", true},
		{"ログだけの送り先でも送る", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			clearEndpoints(test)
			if testCase.variable != "" {
				test.Setenv(testCase.variable, "http://collector:4318")
			}
			if got := LoadConfig("runner").OTLPEnabled; got != testCase.want {
				test.Errorf("OTLPEnabled が %v のはずが %v でした", testCase.want, got)
			}
		})
	}
}

func TestTelemetry_Setup(test *testing.T) {
	test.Run("送り先が無ければ OTLP の提供者を作らず、標準出力のログだけ", func(test *testing.T) {
		clearEndpoints(test)
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &bytes.Buffer{})
		if err != nil {
			test.Fatal(err)
		}
		if telemetry.OTLPEnabled() || telemetry.loggerProvider != nil {
			test.Error("送り先が無いのに OTLP の提供者を作りました")
		}
	})

	test.Run("送り先があれば、トレース、メトリクス、ログを OTLP で送る", func(test *testing.T) {
		clearEndpoints(test)
		var mutex sync.Mutex
		received := map[string]bool{}
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			mutex.Lock()
			received[request.URL.Path] = true
			mutex.Unlock()
			writer.WriteHeader(http.StatusOK)
		}))
		test.Cleanup(server.Close)
		test.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)

		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &bytes.Buffer{})
		if err != nil {
			test.Fatal(err)
		}
		ctx, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
		counter, err := telemetry.MeterProvider().Meter("test").Int64Counter("test.count")
		if err != nil {
			test.Fatal(err)
		}
		counter.Add(ctx, 1)
		telemetry.Logger().InfoContext(ctx, "テストのログ")
		span.End()
		if err := telemetry.Shutdown(test.Context()); err != nil {
			test.Fatal(err)
		}

		mutex.Lock()
		defer mutex.Unlock()
		for _, path := range []string{"/v1/traces", "/v1/metrics", "/v1/logs"} {
			if !received[path] {
				test.Errorf("%s に送られるはずが、届いたのは %v でした", path, received)
			}
		}
	})
}

// TestTelemetry_ServiceName は、サービス名の決め方(環境変数が先、無ければ渡された名前)を確かめる。
func TestTelemetry_ServiceName(test *testing.T) {
	test.Run("サービス名は、OTEL_SERVICE_NAME があればそれを、無ければ渡された名前を使う", func(test *testing.T) {
		cases := []struct {
			name string
			env  string
			want string
		}{
			{"環境変数が無ければ渡された名前", "", "runner"},
			{"環境変数があればそちら", "runner-blue", "runner-blue"},
		}
		for _, testCase := range cases {
			test.Run(testCase.name, func(test *testing.T) {
				clearEndpoints(test)
				test.Setenv("OTEL_SERVICE_NAME", testCase.env)
				telemetry, err := Setup(test.Context(), LoadConfig("runner"), &bytes.Buffer{})
				if err != nil {
					test.Fatal(err)
				}
				_, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
				readable, ok := span.(sdktrace.ReadWriteSpan)
				if !ok {
					test.Fatal("区間の情報を読めません")
				}
				got := ""
				for _, attribute := range readable.Resource().Attributes() {
					if string(attribute.Key) == "service.name" {
						got = attribute.Value.AsString()
					}
				}
				if got != testCase.want {
					test.Errorf("サービス名が %q のはずが %q でした", testCase.want, got)
				}
			})
		}
	})
}

// TestTelemetry_Unreachable は、送り先が落ちていても起動できることを確かめる。
func TestTelemetry_Unreachable(test *testing.T) {
	test.Run("送り先が落ちていても Setup は成功する", func(test *testing.T) {
		clearEndpoints(test)
		test.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &bytes.Buffer{})
		if err != nil {
			test.Fatalf("Setup が成功するはずが %v でした", err)
		}
		test.Cleanup(func() {
			ctx, cancel := contextWithTimeout(test, 100*time.Millisecond)
			defer cancel()
			_ = telemetry.Shutdown(ctx) // 落ちている送り先には送れない。確かめたいのは、後片付けで固まらないこと
		})
	})
}

// TestTelemetry_InstanceID は、プロセスごとに違う instance ID が付くことを確かめる。
// 複数台のリーダーの gauge が同じ系列に重ならないようにするため。
func TestTelemetry_InstanceID(test *testing.T) {
	clearEndpoints(test)
	instanceIDOf := func() string {
		telemetry, err := Setup(test.Context(), LoadConfig("reconciler"), &bytes.Buffer{})
		if err != nil {
			test.Fatal(err)
		}
		_, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
		readable, ok := span.(sdktrace.ReadWriteSpan)
		if !ok {
			test.Fatal("区間の情報を読めません")
		}
		for _, attribute := range readable.Resource().Attributes() {
			if string(attribute.Key) == "service.instance.id" {
				return attribute.Value.AsString()
			}
		}
		return ""
	}
	first, second := instanceIDOf(), instanceIDOf()
	if first == "" || second == "" || first == second {
		test.Errorf("Setup ごとに違う ID が付くはずが %q と %q でした", first, second)
	}
}

func TestTelemetry_Logger(test *testing.T) {
	// 出力の JSON の1行を読む
	decode := func(test *testing.T, output *bytes.Buffer) map[string]any {
		test.Helper()
		var line map[string]any
		if err := json.Unmarshal(output.Bytes(), &line); err != nil {
			test.Fatalf("JSON で出るはずが %q(%v)でした", output.String(), err)
		}
		return line
	}

	test.Run("区間の中のログに trace_id と span_id が入る", func(test *testing.T) {
		clearEndpoints(test)
		var output bytes.Buffer
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &output)
		if err != nil {
			test.Fatal(err)
		}
		ctx, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
		defer span.End()
		telemetry.Logger().InfoContext(ctx, "リーダーになりました", "service", "watcher")

		line := decode(test, &output)
		if line["trace_id"] != span.SpanContext().TraceID().String() || line["span_id"] != span.SpanContext().SpanID().String() {
			test.Errorf("区間の ID が入るはずが %v でした", line)
		}
		if line["service"] != "watcher" || line["msg"] != "リーダーになりました" {
			test.Errorf("key と値が snake_case のまま出るはずが %v でした", line)
		}
	})

	test.Run("区間の中でも、ほかの key は snake_case のまま出る", func(test *testing.T) {
		clearEndpoints(test)
		var output bytes.Buffer
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &output)
		if err != nil {
			test.Fatal(err)
		}
		ctx, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
		defer span.End()
		telemetry.Logger().InfoContext(ctx, "DB とクラスタの組み合わせを確かめました", "cluster_uid", "uid-a")
		if line := decode(test, &output); line["cluster_uid"] != "uid-a" {
			test.Errorf("key cluster_uid がそのまま出るはずが %v でした", line)
		}
	})

	test.Run("区間の外のログには trace_id を入れない", func(test *testing.T) {
		clearEndpoints(test)
		var output bytes.Buffer
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &output)
		if err != nil {
			test.Fatal(err)
		}
		telemetry.Logger().InfoContext(test.Context(), "起動しました")
		line := decode(test, &output)
		if _, found := line["trace_id"]; found {
			test.Errorf("区間の外なのに trace_id が入りました: %v", line)
		}
	})

	test.Run("属性を足したロガーでも trace_id が入る", func(test *testing.T) {
		clearEndpoints(test)
		var output bytes.Buffer
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &output)
		if err != nil {
			test.Fatal(err)
		}
		ctx, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
		defer span.End()
		telemetry.Logger().With("service", "runner").InfoContext(ctx, "処理しました")
		if line := decode(test, &output); line["trace_id"] != span.SpanContext().TraceID().String() {
			test.Errorf("属性を足しても trace_id が入るはずが %v でした", line)
		}
	})
}

func TestTelemetry_Shutdown(test *testing.T) {
	test.Run("送り先が落ちていても、時間の上限で戻る", func(test *testing.T) {
		clearEndpoints(test)
		test.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
		telemetry, err := Setup(test.Context(), LoadConfig("runner"), &bytes.Buffer{})
		if err != nil {
			test.Fatal(err)
		}
		_, span := telemetry.TracerProvider().Tracer("test").Start(test.Context(), "仕事")
		span.End()

		ctx, cancel := contextWithTimeout(test, 500*time.Millisecond)
		defer cancel()
		started := time.Now()
		err = telemetry.Shutdown(ctx)
		if err == nil {
			test.Error("送り切れなかったのに、エラーが返りませんでした")
		}
		// 上限は 500ms。少しの余裕を足しても、数秒は待たずに戻る
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			test.Errorf("時間の上限(500ms)の後も %v 固まりました", elapsed)
		}
	})
}
