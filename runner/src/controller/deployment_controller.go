// Package controller は HTTP のリクエストとレスポンスを担当する。
// 業務ロジックは持たず、service を呼んで結果を HTTP に変換する。
package controller

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/launchs-org/runner/model"
)

// maxBodyBytes はリクエストボディの上限サイズ(1 MiB)。
const maxBodyBytes = 1 << 20

// DeploymentCreator はデプロイを作成する処理。service がこれを満たす。
type DeploymentCreator interface {
	Create(ctx context.Context, req model.CreateDeploymentRequest) (model.Deployment, error)
}

// DeploymentController はデプロイ API のハンドラー。
type DeploymentController struct {
	service DeploymentCreator // 業務ロジックの呼び出し先
}

// NewDeploymentController は DeploymentController を作成する。
func NewDeploymentController(service DeploymentCreator) *DeploymentController {
	return &DeploymentController{service: service}
}

// Register はルーティングを登録する。
func (ctrl *DeploymentController) Register(mux *http.ServeMux) {
	// メソッドも指定しているので、POST 以外は自動で 405 になる
	mux.HandleFunc("POST /api/v1/deployments", ctrl.Create)
}

// Create は POST /api/v1/deployments を処理する。
func (ctrl *DeploymentController) Create(writer http.ResponseWriter, request *http.Request) {
	// ブラウザからの勝手な送信を防ぐため JSON 以外は受け付けない
	// (ParseMediaType は "; charset=utf-8" などを取り除いてくれる)
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(writer, http.StatusUnsupportedMediaType, "Content-Type は application/json にしてください")
		return
	}

	// リクエストボディの JSON を構造体に変換する
	var req model.CreateDeploymentRequest
	// 大きすぎるボディは途中で打ち切る
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxBodyBytes))
	decoder.DisallowUnknownFields() // 項目名の打ち間違いに気づけるようにする
	if err := decoder.Decode(&req); err != nil {
		writeError(writer, http.StatusBadRequest, "リクエストの JSON が不正です")
		return
	}

	deployment, err := ctrl.service.Create(request.Context(), req)

	// エラーの種類に応じて HTTP ステータスを決める
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		// 入力エラーは、何を直せばよいか分かるようにメッセージをそのまま返す
		writeError(writer, http.StatusBadRequest, err.Error())
	case errors.Is(err, model.ErrAlreadyExists):
		writeError(writer, http.StatusConflict, model.ErrAlreadyExists.Error())
	case err != nil:
		// 内部のエラー内容はログにだけ残し、クライアントには返さない
		slog.Error("デプロイの作成に失敗しました", "error", err)
		writeError(writer, http.StatusInternalServerError, "デプロイの作成に失敗しました")
	default:
		// 成功
		writeJSON(writer, http.StatusCreated, deployment)
	}
}

// writeError は {"error": "..."} の形式でエラーを返す。
func writeError(writer http.ResponseWriter, status int, message string) {
	writeJSON(writer, status, map[string]string{"error": message})
}
