package controller

import (
	"context"
	"encoding/json"
	"errors"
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

// IngestController は POST /ingest を担当する。Fluent Bit が JSON の配列で送ってくる。
type IngestController struct {
	authenticator Authenticator
	ingester      Ingester
}

// NewIngestController は IngestController を作る。
func NewIngestController(authenticator Authenticator, ingester Ingester) *IngestController {
	return &IngestController{authenticator: authenticator, ingester: ingester}
}

// handle は本文を読んで書く。
//
//   - 鍵が無いか違えば 401(本文は読まない)
//   - 本文が上限を超えたら 413、JSON の配列として読めなければ 400(送り直しても直らないので、Fluent Bit が捨てる)
//   - DB に書けなければ 503(Fluent Bit が送り直す)
//
// 受け取った中身(利用者のログ)は、logger 自身のログにもエラーにも出さない。
func (ctrl *IngestController) handle(writer http.ResponseWriter, request *http.Request) {
	token, found := httpauth.BearerToken(request.Header.Get("Authorization"))
	if !found || !ctrl.authenticator.Authenticate(token) {
		// どの方式で認証すればよいかを伝える(RFC 9110)
		writer.Header().Set("WWW-Authenticate", `Bearer realm="launchs-logger"`)
		writeError(writer, http.StatusUnauthorized, codeUnauthorized, "Authorization: Bearer <鍵> を正しく付けてください")
		return
	}
	raws, malformed, err := decodeEntries(http.MaxBytesReader(writer, request.Body, maxIngestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(writer, http.StatusRequestEntityTooLarge, codeRequestTooLarge, "本文が大きすぎます")
			return
		}
		writeError(writer, http.StatusBadRequest, codeInvalidRequest, "本文が JSON の配列として読めません")
		return
	}
	result, err := ctrl.ingester.Ingest(request.Context(), raws, malformed)
	if err != nil {
		slog.WarnContext(request.Context(), "ログを書けませんでした。送り直してもらいます", "error", err)
		writeError(writer, http.StatusServiceUnavailable, codeWriteFailed, "ログを書けませんでした。送り直してください")
		return
	}
	writeJSON(writer, http.StatusOK, result)
}

// decodeEntries は、本文の JSON の配列を1件ずつ読む。読めない1件は、本文の全体を失敗にせず、数えて捨てる。
// 1件の不正が、同じ本文のほかの行を巻き込まないようにするため。配列として読めなければエラー。
func decodeEntries(body io.Reader) (raws []model.RawEntry, malformed int, err error) {
	var elements []json.RawMessage
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(&elements); err != nil {
		return nil, 0, err
	}
	// 配列の後ろに、さらに何かが続いていたら断る
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("本文に、配列の後ろに続くものがあります")
		}
		return nil, 0, err
	}
	raws = make([]model.RawEntry, 0, len(elements))
	for _, element := range elements {
		var raw model.RawEntry
		if err := json.Unmarshal(element, &raw); err != nil {
			malformed++
			continue
		}
		raws = append(raws, raw)
	}
	return raws, malformed, nil
}
