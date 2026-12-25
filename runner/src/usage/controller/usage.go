// Package controller は、使用量の API の入出力を担当する。手順は service に任せる。
package controller

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/usage/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// UsageService は、controller が必要とする使用量の手順(service.UsageService が満たす)。
type UsageService interface {
	Read(ctx context.Context, id sharedmodel.WorkloadID, input model.QueryInput) (model.Usage, error)
}

// UsageController は、使用量の API を担当する。
type UsageController struct {
	usage UsageService
}

// NewUsageController は UsageController を作る。
func NewUsageController(usage UsageService) *UsageController {
	return &UsageController{usage: usage}
}

// Routes は、使用量の API の一覧を返す。Action を書かないので、Workload の鍵では使えない。
func (ctrl *UsageController) Routes() []web.Route {
	return []web.Route{{Pattern: "GET /api/v1/workloads/{workload_id}/usage", Handler: ctrl.read}}
}

// usageResponse は、使用量の応答(runner/docs/openapi.yaml の Usage)。
type usageResponse struct {
	Since       string            `json:"since"`
	Until       string            `json:"until"`
	StepSeconds int               `json:"step_seconds"`
	Resources   resourcesResponse `json:"resources"`
	Points      []pointResponse   `json:"points"`
}

// resourcesResponse は、Instance 1 つに割り当てた量。
type resourcesResponse struct {
	CPUMillis int `json:"cpu_millis"`
	MemoryMiB int `json:"memory_mib"`
}

// pointResponse は、グラフの 1 つの点。
type pointResponse struct {
	Time           string  `json:"time"`
	Instances      int     `json:"instances"`
	CPUMillisAvg   float64 `json:"cpu_millis_avg"`
	CPUMillisMax   float64 `json:"cpu_millis_max"`
	MemoryBytesAvg int64   `json:"memory_bytes_avg"`
	MemoryBytesMax int64   `json:"memory_bytes_max"`
	ReceivedBytes  *int64  `json:"received_bytes"`
	SentBytes      *int64  `json:"sent_bytes"`
}

// microsPerMilli は、CPU の値を、100 万分の 1 コアから 1000 分の 1 コアに直す割る数。
const microsPerMilli = 1000

// read は GET /api/v1/workloads/{workload_id}/usage。
func (ctrl *UsageController) read(writer http.ResponseWriter, request *http.Request) {
	id, ok := web.WorkloadIDFrom(writer, request)
	if !ok {
		return
	}
	input, err := queryInputFrom(request.URL.Query())
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	usage, err := ctrl.usage.Read(request.Context(), id, input)
	if err != nil {
		web.WriteCommonError(request.Context(), writer, err)
		return
	}
	points := make([]pointResponse, 0, len(usage.Points))
	for _, point := range usage.Points {
		points = append(points, pointResponse{
			Time: point.Time.UTC().Format(time.RFC3339), Instances: point.Instances,
			CPUMillisAvg: float64(point.CPUMicrosAvg) / microsPerMilli, CPUMillisMax: float64(point.CPUMicrosMax) / microsPerMilli,
			MemoryBytesAvg: point.MemoryAvg, MemoryBytesMax: point.MemoryMax, ReceivedBytes: point.ReceivedBytes, SentBytes: point.SentBytes,
		})
	}
	web.WriteJSON(writer, http.StatusOK, usageResponse{
		Since: usage.Query.Since.UTC().Format(time.RFC3339Nano), Until: usage.Query.Until.UTC().Format(time.RFC3339Nano),
		StepSeconds: int(usage.Query.Step / time.Second), Resources: resourcesResponse(usage.Resources), Points: points,
	})
}

// queryInputFrom は、クエリの since、until、step を読む。間違いは、まとめて返す。
func queryInputFrom(values url.Values) (model.QueryInput, error) {
	var input model.QueryInput
	var problems rule.Problems
	for _, item := range []struct {
		name   string
		target **time.Time
	}{{"since", &input.Since}, {"until", &input.Until}} {
		raw := values.Get(item.name)
		if raw == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			problems.Add(item.name, "2026-12-22T09:00:00Z のような時刻(RFC 3339)にしてください")
			continue
		}
		*item.target = &parsed
	}
	if raw := values.Get("step"); raw != "" {
		step, err := strconv.Atoi(raw)
		if err != nil {
			problems.Add("step", "秒を整数で書いてください")
		}
		input.StepSeconds = &step
	}
	return input, problems.Err()
}
