package httpobserve

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// observedRouter は、計測つきの router と、記録された区間とメトリクスの読み取り口をまとめる。
type observedRouter struct {
	handler http.Handler
	spans   *tracetest.SpanRecorder
	reader  metric.Reader
}

// newObservedRouter は、偽の部品でできた router を計測で包む。時計は、呼ばれるたびに 50ms 進む。
func newObservedRouter(test *testing.T, next http.Handler) *observedRouter {
	test.Helper()
	spans := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	reader := metric.NewManualReader()
	meterProvider := metric.NewMeterProvider(metric.WithReader(reader))
	current := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		current = current.Add(25 * time.Millisecond)
		return current
	}
	observer, err := NewObserver("launchs.test.api", tracerProvider, meterProvider, clock)
	if err != nil {
		test.Fatal(err)
	}
	return &observedRouter{handler: observer.Wrap(next), spans: spans, reader: reader}
}

// serve は、1回の呼び出しを動かして、応答を返す。
func (observed *observedRouter) serve(test *testing.T, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	test.Helper()
	request := httptest.NewRequestWithContext(test.Context(), method, path, nil)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	observed.handler.ServeHTTP(recorder, request)
	return recorder
}

// collect は、これまでのメトリクスを名前ごとの記録にして返す。
func (observed *observedRouter) collect(test *testing.T) map[string]metricdata.Metrics {
	test.Helper()
	var collected metricdata.ResourceMetrics
	if err := observed.reader.Collect(test.Context(), &collected); err != nil {
		test.Fatal(err)
	}
	found := map[string]metricdata.Metrics{}
	for _, scope := range collected.ScopeMetrics {
		for _, one := range scope.Metrics {
			found[one.Name] = one
		}
	}
	return found
}

func TestObserver_Wrap(test *testing.T) {
	realRouter := newTestRouter(nil, nil)

	test.Run("API を1回呼ぶと、メソッドとパスのひな形の名前の区間が1つできる", func(test *testing.T) {
		observed := newObservedRouter(test, realRouter)
		observed.serve(test, http.MethodGet, "/api/v1/anything", nil)

		spans := observed.spans.Ended()
		if len(spans) != 1 || spans[0].Name() != "GET /api/" {
			test.Fatalf("区間 GET /api/ が1つできるはずが %v でした", spans)
		}
	})

	test.Run("知らないパスは、実際のパスではなく固定の route になる", func(test *testing.T) {
		observed := newObservedRouter(test, realRouter)
		observed.serve(test, http.MethodGet, "/no/such/path-123e4567", nil)

		spans := observed.spans.Ended()
		if len(spans) != 1 || spans[0].Name() != "GET unmatched" {
			test.Fatalf("区間 GET unmatched のはずが %v でした", spans)
		}
	})

	test.Run("/healthz は区間もメトリクスも作らない", func(test *testing.T) {
		observed := newObservedRouter(test, realRouter)
		observed.serve(test, http.MethodGet, "/healthz", nil)

		if len(observed.spans.Ended()) != 0 {
			test.Error("/healthz の区間ができました")
		}
		if len(observed.collect(test)) != 0 {
			test.Error("/healthz のメトリクスができました")
		}
	})

}

// TestObserver_TraceparentAndSecrets は、traceparent の引き継ぎと、秘密の値が記録に入らないことを確かめる。
func TestObserver_TraceparentAndSecrets(test *testing.T) {
	realRouter := newTestRouter(nil, nil)

	test.Run("受け取った traceparent の続きの区間になる", func(test *testing.T) {
		observed := newObservedRouter(test, realRouter)
		observed.serve(test, http.MethodGet, "/api/v1/anything", map[string]string{
			"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
		})

		span := observed.spans.Ended()[0]
		if span.SpanContext().TraceID().String() != "0af7651916cd43dd8448eb211c80319c" {
			test.Errorf("受け取ったトレースの ID を引き継ぐはずが %s でした", span.SpanContext().TraceID())
		}
		if span.Parent().SpanID().String() != "b7ad6b7169203331" {
			test.Errorf("親の区間が受け取ったものになるはずが %s でした", span.Parent().SpanID())
		}
	})

	test.Run("鍵と実際のパスが、区間の属性にもメトリクスのラベルにも入らない", func(test *testing.T) {
		const secret = "super-secret-paas-key-0123456789abcdef"
		observed := newObservedRouter(test, realRouter)
		observed.serve(test, http.MethodGet, "/api/v1/tenants/123e4567-e89b-12d3-a456-426614174000",
			map[string]string{"Authorization": "Bearer " + secret})

		for _, attribute := range observed.spans.Ended()[0].Attributes() {
			text := attribute.Value.String()
			if strings.Contains(text, secret) || strings.Contains(text, "123e4567") {
				test.Errorf("区間の属性に入ってはいけない値があります: %v", attribute)
			}
		}
		requests, ok := observed.collect(test)["launchs.api.requests"].Data.(metricdata.Sum[int64])
		if !ok || len(requests.DataPoints) != 1 {
			test.Fatalf("呼び出しの数のメトリクスが1つのはずが %v でした", requests)
		}
		for _, attribute := range requests.DataPoints[0].Attributes.ToSlice() {
			if strings.Contains(attribute.Value.String(), "123e4567") {
				test.Errorf("メトリクスのラベルに ID が入りました: %v", attribute)
			}
		}
	})
}

func TestObserver_Metrics(test *testing.T) {
	observed := newObservedRouter(test, newTestRouter(nil, nil))
	observed.serve(test, http.MethodGet, "/api/v1/anything", nil) // 鍵が無いので 401
	observed.serve(test, http.MethodGet, "/api/v1/anything", nil)
	observed.serve(test, http.MethodGet, "/api/v1/anything", map[string]string{"Authorization": "Bearer " + testToken}) // 404

	metrics := observed.collect(test)
	test.Run("呼び出しの数が、ひな形と番号ごとに数えられる", func(test *testing.T) {
		requests, ok := metrics["launchs.api.requests"].Data.(metricdata.Sum[int64])
		if !ok {
			test.Fatal("呼び出しの数のメトリクスがありません")
		}
		counts := map[int64]int64{}
		for _, point := range requests.DataPoints {
			status, _ := point.Attributes.Value("http.response.status_code")
			counts[status.AsInt64()] += point.Value
		}
		if counts[http.StatusUnauthorized] != 2 || counts[http.StatusNotFound] != 1 {
			test.Errorf("401 が2回、404 が1回のはずが %v でした", counts)
		}
	})

	test.Run("400 以上はエラーの数に数えられる", func(test *testing.T) {
		errorCount, ok := metrics["launchs.api.errors"].Data.(metricdata.Sum[int64])
		if !ok {
			test.Fatal("エラーの数のメトリクスがありません")
		}
		var total int64
		for _, point := range errorCount.DataPoints {
			total += point.Value
		}
		if total != 3 {
			test.Errorf("エラーが3回のはずが %d でした", total)
		}
	})

	test.Run("応答時間が秒で記録される", func(test *testing.T) {
		duration, ok := metrics["launchs.api.request.duration"].Data.(metricdata.Histogram[float64])
		if !ok || len(duration.DataPoints) == 0 {
			test.Fatal("応答時間のメトリクスがありません")
		}
		point := duration.DataPoints[0]
		// 時計は呼ばれるたびに 25ms 進むので、1回の応答時間は 25ms になる(浮動小数点なので、誤差を許す)
		if average := point.Sum / float64(point.Count); point.Count == 0 || math.Abs(average-0.025) > 1e-9 {
			test.Errorf("1回 25ms のはずが、合計 %v を %d 回でした", point.Sum, point.Count)
		}
	})
}

// routeLabels は、呼び出しの数のメトリクスから、route と method のラベルの値の集まりを返す。
func routeLabels(test *testing.T, observed *observedRouter) (routes, methods map[string]bool) {
	test.Helper()
	requests, ok := observed.collect(test)["launchs.api.requests"].Data.(metricdata.Sum[int64])
	if !ok {
		test.Fatal("呼び出しの数のメトリクスがありません")
	}
	routes, methods = map[string]bool{}, map[string]bool{}
	for _, point := range requests.DataPoints {
		route, _ := point.Attributes.Value("http.route")
		method, _ := point.Attributes.Value("http.request.method")
		routes[route.AsString()], methods[method.AsString()] = true, true
	}
	return routes, methods
}

func TestObserver_Labels(test *testing.T) {
	test.Run("route はパスのひな形で、知らないパスは unmatched になる", func(test *testing.T) {
		observed := newObservedRouter(test, newTestRouter(nil, nil))
		observed.serve(test, http.MethodGet, "/api/v1/anything", nil)
		observed.serve(test, http.MethodGet, "/no/such/path", nil)

		routes, _ := routeLabels(test, observed)
		if len(routes) != 2 || !routes["/api/"] || !routes[unmatchedRoute] {
			test.Errorf("route は /api/ と unmatched のはずが %v でした", routes)
		}
	})

	test.Run("知らないメソッドは _OTHER にまとめ、メトリクスの種類を増やさない", func(test *testing.T) {
		observed := newObservedRouter(test, newTestRouter(nil, nil))
		for _, method := range []string{"FOOBAR1", "FOOBAR2", "X-AAAA", http.MethodGet} {
			observed.serve(test, method, "/api/v1/anything", nil)
		}

		_, methods := routeLabels(test, observed)
		if len(methods) != 2 || !methods["GET"] || !methods["_OTHER"] {
			test.Errorf("method は GET と _OTHER の2つのはずが %v でした", methods)
		}
		for _, span := range observed.spans.Ended() {
			if strings.Contains(span.Name(), "FOOBAR") || strings.Contains(span.Name(), "X-AAAA") {
				test.Errorf("区間の名前に、知らないメソッドが入りました: %s", span.Name())
			}
		}
	})
}

func TestObserver_Panic(test *testing.T) {
	observed := newObservedRouter(test, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("handler の失敗")
	}))
	func() {
		defer func() { _ = recover() }() // net/http が回復する代わりに、テストで受け止める。確かめるのは、記録が残ること
		observed.serve(test, http.MethodGet, "/api/x", nil)
	}()

	spans := observed.spans.Ended()
	if len(spans) != 1 || spans[0].Status().Code.String() != "Error" {
		test.Fatalf("panic でも区間が残り、エラーになるはずが %v でした", spans)
	}
	errorCount, ok := observed.collect(test)["launchs.api.errors"].Data.(metricdata.Sum[int64])
	if !ok || len(errorCount.DataPoints) != 1 || errorCount.DataPoints[0].Value != 1 {
		test.Errorf("panic がエラーの数に数えられるはずが %v でした", errorCount)
	}
}

func TestObserver_Status(test *testing.T) {
	test.Run("500 以上は区間がエラーになり、400 台はならない", func(test *testing.T) {
		cases := []struct {
			name      string
			status    int
			wantError bool
		}{
			{"500 は区間のエラー", http.StatusInternalServerError, true},
			{"503 は区間のエラー", http.StatusServiceUnavailable, true},
			{"404 は区間のエラーにしない(呼び出し側の誤り)", http.StatusNotFound, false},
			{"200 は区間のエラーにしない", http.StatusOK, false},
		}
		for _, testCase := range cases {
			test.Run(testCase.name, func(test *testing.T) {
				observed := newObservedRouter(test, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
					writer.WriteHeader(testCase.status)
				}))
				observed.serve(test, http.MethodGet, "/api/x", nil)
				isError := observed.spans.Ended()[0].Status().Code.String() == "Error"
				if isError != testCase.wantError {
					test.Errorf("区間のエラーが %v のはずが %v でした", testCase.wantError, isError)
				}
			})
		}
	})
}

func TestObserver_Log(test *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	test.Cleanup(func() { slog.SetDefault(previous) })

	observed := newObservedRouter(test, newTestRouter(nil, nil))
	observed.serve(test, http.MethodGet, "/api/v1/tenants/123e4567", map[string]string{"Authorization": "Bearer " + testToken})

	var line map[string]any
	if err := json.Unmarshal(output.Bytes(), &line); err != nil {
		test.Fatalf("JSON のログが1行出るはずが %q でした", output.String())
	}
	if line["msg"] != "API を処理しました" || line["method"] != "GET" || line["status"] != float64(http.StatusNotFound) {
		test.Errorf("メソッドと番号がログに出るはずが %v でした", line)
	}
	if strings.Contains(output.String(), testToken) || strings.Contains(output.String(), "123e4567") {
		test.Errorf("鍵と実際のパスがログに入りました: %s", output.String())
	}
}

// testToken は、テスト用の router が通す鍵。
const testToken = "test-token-0000000000000000000000"

// newTestRouter は、認証つきの API(/api/ の下)と、認証なしの /healthz を持つ、テスト用の router を返す。
// 鍵が無ければ 401、あれば 404 を返す。引数は、計測の対象を差し替えるためのもの(使わない)。
func newTestRouter(_, _ any) http.Handler {
	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusOK) })
	root.HandleFunc("/api/", func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer "+testToken {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		writer.WriteHeader(http.StatusNotFound)
	})
	root.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusNotFound) })
	return root
}

// TestObserver_LongLived は、長くつなぎ続ける呼び出しを、区間と応答時間に入れず、数には入れることを確かめる。
func TestObserver_LongLived(test *testing.T) {
	spans := tracetest.NewSpanRecorder()
	reader := metric.NewManualReader()
	observer, err := NewObserver("launchs.test.api", sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)),
		metric.NewMeterProvider(metric.WithReader(reader)), time.Now, WithLongLived(func(*http.Request) bool { return true }))
	if err != nil {
		test.Fatal(err)
	}
	observed := &observedRouter{handler: observer.Wrap(newTestRouter(nil, nil)), spans: spans, reader: reader}
	observed.serve(test, http.MethodGet, "/api/v1/anything", nil)

	metrics := observed.collect(test)
	if _, found := metrics["launchs.api.request.duration"]; found || len(spans.Ended()) != 0 {
		test.Errorf("区間と応答時間は記録しないはずが、区間 %d 個、%v でした", len(spans.Ended()), found)
	}
	if _, found := metrics["launchs.api.requests"]; !found {
		test.Error("呼び出しの数は記録するはずです")
	}
}
