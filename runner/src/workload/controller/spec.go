package controller

import (
	"net/http"
	"strconv"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/workload/model"
)

// Spec の一覧の件数の範囲(runner/docs/openapi.yaml の SpecLimit)。
// 1件が大きい(env と files を含む)ので、ほかの一覧より小さくする。
const (
	defaultSpecListLimit = 10
	maxSpecListLimit     = 20
)

// getSpec は GET /api/v1/workloads/{workload_id}/specs/{version}。版が数でなければ、あり得ない版なので 404。
func (ctrl *WorkloadController) getSpec(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.WorkloadIDFrom(writer, request)
	if !ok {
		return
	}
	// DB の版は int32 なので、超える値は「無い版」として扱う(DB への問い合わせが失敗して 500 になるのを防ぐ)。
	// 「+1」や「01」のような別の書き方も、同じ版に見えるので受け付けない
	raw := request.PathValue("version")
	version, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || version < 1 || strconv.FormatInt(version, 10) != raw {
		writeWorkloadError(request.Context(), writer, model.ErrSpecNotFound)
		return
	}
	spec, err := ctrl.workloads.GetSpec(request.Context(), id, int(version))
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusOK, newSpecResponse(spec))
}

// listSpecs は GET /api/v1/workloads/{workload_id}/specs。版の新しい順に、limit と cursor で区切る。
func (ctrl *WorkloadController) listSpecs(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.WorkloadIDFrom(writer, request)
	if !ok {
		return
	}
	limit, ok := web.ListLimit(writer, request, defaultSpecListLimit, maxSpecListLimit)
	if !ok {
		return
	}
	page, err := ctrl.workloads.ListSpecs(request.Context(), id, limit, request.URL.Query().Get("cursor"))
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	items := make([]specResponse, 0, len(page.Items))
	for _, spec := range page.Items {
		items = append(items, newSpecResponse(spec))
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}
