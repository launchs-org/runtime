// Package controller は HTTP のリクエストとレスポンスを担当する。
package controller

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// AccessChecker はクラスタにアクセスできるかを確認する処理。
type AccessChecker interface {
	CheckAccess(ctx context.Context) error
}

// HealthController は動作確認 API のハンドラー。
type HealthController struct {
	checker AccessChecker // クラスタへの接続確認
}

// NewHealthController は HealthController を作成する。
func NewHealthController(checker AccessChecker) *HealthController {
	return &HealthController{checker: checker}
}

// Register はルーティングを登録する。
func (ctrl *HealthController) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", ctrl.Health)
}

// Health は GET /healthz を処理する。クラスタに認証できれば 200、できなければ 503 を返す。
func (ctrl *HealthController) Health(writer http.ResponseWriter, request *http.Request) {
	// クラスタが応答しない場合に待ち続けないようにする
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()

	if err := ctrl.checker.CheckAccess(ctx); err != nil {
		// 詳しい原因はログにだけ残し、クライアントには返さない
		slog.Error("Kubernetes にアクセスできません", "error", err)
		writeJSON(writer, http.StatusServiceUnavailable, map[string]string{"error": "Kubernetes にアクセスできません"})
		return
	}
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

// writeJSON は指定したステータスで JSON のレスポンスを返す。
func writeJSON(writer http.ResponseWriter, status int, body any) {
	// ヘッダーは WriteHeader より前に設定する必要がある
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(body); err != nil {
		// ステータスは送信済みなので、ログに残すだけにする
		slog.Error("レスポンスの書き込みに失敗しました", "error", err)
	}
}
