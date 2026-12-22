package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/launchs-org/logger/model"
	"github.com/launchs-org/shared/httpauth"
)

// maxIngestBytes は、1回の本文の大きさの上限(16MiB)。超えたら 413。
// 上限が無いと、大きな本文でメモリを使い切られるため。
const maxIngestBytes = 16 << 20

// Authenticator は、送られた鍵を確かめる(service.AuthService)。
type Authenticator interface {
	Authenticate(token string) bool
}

// Ingester は、受け取った行を検証して書く(service.IngestService)。
type Ingester interface {
	Ingest(ctx context.Context, raws []model.RawEntry, malformed int) (model.IngestResult, error)
}

// maxConcurrentIngests は、同時に処理する本文の数。超えたら 503 で、送り直してもらう。
// logger が止まった後は、全ノードの Fluent Bit が一斉に送り直すので、DB の接続(wire.go の maxDatabaseConns)を使い切らず、
// 本文を読んで溜めるメモリも増やしすぎないようにするため。
const maxConcurrentIngests = 8

// maxIngestEntries は、1つの本文に入れてよい件数。正しい行は ID とラベルだけで 200 バイトを超えるので、16MiB でも届かない。
// `{}` のような短い要素を並べた本文が、件数の分だけ大きな領域になって、logger のメモリが尽きるのを防ぐ。
const maxIngestEntries = 100_000

// IngestController は POST /ingest を担当する。Fluent Bit が JSON の配列で送ってくる。
type IngestController struct {
	authenticator Authenticator
	ingester      Ingester
	slots         chan struct{} // 同時に処理する本文の数を数える
	refusals      *RefusalWarner
}

// NewIngestController は IngestController を作る。
func NewIngestController(authenticator Authenticator, ingester Ingester, refusals *RefusalWarner) *IngestController {
	return &IngestController{authenticator: authenticator, ingester: ingester, refusals: refusals, slots: make(chan struct{}, maxConcurrentIngests)}
}

// handle は本文を読んで書く。
//
//   - 鍵が無いか違えば 401(本文は読まない)
//   - 同時に処理する数を超えていたら 503(本文は読まない)
//   - 本文の大きさか件数が上限を超えたら 413、JSON の書き方が正しくなければ 400(送り直しても直らないので、Fluent Bit が捨てる)
//   - 本文の受信が途中で切れた、時間切れになった、DB に書けなければ 503(Fluent Bit が送り直す。直る可能性があるため)
//
// 受け取った中身(利用者のログ)は、logger 自身のログにもエラーにも出さない。
func (ctrl *IngestController) handle(writer http.ResponseWriter, request *http.Request) {
	token, found := httpauth.BearerToken(request.Header.Get("Authorization"))
	if !found || !ctrl.authenticator.Authenticate(token) {
		// どの方式で認証すればよいかを伝える(RFC 9110)
		writer.Header().Set("WWW-Authenticate", `Bearer realm="launchs-logger"`)
		writeError(writer, http.StatusUnauthorized, codeUnauthorized, "Authorization: Bearer <鍵> を正しく付けてください")
		ctrl.refusals.Refused(request.Context(), http.StatusUnauthorized)
		return
	}
	select {
	case ctrl.slots <- struct{}{}:
		defer func() { <-ctrl.slots }()
	default:
		writer.Header().Set("Retry-After", "1")
		writeError(writer, http.StatusServiceUnavailable, codeBusy, "同時に処理できる数を超えています。送り直してください")
		ctrl.refusals.Refused(request.Context(), http.StatusServiceUnavailable)
		return
	}
	raws, malformed, err := decodeEntries(http.MaxBytesReader(writer, request.Body, maxIngestBytes))
	if err != nil {
		status, code, message := classifyBodyError(err)
		writeError(writer, status, code, message)
		ctrl.refusals.Refused(request.Context(), status)
		return
	}
	result, err := ctrl.ingester.Ingest(request.Context(), raws, malformed)
	if err != nil {
		slog.WarnContext(request.Context(), "ログを書けませんでした。送り直してもらいます", "error", err)
		writeError(writer, http.StatusServiceUnavailable, codeWriteFailed, "ログを書けませんでした。送り直してください")
		ctrl.refusals.Refused(request.Context(), http.StatusServiceUnavailable)
		return
	}
	writeJSON(writer, http.StatusOK, result)
}

// classifyBodyError は、本文を読めなかった理由を、応答の番号と code に分ける。
// 送り直しても直らないもの(大きすぎる、JSON の書き方の誤り)だけ 4xx にする。Fluent Bit は 4xx を捨てるので、
// 途中で切れた、時間切れになったなど、送り直せば直るものを 4xx にすると、ログが失われるため。
func classifyBodyError(err error) (status int, code, message string) {
	var tooLarge *http.MaxBytesError
	var syntaxError *json.SyntaxError
	switch {
	case errors.As(err, &tooLarge), errors.Is(err, errTooManyEntries):
		return http.StatusRequestEntityTooLarge, codeRequestTooLarge, "本文が大きすぎます"
	case errors.As(err, &syntaxError), errors.Is(err, errNotArray), errors.Is(err, errTrailingData):
		return http.StatusBadRequest, codeInvalidRequest, "本文が JSON の配列として読めません"
	default:
		return http.StatusServiceUnavailable, codeBodyInterrupted, "本文を最後まで受け取れませんでした。送り直してください"
	}
}

// errNotArray は、本文の最初が配列でないことを表す。
var errNotArray = errors.New("本文が配列ではありません")

// errTooManyEntries は、本文の件数が maxIngestEntries を超えたことを表す。
var errTooManyEntries = errors.New("本文の件数が多すぎます")

// errTrailingData は、配列の後ろに続くものがあることを表す。
var errTrailingData = errors.New("本文に、配列の後ろに続くものがあります")

// decodeEntries は、本文の JSON の配列を1件ずつ読む。読めない1件(型が違う)は、本文の全体を失敗にせず、数えて捨てる。
// 1件の不正が、同じ本文のほかの行を巻き込まないようにするため。
// 配列は1件ずつ読み、要素の数だけ先に確保しない(16MiB の `[1,1,...]` が、要素の数のぶんの大きな領域になるのを避ける)。
func decodeEntries(body io.Reader) (raws []model.RawEntry, malformed int, err error) {
	decoder := json.NewDecoder(body)
	first, err := decoder.Token()
	if err != nil {
		return nil, 0, fmt.Errorf("本文の読み込み: %w", err)
	}
	if delim, isDelim := first.(json.Delim); !isDelim || delim != '[' {
		return nil, 0, errNotArray
	}
	for decoder.More() {
		var raw model.RawEntry
		if err := decoder.Decode(&raw); err != nil {
			var typeError *json.UnmarshalTypeError
			if errors.As(err, &typeError) {
				malformed++
				continue
			}
			return nil, 0, fmt.Errorf("本文の読み込み: %w", err)
		}
		if len(raws) == maxIngestEntries {
			return nil, 0, errTooManyEntries
		}
		raws = append(raws, raw)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, 0, fmt.Errorf("本文の読み込み: %w", err)
	}
	// 配列の後ろに、さらに何かが続いていたら断る
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, 0, errTrailingData
		}
		return nil, 0, fmt.Errorf("本文の読み込み: %w", err)
	}
	return raws, malformed, nil
}
