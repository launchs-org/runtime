package controller

import (
	"encoding/json"
	"mime"
	"net/http"

	"github.com/google/uuid"
)

// maxBodyBytes はリクエストボディの上限サイズ(1 MiB)。
const maxBodyBytes = 1 << 20

// parseID は URL の {id} を取り出す。
// UUID でない場合はエラーのレスポンスを返して false になる。
func parseID(writer http.ResponseWriter, request *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "id は UUID で指定してください")
		return uuid.Nil, false
	}
	return id, true
}

// decodeJSON はリクエストボディを target に読み込む。
// 失敗した場合はエラーのレスポンスを返して false になる。
func decodeJSON(writer http.ResponseWriter, request *http.Request, target any) bool {
	// ブラウザからの勝手な送信を防ぐため JSON 以外は受け付けない
	// (ParseMediaType は "; charset=utf-8" などを取り除いてくれる)
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(writer, http.StatusUnsupportedMediaType, "Content-Type は application/json にしてください")
		return false
	}

	// 大きすぎるボディは途中で打ち切る
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxBodyBytes))
	decoder.DisallowUnknownFields() // 項目名の打ち間違いに気づけるようにする
	if err := decoder.Decode(target); err != nil {
		writeError(writer, http.StatusBadRequest, "リクエストの JSON が不正です")
		return false
	}
	return true
}
