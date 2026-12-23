package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// followWriteTimeout は、追尾の1回の送信を待つ上限。サーバー全体の書き込みの期限は、長く続く追尾には使えないので、
// 送るたびに延ばす。
const followWriteTimeout = 30 * time.Second

// followRetryAfter は、追尾の上限で断ったときに、やり直すまで待ってもらう秒数。
const followRetryAfter = "5"

// LogFollowService は、controller が必要とする追尾の手順(service.LogFollowService が満たす)。
type LogFollowService interface {
	Follow(ctx context.Context, id sharedmodel.WorkloadID, input model.LogQueryInput, lastEventID string, sink model.LogSink) error
}

// eventStream は、Server-Sent Events の送り先(model.LogSink)。
type eventStream struct {
	writer  http.ResponseWriter
	control *http.ResponseController
	now     func() time.Time
	started bool // 応答を始めたか。始めた後は、エラーを応答にできない
}

// Position は、位置だけのイベントを送る。
func (stream *eventStream) Position(position model.LogPosition) error {
	return stream.send([]byte("id: " + position.Encode() + "\n\n"))
}

// Entries は、行を1つずつのイベントにして送る。
func (stream *eventStream) Entries(entries []model.LogEntry) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	for _, entry := range entries {
		buffer.WriteString("id: " + model.LogPosition{Xid: entry.Xid, ID: entry.ID}.Encode() + "\ndata: ")
		// Encode は末尾に改行を1つ付けるので、空行はもう1つ足すだけ
		if err := encoder.Encode(newLogResponse(entry, false)); err != nil {
			return fmt.Errorf("ログの JSON への変換: %w", err)
		}
		buffer.WriteString("\n")
	}
	return stream.send(buffer.Bytes())
}

// send は、応答を始めていなければ始めてから、送り切る。
func (stream *eventStream) send(data []byte) error {
	if !stream.started {
		// 読み込みの期限を残すと、期限が来たときに処理が取り消される(Go は処理の間も接続を読んでいるため)
		if err := stream.control.SetReadDeadline(time.Time{}); err != nil {
			return fmt.Errorf("読み込みの期限の解除: %w", err)
		}
		stream.writer.Header().Set("Content-Type", "text/event-stream")
		stream.writer.Header().Set("Cache-Control", "no-cache")
		// 途中の nginx などが、溜めずにすぐ流すようにする
		stream.writer.Header().Set("X-Accel-Buffering", "no")
		stream.started = true
	}
	if err := stream.control.SetWriteDeadline(stream.now().Add(followWriteTimeout)); err != nil {
		return fmt.Errorf("書き込みの期限の延長: %w", err)
	}
	if _, err := stream.writer.Write(data); err != nil {
		return fmt.Errorf("追尾の送信: %w", err)
	}
	if err := stream.control.Flush(); err != nil {
		return fmt.Errorf("追尾の送信: %w", err)
	}
	return nil
}

// follow は GET /api/v1/workloads/{workload_id}/logs?follow=true。
func (ctrl *LogController) follow(writer http.ResponseWriter, request *http.Request, id sharedmodel.WorkloadID, input model.LogQueryInput) {
	// GET のルートには HEAD も来る。本文を捨てる呼び出しで追尾を始めると、何も届かないまま枠を持ち続けるので断る
	if request.Method != http.MethodGet {
		web.WriteError(writer, http.StatusMethodNotAllowed, web.CodeInvalidRequest, "追尾は GET で呼んでください")
		return
	}
	stream := &eventStream{writer: writer, control: http.NewResponseController(writer), now: ctrl.now}
	err := ctrl.follows.Follow(request.Context(), id, input, request.Header.Get("Last-Event-ID"), stream)
	switch {
	case err == nil:
	case stream.started:
		// 応答は始まっているので、閉じるだけ。相手は Last-Event-ID でつなぎ直す
		slog.WarnContext(request.Context(), "ログの追尾が途中で終わりました", "error", err)
	case errors.Is(err, model.ErrTooManyLogFollows):
		writer.Header().Set("Retry-After", followRetryAfter)
		web.WriteError(writer, http.StatusTooManyRequests, web.CodeRateLimited, "同時のログの追尾が多すぎます。しばらくしてからやり直してください")
	default:
		writeWorkloadError(request.Context(), writer, err)
	}
}
