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
	encoder := json.NewEncoder(writer)
	// HTML の文字(<、>、&)を \u003c などに変えない。Spec の env と files は、利用者が書いた文字のまま返したい
	// (変えると、同じ値が、書いたときと違う文字で見えてしまう)。応答は JSON だけで、HTML には埋め込まない
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		// ヘッダーは送ってしまったので、ログに残すことしかできない
		slog.Warn("応答の書き込みに失敗しました", "error", err)
	}
}
