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

	"github.com/google/uuid"

	"github.com/launchs-org/runner/model"
)

// maxBodyBytes はリクエストボディの上限サイズ(1 MiB)。
const maxBodyBytes = 1 << 20

// DeploymentService はデプロイを操作する処理。service がこれを満たす。
type DeploymentService interface {
	Create(ctx context.Context, req model.CreateDeploymentRequest) (model.Deployment, error)
	Scale(ctx context.Context, id uuid.UUID, req model.ScaleDeploymentRequest) (model.Deployment, error)
	Delete(ctx context.Context, id uuid.UUID) (model.Deployment, error)
}

// DeploymentController はデプロイ API のハンドラー。
type DeploymentController struct {
	service DeploymentService // 業務ロジックの呼び出し先
}

// NewDeploymentController は DeploymentController を作成する。
func NewDeploymentController(service DeploymentService) *DeploymentController {
	return &DeploymentController{service: service}
}

// Register はルーティングを登録する。
func (ctrl *DeploymentController) Register(mux *http.ServeMux) {
	// メソッドも指定しているので、違うメソッドは自動で 405 になる
	mux.HandleFunc("POST /api/v1/deployments", ctrl.Create)
	mux.HandleFunc("PATCH /api/v1/deployments/{id}", ctrl.Scale)
	mux.HandleFunc("DELETE /api/v1/deployments/{id}", ctrl.Delete)
}

// Create は POST /api/v1/deployments を処理する。
func (ctrl *DeploymentController) Create(writer http.ResponseWriter, request *http.Request) {
	var req model.CreateDeploymentRequest
	if !decodeJSON(writer, request, &req) {
		return
	}

	deployment, err := ctrl.service.Create(request.Context(), req)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusCreated, deployment)
}

// Scale は PATCH /api/v1/deployments/{id} を処理する。
func (ctrl *DeploymentController) Scale(writer http.ResponseWriter, request *http.Request) {
	id, ok := parseID(writer, request)
	if !ok {
		return
	}

	var req model.ScaleDeploymentRequest
	if !decodeJSON(writer, request, &req) {
		return
	}

	deployment, err := ctrl.service.Scale(request.Context(), id, req)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, deployment)
}

// Delete は DELETE /api/v1/deployments/{id} を処理する。
func (ctrl *DeploymentController) Delete(writer http.ResponseWriter, request *http.Request) {
	id, ok := parseID(writer, request)
	if !ok {
		return
	}

	deployment, err := ctrl.service.Delete(request.Context(), id)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	// 削除はまだ終わっていないので 202(受け付けた)にする
	writeJSON(writer, http.StatusAccepted, deployment)
}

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

// writeServiceError はエラーの種類に応じて HTTP ステータスを決めて返す。
func writeServiceError(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		// 入力エラーは、何を直せばよいか分かるようにメッセージをそのまま返す
		writeError(writer, http.StatusBadRequest, err.Error())
	case errors.Is(err, model.ErrNotFound):
		writeError(writer, http.StatusNotFound, model.ErrNotFound.Error())
	case errors.Is(err, model.ErrAlreadyExists):
		writeError(writer, http.StatusConflict, model.ErrAlreadyExists.Error())
	case errors.Is(err, model.ErrNotInCluster):
		writeError(writer, http.StatusConflict, model.ErrNotInCluster.Error())
	case errors.Is(err, model.ErrDeleting):
		writeError(writer, http.StatusConflict, model.ErrDeleting.Error())
	default:
		// 内部のエラー内容はログにだけ残し、クライアントには返さない
		slog.Error("デプロイの操作に失敗しました", "error", err)
		writeError(writer, http.StatusInternalServerError, "デプロイの操作に失敗しました")
	}
}

// writeError は {"error": "..."} の形式でエラーを返す。
func writeError(writer http.ResponseWriter, status int, message string) {
	writeJSON(writer, status, map[string]string{"error": message})
}
