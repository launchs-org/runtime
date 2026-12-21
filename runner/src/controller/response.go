// Package controller は HTTP の入出力を担当する。手順は service に任せる。
package controller

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// エラーの code。PaaS が判断に使う、変わらない文字列(runner/docs/openapi.yaml の Error)。
const (
	codeInvalidRequest       = "invalid_request"
	codeUnsupportedMediaType = "unsupported_media_type"
	codeUnauthorized         = "unauthorized"
	codeNotFound             = "not_found"
	codeDeleting             = "deleting"
	codeInternal             = "internal_error"
	codeDatabaseUnavailable  = "database_unavailable"
	codeClusterUnavailable   = "cluster_unavailable"
	codeNameTaken            = "name_taken"
	codeQuotaExceeded        = "quota_exceeded"
	codeSpecTooLarge         = "spec_too_large"
	codeImageNotFound        = "image_not_found"
	codeRegistryUnavailable  = "registry_unavailable"
)

// errorBody はエラーの応答の形 {error: {code, message, details}}。
type errorBody struct {
	Error errorContent `json:"error"`
}

// errorContent はエラーの応答の中身。code は PaaS が判断に使う変わらない文字列。
type errorContent struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details []fieldDetail `json:"details,omitempty"`
}

// fieldDetail は入力の不正(400)のときの、項目ごとの理由。
type fieldDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// writeJSON は値を JSON にして返す。
func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		// ヘッダーは送ってしまったので、ログに残すことしかできない
		slog.Warn("応答の書き込みに失敗しました", "error", err)
	}
}

// writeError はエラーを決まった形で返す。message は人が読むための説明。
func writeError(writer http.ResponseWriter, status int, code, message string, details ...fieldDetail) {
	writeJSON(writer, status, errorBody{Error: errorContent{Code: code, Message: message, Details: details}})
}
