package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/launchs-org/runner/base/auth"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 一覧の件数の、省いたときの値と上限。
const (
	DefaultListLimit = 100
	MaxListLimit     = 500
)

// FollowRetryAfter は、追尾の上限で断ったときに、やり直すまで待ってもらう秒数。
const FollowRetryAfter = "5"

// Route は、1つの API。機能の controller が一覧にして返し、router が並べる。
// Action を書かなければ、PaaS の鍵だけで使える。書き忘れても、Workload の鍵には開かない。
type Route struct {
	Pattern string // 例: GET /api/v1/volumes/{volume_id}
	Handler http.HandlerFunc
	// Action は、Workload の鍵で使うときに要る権限。パスの {workload_id} の Workload に対して、router が確かめてから Handler を呼ぶ。
	Action rule.Action
	// Follow は、?follow=true でつなぎ続けられるか。Workload の鍵では、鍵ごとの同時の数と、1本の長さを制限する。
	Follow bool
	// Filtered は、Action の代わりに、Handler が自分で、呼び出し元の読めるものだけに絞るか(パスに {workload_id} の無い一覧)。
	// true なら Workload の鍵にも開くので、Handler は必ず auth.PrincipalFrom の ReadableNames で絞る。
	Filtered bool
}

// NextCursor は、次の cursor を応答の形にする。最後のページなら null。
func NextCursor(cursor string) *string {
	if cursor == "" {
		return nil
	}
	return &cursor
}

// TenantIDFrom は、パスの tenant_id を読む。UUID でなければ、あり得ない ID なので 404 を返す。
func TenantIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.TenantID, bool) {
	id, err := rule.ParseTenantID(request.PathValue("tenant_id"))
	if err != nil {
		WriteCommonError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// WorkloadIDFrom は、パスの workload_id を読む。UUID でなければ、あり得ない ID なので 404 を返す。
func WorkloadIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.WorkloadID, bool) {
	id, err := rule.ParseWorkloadID(request.PathValue("workload_id"))
	if err != nil {
		WriteCommonError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// ListLimit は、クエリの limit を読む。省けば fallback、1 未満か maximum を超えれば 400 を返す。
func ListLimit(writer http.ResponseWriter, request *http.Request, fallback, maximum int) (int, bool) {
	raw := request.URL.Query().Get("limit")
	if raw == "" {
		return fallback, true
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > maximum {
		message := fmt.Sprintf("1 以上 %d 以下の整数にしてください", maximum)
		WriteError(writer, http.StatusBadRequest, CodeInvalidRequest, "limit は "+message, FieldDetail{Field: "limit", Message: message})
		return 0, false
	}
	return limit, true
}

// WriteCommonError は、どの機能でも起きるエラー(入力、cursor、権限、Tenant、Workload)を、HTTP の番号とエラーの形にする。それ以外は 500。
// 機能ごとのエラーは、その機能の controller が先に見分ける。
func WriteCommonError(ctx context.Context, writer http.ResponseWriter, err error) {
	var inputErr *rule.InputError
	switch {
	case errors.As(err, &inputErr):
		WriteError(writer, http.StatusBadRequest, CodeInvalidRequest, "入力が正しくありません", LimitDetails(inputErr.Problems)...)
	case errors.Is(err, rule.ErrInvalidCursor):
		WriteError(writer, http.StatusBadRequest, CodeInvalidRequest, "cursor が正しくありません",
			FieldDetail{Field: "cursor", Message: "前の応答の next_cursor をそのまま渡してください"})
	case errors.Is(err, auth.ErrForbidden):
		WriteError(writer, http.StatusForbidden, CodeForbidden, "この操作の権限がありません")
	case errors.Is(err, rule.ErrTenantNotFound):
		WriteError(writer, http.StatusNotFound, CodeNotFound, "Tenant が見つかりません")
	case errors.Is(err, rule.ErrTenantDeleting):
		WriteError(writer, http.StatusConflict, CodeDeleting, "Tenant は削除中なので変えられません")
	case errors.Is(err, rule.ErrWorkloadNotFound):
		WriteError(writer, http.StatusNotFound, CodeNotFound, "Workload が見つかりません")
	case errors.Is(err, rule.ErrWorkloadDeleting):
		WriteError(writer, http.StatusConflict, CodeDeleting, "Workload は削除中なので変えられません")
	default:
		// 原因はログにだけ出す(DB の中の様子を応答に出さない)
		slog.ErrorContext(ctx, "API の処理に失敗しました", "error", err)
		WriteError(writer, http.StatusInternalServerError, CodeInternal, "サーバーの内部でエラーが起きました")
	}
}
