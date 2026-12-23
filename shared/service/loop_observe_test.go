package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// newRecordingTracerProvider は、作った区間を記録するトレースの提供者を返す。
func newRecordingTracerProvider() (*sdktrace.TracerProvider, *tracetest.SpanRecorder) {
	recorder := tracetest.NewSpanRecorder()
	return sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)), recorder
}

// TestLoop_Instrument は、仕事1回ごとに区間ができ、失敗したら区間にエラーが付くことを確かめる。
func TestLoop_Instrument(test *testing.T) {
	test.Run("仕事の1回ごとに、サービスと仕事の名前の区間ができる", func(test *testing.T) {
		provider, recorder := newRecordingTracerProvider()
		step := &countingStep{name: "tenant"}
		loop := NewLoop("reconciler", fakeIdentifier{uid: "uid-a"}, fakeVerifier{}, []Step{step}, time.Hour).Instrument(provider)

		loop.runSteps(test.Context())

		spans := recorder.Ended()
		if len(spans) != 1 || spans[0].Name() != "reconciler tenant" {
			test.Fatalf("区間 reconciler tenant が1つできるはずが %v でした", spans)
		}
		if spans[0].Status().Code == codes.Error {
			test.Error("成功したのに区間がエラーになりました")
		}
	})

	test.Run("仕事が失敗したら、区間にエラーが付き、次の仕事は動く", func(test *testing.T) {
		provider, recorder := newRecordingTracerProvider()
		failing := &countingStep{name: "tenant", err: errors.New("失敗")}
		next := &countingStep{name: "volume"}
		loop := NewLoop("reconciler", fakeIdentifier{}, fakeVerifier{}, []Step{failing, next}, time.Hour).Instrument(provider)

		loop.runSteps(test.Context())

		spans := recorder.Ended()
		if len(spans) != 2 {
			test.Fatalf("区間が2つできるはずが %d でした", len(spans))
		}
		if spans[0].Status().Code != codes.Error || len(spans[0].Events()) == 0 {
			test.Errorf("失敗した仕事の区間にエラーが付くはずが %v でした", spans[0].Status())
		}
		if next.calls.Load() != 1 {
			test.Error("1つ失敗しても、次の仕事は動くはずでした")
		}
	})

	test.Run("止めるために失敗した仕事は、エラーにしない", func(test *testing.T) {
		provider, recorder := newRecordingTracerProvider()
		step := &countingStep{name: "tenant", err: context.Canceled}
		loop := NewLoop("reconciler", fakeIdentifier{}, fakeVerifier{}, []Step{step}, time.Hour).Instrument(provider)

		ctx, cancel := context.WithCancel(test.Context())
		cancel()
		loop.runStep(ctx, step.Name(), step.Run)

		for _, span := range recorder.Ended() {
			if span.Status().Code == codes.Error {
				test.Error("停止による失敗が区間のエラーになりました")
			}
		}
	})
}
