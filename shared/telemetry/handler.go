package telemetry

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// traceHandler は、区間(span)の中で出したログに、トレースの ID を足す。
// トレースとログを結び付け、1回の API の呼び出しで何が起きたかをログから追えるようにするため。
type traceHandler struct {
	next slog.Handler
}

// Enabled は中の handler に任せる。
func (handler traceHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return handler.next.Enabled(ctx, level)
}

// Handle は、ctx に区間があれば trace_id と span_id を足してから、中の handler に渡す。
// 区間の外のログには何も足さない。
func (handler traceHandler) Handle(ctx context.Context, record slog.Record) error {
	spanContext := trace.SpanContextFromContext(ctx)
	if spanContext.IsValid() {
		record.AddAttrs(
			slog.String("trace_id", spanContext.TraceID().String()),
			slog.String("span_id", spanContext.SpanID().String()),
		)
	}
	return handler.next.Handle(ctx, record)
}

// WithAttrs は属性を足した handler を返す(足した後も trace_id を付けられるよう、包み直す)。
func (handler traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{next: handler.next.WithAttrs(attrs)}
}

// WithGroup はグループを足した handler を返す(包み直す)。
func (handler traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{next: handler.next.WithGroup(name)}
}
