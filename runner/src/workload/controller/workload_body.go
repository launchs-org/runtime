package controller

import (
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/workload/model"
	"github.com/launchs-org/shared/secret"
)

// envRequest は、要求の環境変数。
// 値は秘密かどうかに関係なく秘密の型で受ける。要求を丸ごとログに出しても、値が出ないようにするため。
// 省いた項目と null は nil になり、model が必須の不正として断る。
type envRequest struct {
	Name   string        `json:"name"`
	Value  *secret.Value `json:"value"`
	Secret bool          `json:"secret"`
}

// fileRequest は、要求のファイル。
// 中身は env の値と同じ理由で、秘密の型で受ける。
type fileRequest struct {
	Path    string        `json:"path"`
	Content *secret.Value `json:"content"`
	Secret  bool          `json:"secret"`
}

// portBody は、要求と応答で共通のポート。
type portBody struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// mountBody は、要求と応答で共通の mounts の1項目。
type mountBody struct {
	Volume   string `json:"volume"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"read_only"`
}

// resourcesRequest は、要求の資源。省いた項目は nil。
type resourcesRequest struct {
	CPUMillis           *int `json:"cpu_millis"`
	MemoryMiB           *int `json:"memory_mib"`
	EphemeralStorageMiB *int `json:"ephemeral_storage_mib"`
}

// probeRequest は、要求の1つの確認。省いた数の項目は nil。
type probeRequest struct {
	Type                string   `json:"type"`
	Port                string   `json:"port"`
	Path                string   `json:"path"`
	Command             []string `json:"command"`
	InitialDelaySeconds *int     `json:"initial_delay_seconds"`
	PeriodSeconds       *int     `json:"period_seconds"`
	TimeoutSeconds      *int     `json:"timeout_seconds"`
	FailureThreshold    *int     `json:"failure_threshold"`
}

// healthCheckRequest は、要求のヘルスチェック。null の確認は省いたのと同じ。
type healthCheckRequest struct {
	Readiness *probeRequest `json:"readiness"`
	Liveness  *probeRequest `json:"liveness"`
}

// input は、要求のヘルスチェックを model の入力にする。要求に無ければ nil。
func (body *healthCheckRequest) input() *model.HealthCheckInput {
	if body == nil {
		return nil
	}
	return &model.HealthCheckInput{Readiness: body.Readiness.input(), Liveness: body.Liveness.input()}
}

// input は、要求の確認を model の入力にする。無ければ nil。
func (body *probeRequest) input() *model.ProbeInput {
	if body == nil {
		return nil
	}
	return &model.ProbeInput{
		Type: body.Type, Port: body.Port, Path: body.Path, Command: body.Command, InitialDelaySeconds: body.InitialDelaySeconds,
		PeriodSeconds: body.PeriodSeconds, TimeoutSeconds: body.TimeoutSeconds, FailureThreshold: body.FailureThreshold,
	}
}

// imagePullAuthRequest は、要求の image_pull_auth。password は秘密の型で受ける。
type imagePullAuthRequest struct {
	Username string        `json:"username"`
	Password *secret.Value `json:"password"`
}

// input は、要求の認証情報を model の入力にする。無ければ nil。
func (body *imagePullAuthRequest) input() *model.ImagePullAuthInput {
	if body == nil {
		return nil
	}
	return &model.ImagePullAuthInput{Username: body.Username, Password: body.Password}
}

// specRequest は、要求の Spec。
type specRequest struct {
	Image                string                `json:"image"`
	Command              []string              `json:"command"`
	Args                 []string              `json:"args"`
	Env                  []envRequest          `json:"env"`
	Files                []fileRequest         `json:"files"`
	Ports                []portBody            `json:"ports"`
	Resources            *resourcesRequest     `json:"resources"`
	StopGraceSeconds     *int                  `json:"stop_grace_seconds"`
	DeployTimeoutSeconds *int                  `json:"deploy_timeout_seconds"`
	Retries              *int                  `json:"retries"`
	TimeoutSeconds       *int                  `json:"timeout_seconds"`
	Profile              string                `json:"profile"`
	ImagePullAuth        *imagePullAuthRequest `json:"image_pull_auth"`
	HealthCheck          *healthCheckRequest   `json:"health_check"`
	Mounts               []mountBody           `json:"mounts"`
	APIPermissions       []permissionBody      `json:"api_permissions"`
}

// permissionBody は、api_permissions の1項目。要求と応答で同じ形。
type permissionBody struct {
	Action   string `json:"action"`
	Workload string `json:"workload"`
}

// input は、要求の Spec を model の入力にする。
func (body specRequest) input() model.SpecInput {
	input := model.SpecInput{
		Image: body.Image, Command: body.Command, Args: body.Args,
		StopGraceSeconds: body.StopGraceSeconds, DeployTimeoutSeconds: body.DeployTimeoutSeconds,
		Retries: body.Retries, TimeoutSeconds: body.TimeoutSeconds,
		HealthCheck: body.HealthCheck.input(), ImagePullAuth: body.ImagePullAuth.input(),
		Profile: body.Profile,
	}
	if body.Resources != nil {
		input.Resources = model.ResourcesInput{
			CPUMillis: body.Resources.CPUMillis, MemoryMiB: body.Resources.MemoryMiB, EphemeralStorageMiB: body.Resources.EphemeralStorageMiB,
		}
	}
	for _, permission := range body.APIPermissions {
		input.APIPermissions = append(input.APIPermissions, auth.PermissionInput{Action: permission.Action, Workload: permission.Workload})
	}
	for _, mount := range body.Mounts {
		input.Mounts = append(input.Mounts, model.MountInput{Volume: mount.Volume, Path: mount.Path, ReadOnly: mount.ReadOnly})
	}
	for _, env := range body.Env {
		input.Env = append(input.Env, model.EnvInput{Name: env.Name, Value: env.Value, Secret: env.Secret})
	}
	for _, file := range body.Files {
		input.Files = append(input.Files, model.FileInput{Path: file.Path, Content: file.Content, Secret: file.Secret})
	}
	for _, port := range body.Ports {
		input.Ports = append(input.Ports, model.PortInput{Name: port.Name, Port: port.Port, Protocol: port.Protocol})
	}
	return input
}

// createWorkloadRequest は POST /api/v1/tenants/{tenant_id}/workloads の本文。
type createWorkloadRequest struct {
	Name  string      `json:"name"`
	Type  string      `json:"type"`
	Count *int        `json:"count"`
	Spec  specRequest `json:"spec"`
}

// scaleWorkloadRequest は PATCH /api/v1/workloads/{workload_id} の本文。
type scaleWorkloadRequest struct {
	Count *int `json:"count"`
}

// reasonResponse は、応答の理由。
type reasonResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// workloadResponse は Workload の応答(runner/docs/openapi.yaml の Workload)。
type workloadResponse struct {
	ID                  string           `json:"id"`
	TenantID            string           `json:"tenant_id"`
	Name                string           `json:"name"`
	Type                string           `json:"type"`
	PipelineID          *string          `json:"pipeline_id"` // パイプラインの step でなければ null
	Count               *int             `json:"count"`
	SpecVersion         int              `json:"spec_version"`
	ObservedSpecVersion *int             `json:"observed_spec_version"`
	RestartGeneration   *int             `json:"restart_generation"`
	Status              string           `json:"status"`
	Reasons             []reasonResponse `json:"reasons"`
	ReadyCount          int              `json:"ready_count"`
	InternalAddress     *string          `json:"internal_address"`
	ExitCode            *int             `json:"exit_code"`
	Output              *string          `json:"output"`
	FinishedAt          *string          `json:"finished_at"`
	CreatedAt           string           `json:"created_at"`
}

// newWorkloadResponse は Workload を応答の形にする。
func newWorkloadResponse(workload model.Workload, domain rule.ClusterDomain) workloadResponse {
	reasons := make([]reasonResponse, 0, len(workload.Reasons()))
	for _, reason := range workload.Reasons() {
		reasons = append(reasons, reasonResponse{Code: reason.Code, Message: reason.Message})
	}
	var finishedAt *string
	if workload.FinishedAt() != nil {
		text := workload.FinishedAt().UTC().Format(time.RFC3339Nano)
		finishedAt = &text
	}
	var pipelineID *string
	if id := workload.Record().PipelineID; id != nil {
		text := id.String()
		pipelineID = &text
	}
	return workloadResponse{
		PipelineID: pipelineID,
		ID:         workload.ID().String(), TenantID: workload.TenantID().String(), Name: workload.Name(), Type: string(workload.Type()),
		Count: workload.Count(), SpecVersion: workload.SpecVersion(), ObservedSpecVersion: workload.ObservedSpecVersion(),
		RestartGeneration: workload.RestartGeneration(), Status: string(workload.Status()), Reasons: reasons,
		ReadyCount: workload.ReadyCount(), InternalAddress: workload.InternalAddress(domain),
		ExitCode: workload.ExitCode(), Output: workload.Output(), FinishedAt: finishedAt, CreatedAt: workload.CreatedAt().UTC().Format(time.RFC3339Nano),
	}
}
