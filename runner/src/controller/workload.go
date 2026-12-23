package controller

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// WorkloadService は、controller が必要とする Workload と Spec の手順(service.WorkloadService が満たす)。
type WorkloadService interface {
	Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.WorkloadInput) (model.Workload, error)
	Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error)
	List(ctx context.Context, tenantID sharedmodel.TenantID, limit int, cursor string, names []string) (model.WorkloadPage, error)
	Scale(ctx context.Context, id sharedmodel.WorkloadID, count *int) (model.Workload, error)
	Delete(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error)
	Restart(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error)
	Deploy(ctx context.Context, id sharedmodel.WorkloadID, input model.SpecInput) (model.Workload, error)
	Rollback(ctx context.Context, id sharedmodel.WorkloadID, version model.SpecVersion) (model.Workload, error)
	GetSpec(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.Spec, error)
	ListSpecs(ctx context.Context, id sharedmodel.WorkloadID, limit int, cursor string) (model.SpecPage, error)
}

// WorkloadController は Workload と Spec の API を担当する。
type WorkloadController struct {
	workloads WorkloadService
	domain    model.ClusterDomain // internal_address を組み立てるのに使う
}

// NewWorkloadController は WorkloadController を作る。
func NewWorkloadController(workloads WorkloadService, domain model.ClusterDomain) *WorkloadController {
	return &WorkloadController{workloads: workloads, domain: domain}
}

// create は POST /api/v1/tenants/{tenant_id}/workloads。受け付けたら 202 を返す(反映は reconciler が後で行う)。
func (ctrl *WorkloadController) create(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	var body createWorkloadRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	input := model.WorkloadInput{Name: body.Name, Type: body.Type, Count: body.Count, Spec: body.Spec.input()}
	workload, err := ctrl.workloads.Create(request.Context(), tenantID, input)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newWorkloadResponse(workload, ctrl.domain))
}

// get は GET /api/v1/workloads/{workload_id}。
func (ctrl *WorkloadController) get(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	workload, err := ctrl.workloads.Get(request.Context(), id)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusOK, newWorkloadResponse(workload, ctrl.domain))
}

// list は GET /api/v1/tenants/{tenant_id}/workloads。limit と cursor で区切る。
func (ctrl *WorkloadController) list(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	limit, ok := web.ListLimit(writer, request, web.DefaultListLimit, web.MaxListLimit)
	if !ok {
		return
	}
	// Workload の鍵なら、権限のあるものだけにする
	names, err := principalFrom(request.Context()).ReadableNames(tenantID)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	page, err := ctrl.workloads.List(request.Context(), tenantID, limit, request.URL.Query().Get("cursor"), names)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	items := make([]workloadResponse, 0, len(page.Items))
	for _, workload := range page.Items {
		items = append(items, newWorkloadResponse(workload, ctrl.domain))
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}

// scale は PATCH /api/v1/workloads/{workload_id}。台数だけを変える。
func (ctrl *WorkloadController) scale(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	var body scaleWorkloadRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	workload, err := ctrl.workloads.Scale(request.Context(), id, body.Count)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newWorkloadResponse(workload, ctrl.domain))
}

// remove は DELETE /api/v1/workloads/{workload_id}。削除中の Workload にも 202 を返す。
func (ctrl *WorkloadController) remove(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	workload, err := ctrl.workloads.Delete(request.Context(), id)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newWorkloadResponse(workload, ctrl.domain))
}

// restart は POST /api/v1/workloads/{workload_id}/restart。中身を変えずに入れ替える。本文は読まない。
func (ctrl *WorkloadController) restart(writer http.ResponseWriter, request *http.Request) {
	id, ok := workloadIDFrom(writer, request)
	if !ok {
		return
	}
	workload, err := ctrl.workloads.Restart(request.Context(), id)
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newWorkloadResponse(workload, ctrl.domain))
}

// workloadIDFrom は、パスの workload_id を読む。UUID でなければ、あり得ない ID なので 404 を返す。
func workloadIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.WorkloadID, bool) {
	id, err := model.ParseWorkloadID(request.PathValue("workload_id"))
	if err != nil {
		writeWorkloadError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// writeWorkloadError は、Workload に関わるエラーを HTTP の番号とエラーの形にする。
// 先に Workload 固有のものを見て、それ以外(入力の不正、cursor、Tenant、内部エラー)は web.WriteCommonError に任せる。
// エラーの code への対応は、controller だけが持つ(dev-docs/conventions.md)。
func writeWorkloadError(ctx context.Context, writer http.ResponseWriter, err error) {
	writeSpecError(ctx, writer, err, specFields{tooLarge: "spec", image: "spec.image"})
}

// specFields は、Spec の入力の誤りを、応答の details のどの項目の場所として返すかを決める。
// Workload の作成は Spec が本文の中の spec にあり、デプロイは Spec が本文の一番上にあるので、場所が違う。
type specFields struct {
	tooLarge string // env と files の合計が大きすぎるときの場所
	image    string // イメージが見つからないときの場所
}

// writeSpecError は、writeWorkloadError の本体。Spec の場所の違い(specFields)だけを呼ぶ側が決め、番号と code の対応は1か所にする。
func writeSpecError(ctx context.Context, writer http.ResponseWriter, err error, fields specFields) {
	if writeRelationConflict(writer, err) {
		return
	}
	switch {
	case errors.Is(err, model.ErrForbidden):
		web.WriteError(writer, http.StatusForbidden, web.CodeForbidden, "この操作の権限がありません")
	case errors.Is(err, model.ErrWorkloadNotFound):
		web.WriteError(writer, http.StatusNotFound, web.CodeNotFound, "Workload が見つかりません")
	case errors.Is(err, model.ErrSpecNotFound):
		web.WriteError(writer, http.StatusNotFound, web.CodeNotFound, "Spec の版が見つかりません")
	case errors.Is(err, model.ErrWorkloadDeleting):
		web.WriteError(writer, http.StatusConflict, web.CodeDeleting, "Workload は削除中なので変えられません")
	case errors.Is(err, model.ErrNotSupportedForJob):
		web.WriteError(writer, http.StatusConflict, web.CodeNotSupportedForJob, "job にはできない操作です")
	case errors.Is(err, model.ErrNameTaken):
		web.WriteError(writer, http.StatusConflict, web.CodeNameTaken, "同じ name の Workload が Tenant の中にあります(削除中のものも含みます)")
	case errors.Is(err, model.ErrQuotaExceeded):
		web.WriteError(writer, http.StatusConflict, web.CodeQuotaExceeded, "Tenant の Workload の数が上限に達しています")
	case errors.Is(err, model.ErrSpecTooLarge):
		web.WriteError(writer, http.StatusBadRequest, web.CodeSpecTooLarge, "env と files の合計が 1MiB を超えています",
			web.FieldDetail{Field: fields.tooLarge, Message: "env の value と files の content の合計を 1MiB 以下にしてください"})
	case errors.Is(err, model.ErrImageNotFound):
		web.WriteError(writer, http.StatusBadRequest, web.CodeImageNotFound, "イメージがレジストリに見つかりません",
			web.FieldDetail{Field: fields.image, Message: "イメージの名前とタグを確かめてください"})
	case errors.Is(err, model.ErrRegistryUnavailable):
		// 原因(レジストリの応答など)はログにだけ出す
		slog.WarnContext(ctx, "レジストリに問い合わせられませんでした", "error", err)
		web.WriteError(writer, http.StatusBadGateway, web.CodeRegistryUnavailable, "レジストリに問い合わせられません。しばらくしてからやり直してください")
	case errors.Is(err, model.ErrClusterUnavailable):
		slog.ErrorContext(ctx, "Kubernetes に問い合わせられませんでした", "error", err)
		web.WriteError(writer, http.StatusServiceUnavailable, web.CodeClusterUnavailable, "Kubernetes に接続できません")
	default:
		web.WriteCommonError(ctx, writer, err)
	}
}

// writeRelationConflict は、Workload に関わる Route と Volume のために断ったエラーなら、応答を書いて true を返す。
func writeRelationConflict(writer http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, model.ErrRouteTargetsWorkload):
		web.WriteError(writer, http.StatusConflict, web.CodeRouteTargetsWorkload, "Route が向いているので削除できません。先に Route を消すか付け替えてください")
	case errors.Is(err, model.ErrPortUsedByRoute):
		web.WriteError(writer, http.StatusConflict, web.CodePortUsedByRoute, "Route が使っている http のポートが無くなります。先に Route を消すか付け替えてください")
	case errors.Is(err, model.ErrMountVolumeMissing):
		web.WriteError(writer, http.StatusConflict, web.CodeVolumeNotFound, "マウントする Volume がありません(削除中も含みます)")
	case errors.Is(err, model.ErrVolumeInUse):
		web.WriteError(writer, http.StatusConflict, web.CodeVolumeInUse, "専有の Volume を他の Workload が使っています")
	case errors.Is(err, model.ErrDedicatedVolumeCount):
		web.WriteError(writer, http.StatusConflict, web.CodeDedicatedVolumeCount, "専有の Volume を使う Workload の count は 1 までです")
	default:
		return false
	}
	return true
}
