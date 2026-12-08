package controller

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/launchs-org/shared/model"
)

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
