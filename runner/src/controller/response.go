// Package controller は HTTP の入出力を担当する。手順は service に任せる。
package controller

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// writeJSON は値を JSON にして返す。
func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		// ヘッダーは送ってしまったので、ログに残すことしかできない
		slog.Warn("応答の書き込みに失敗しました", "error", err)
	}
}
