package controller

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// PipelineService は、controller が必要とするパイプラインの手順(service.PipelineService が満たす)。
type PipelineService interface {
	Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.PipelineInput) (model.Pipeline, error)
	Get(ctx context.Context, id sharedmodel.PipelineID) (model.Pipeline, error)
	List(ctx context.Context, tenantID sharedmodel.TenantID, limit int, cursor string) (model.PipelinePage, error)
	Delete(ctx context.Context, id sharedmodel.PipelineID) (model.Pipeline, error)
}

// PipelineController はパイプラインの API を担当する。
type PipelineController struct {
	pipelines PipelineService
}

// NewPipelineController は PipelineController を作る。
func NewPipelineController(pipelines PipelineService) *PipelineController {
	return &PipelineController{pipelines: pipelines}
}

// Routes は、パイプラインの API の一覧を返す。権限(Action)も Filtered も書かないので、PaaS の鍵だけで使える。
func (ctrl *PipelineController) Routes() []web.Route {
	return []web.Route{
		{Pattern: "POST /api/v1/tenants/{tenant_id}/pipelines", Handler: ctrl.create},
		{Pattern: "GET /api/v1/tenants/{tenant_id}/pipelines", Handler: ctrl.list},
		{Pattern: "GET /api/v1/pipelines/{pipeline_id}", Handler: ctrl.get},
		{Pattern: "DELETE /api/v1/pipelines/{pipeline_id}", Handler: ctrl.remove},
	}
}

// workspaceRequest は、要求の workspace。
type workspaceRequest struct {
	SizeGiB *int   `json:"size_gib"`
	Path    string `json:"path"`
}

// pipelineStepRequest は、要求の1つの step。spec は job の Spec。
type pipelineStepRequest struct {
	Name string      `json:"name"`
	Spec specRequest `json:"spec"`
}

// createPipelineRequest は POST /api/v1/tenants/{tenant_id}/pipelines の本文。
type createPipelineRequest struct {
	Name           string                `json:"name"`
	TimeoutSeconds *int                  `json:"timeout_seconds"`
	Workspace      *workspaceRequest     `json:"workspace"`
	Steps          []pipelineStepRequest `json:"steps"`
}

// input は、要求を model の入力にする。
func (body createPipelineRequest) input() model.PipelineInput {
	input := model.PipelineInput{Name: body.Name, TimeoutSeconds: body.TimeoutSeconds}
	if body.Workspace != nil {
		input.Workspace = &model.WorkspaceInput{SizeGiB: body.Workspace.SizeGiB, Path: body.Workspace.Path}
	}
	for _, step := range body.Steps {
		input.Steps = append(input.Steps, model.PipelineStepInput{Name: step.Name, Spec: step.Spec.input()})
	}
	return input
}

// workspaceResponse は、応答の workspace。
type workspaceResponse struct {
	SizeGiB int    `json:"size_gib"`
	Path    string `json:"path"`
}

// pipelineStepResponse は、応答の1つの step。詳しい中身は、workload_id で Workload の API から読む。
type pipelineStepResponse struct {
	Name       string           `json:"name"`
	WorkloadID string           `json:"workload_id"`
	Status     string           `json:"status"`
	Reasons    []reasonResponse `json:"reasons"`
	ExitCode   *int             `json:"exit_code"`
	Output     *string          `json:"output"`
	FinishedAt *string          `json:"finished_at"`
}

// pipelineResponse はパイプラインの応答(runner/docs/openapi.yaml の Pipeline)。
type pipelineResponse struct {
	ID             string                 `json:"id"`
	TenantID       string                 `json:"tenant_id"`
	Name           string                 `json:"name"`
	Status         string                 `json:"status"`
	Reason         *string                `json:"reason"`
	TimeoutSeconds int                    `json:"timeout_seconds"`
	Workspace      *workspaceResponse     `json:"workspace"`
	Steps          []pipelineStepResponse `json:"steps"`
	CreatedAt      string                 `json:"created_at"`
	FinishedAt     *string                `json:"finished_at"`
}

// timeText は、時刻を応答の形にする。nil は nil。
func timeText(at *time.Time) *string {
	if at == nil {
		return nil
	}
	text := at.UTC().Format(time.RFC3339Nano)
	return &text
}

// newPipelineResponse はパイプラインを応答の形にする。
func newPipelineResponse(pipeline model.Pipeline) pipelineResponse {
	record := pipeline.Record()
	response := pipelineResponse{
		ID: record.ID.String(), TenantID: record.TenantID.String(), Name: record.Name, Status: string(pipeline.Status()), Reason: record.Reason,
		TimeoutSeconds: record.TimeoutSeconds, Steps: []pipelineStepResponse{},
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339Nano), FinishedAt: timeText(record.FinishedAt),
	}
	if record.Workspace != nil {
		response.Workspace = &workspaceResponse{SizeGiB: record.Workspace.SizeGiB, Path: record.Workspace.Path}
	}
	for _, step := range pipeline.Steps() {
		reasons := []reasonResponse{}
		for _, reason := range step.Reasons() {
			reasons = append(reasons, reasonResponse{Code: reason.Code, Message: reason.Message})
		}
		response.Steps = append(response.Steps, pipelineStepResponse{
			Name: pipeline.StepName(step), WorkloadID: step.ID().String(), Status: string(step.Status()), Reasons: reasons,
			ExitCode: step.ExitCode(), Output: step.Output(), FinishedAt: timeText(step.FinishedAt()),
		})
	}
	return response
}

// pipelineIDFrom は、パスの pipeline_id を読む。UUID でなければ 404 を返す。
func pipelineIDFrom(writer http.ResponseWriter, request *http.Request) (sharedmodel.PipelineID, bool) {
	id, err := model.ParsePipelineID(request.PathValue("pipeline_id"))
	if err != nil {
		writePipelineError(request.Context(), writer, err)
		return "", false
	}
	return id, true
}

// create は POST /api/v1/tenants/{tenant_id}/pipelines。受け付けたら 202 を返す。
func (ctrl *PipelineController) create(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	var body createPipelineRequest
	if failure := web.DecodeJSON(writer, request, &body); failure != nil {
		failure.Write(writer)
		return
	}
	pipeline, err := ctrl.pipelines.Create(request.Context(), tenantID, body.input())
	if err != nil {
		writePipelineError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newPipelineResponse(pipeline))
}

// get は GET /api/v1/pipelines/{pipeline_id}。
func (ctrl *PipelineController) get(writer http.ResponseWriter, request *http.Request) {
	id, ok := pipelineIDFrom(writer, request)
	if !ok {
		return
	}
	pipeline, err := ctrl.pipelines.Get(request.Context(), id)
	if err != nil {
		writePipelineError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusOK, newPipelineResponse(pipeline))
}

// list は GET /api/v1/tenants/{tenant_id}/pipelines。limit と cursor で区切る。
func (ctrl *PipelineController) list(writer http.ResponseWriter, request *http.Request) {
	tenantID, ok := web.TenantIDFrom(writer, request)
	if !ok {
		return
	}
	limit, ok := web.ListLimit(writer, request, web.DefaultListLimit, web.MaxListLimit)
	if !ok {
		return
	}
	page, err := ctrl.pipelines.List(request.Context(), tenantID, limit, request.URL.Query().Get("cursor"))
	if err != nil {
		writePipelineError(request.Context(), writer, err)
		return
	}
	items := make([]pipelineResponse, 0, len(page.Items))
	for _, pipeline := range page.Items {
		items = append(items, newPipelineResponse(pipeline))
	}
	web.WriteJSON(writer, http.StatusOK, map[string]any{"items": items, "next_cursor": web.NextCursor(page.NextCursor)})
}

// remove は DELETE /api/v1/pipelines/{pipeline_id}。実行中なら中止する。削除中にも 202 を返す。
func (ctrl *PipelineController) remove(writer http.ResponseWriter, request *http.Request) {
	id, ok := pipelineIDFrom(writer, request)
	if !ok {
		return
	}
	pipeline, err := ctrl.pipelines.Delete(request.Context(), id)
	if err != nil {
		writePipelineError(request.Context(), writer, err)
		return
	}
	web.WriteJSON(writer, http.StatusAccepted, newPipelineResponse(pipeline))
}

// writePipelineError は、パイプラインに関わるエラーを HTTP の番号とエラーの形にする。
// パイプラインだけのものを先に見て、step の中身(Spec、Volume)のものは Workload と同じ対応を使う。
func writePipelineError(ctx context.Context, writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrPipelineNotFound):
		web.WriteError(writer, http.StatusNotFound, web.CodeNotFound, "パイプラインが見つかりません")
	case errors.Is(err, model.ErrPipelineNameTaken):
		web.WriteError(writer, http.StatusConflict, web.CodeNameTaken, "同じ name のパイプラインが Tenant の中にあります(削除中のものも含みます)")
	case errors.Is(err, model.ErrWorkspaceQuotaExceeded):
		web.WriteError(writer, http.StatusConflict, web.CodeQuotaExceeded, "Tenant の Volume の容量の合計が上限を超えます")
	default:
		writeSpecError(ctx, writer, err, specFields{tooLarge: "steps", image: "steps.spec.image"})
	}
}
