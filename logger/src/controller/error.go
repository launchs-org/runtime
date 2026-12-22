// Package controller は logger の HTTP の入出力を担当する。手順は service に任せる。
package controller

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// エラーの code。Fluent Bit が応答の番号で判断するので、code は人が読むためのもの。
const (
	codeInvalidRequest      = "invalid_request"
	codeUnauthorized        = "unauthorized"
	codeNotFound            = "not_found"
	codeRequestTooLarge     = "request_too_large"
	codeWriteFailed         = "write_failed"
	codeBusy                = "busy"
	codeBodyInterrupted     = "body_interrupted"
	codeDatabaseUnavailable = "database_unavailable"
)

// errorBody はエラーの応答の形 {error: {code, message}}(runner と同じ形)。
type errorBody struct {
	Error errorContent `json:"error"`
}

// errorContent はエラーの応答の中身。
type errorContent struct {
	Code    string `json:"code"`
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

// writeError はエラーを決まった形で返す。message は人が読むための説明で、受け取った中身は入れない。
func writeError(writer http.ResponseWriter, status int, code, message string) {
	writeJSON(writer, status, errorBody{Error: errorContent{Code: code, Message: message}})
}
