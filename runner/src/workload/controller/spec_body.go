package controller

import (
	"time"

	"github.com/launchs-org/runner/workload/model"
)

// envResponse は、応答の環境変数。秘密の値は、value の項目そのものを入れない(null でも空でもない)。
type envResponse struct {
	Name   string  `json:"name"`
	Value  *string `json:"value,omitempty"`
	Secret bool    `json:"secret"`
}

// fileResponse は、応答のファイル。秘密の値は、content の項目そのものを入れない。
type fileResponse struct {
	Path    string  `json:"path"`
	Content *string `json:"content,omitempty"`
	Secret  bool    `json:"secret"`
}

// resourcesResponse は、応答の資源。
type resourcesResponse struct {
	CPUMillis           int `json:"cpu_millis"`
	MemoryMiB           int `json:"memory_mib"`
	EphemeralStorageMiB int `json:"ephemeral_storage_mib"`
}

// probeResponse は、応答の1つの確認。種類で使わない項目は入れない。
type probeResponse struct {
	Type                string   `json:"type"`
	Port                string   `json:"port,omitempty"`
	Path                string   `json:"path,omitempty"`
	Command             []string `json:"command,omitempty"`
	InitialDelaySeconds int      `json:"initial_delay_seconds"`
	PeriodSeconds       int      `json:"period_seconds"`
	TimeoutSeconds      int      `json:"timeout_seconds"`
	FailureThreshold    int      `json:"failure_threshold"`
}

// healthCheckResponse は、応答のヘルスチェック。省いた確認は入れない(readiness を省いたときの確認は、応答にも出さない)。
type healthCheckResponse struct {
	Readiness *probeResponse `json:"readiness,omitempty"`
	Liveness  *probeResponse `json:"liveness,omitempty"`
}

// newProbeResponse は確認を応答の形にする。省かれていれば nil。
func newProbeResponse(probe *model.Probe) *probeResponse {
	if probe == nil {
		return nil
	}
	return &probeResponse{
		Type: probe.Type(), Port: probe.Port(), Path: probe.Path(), Command: probe.Command(),
		InitialDelaySeconds: probe.InitialDelaySeconds(), PeriodSeconds: probe.PeriodSeconds(),
		TimeoutSeconds: probe.TimeoutSeconds(), FailureThreshold: probe.FailureThreshold(),
	}
}

// specResponse は Spec の応答(runner/docs/openapi.yaml の Spec)。
type specResponse struct {
	Version              int                  `json:"version"`
	Image                string               `json:"image"`
	ImageDigest          string               `json:"image_digest"`
	Command              []string             `json:"command,omitempty"`
	Args                 []string             `json:"args,omitempty"`
	Env                  []envResponse        `json:"env"`
	Files                []fileResponse       `json:"files"`
	Ports                []portBody           `json:"ports"`
	Resources            resourcesResponse    `json:"resources"`
	HealthCheck          *healthCheckResponse `json:"health_check,omitempty"`
	StopGraceSeconds     int                  `json:"stop_grace_seconds"`
	DeployTimeoutSeconds int                  `json:"deploy_timeout_seconds,omitempty"` // long_running だけ
	Retries              *int                 `json:"retries,omitempty"`                // job だけ
	TimeoutSeconds       *int                 `json:"timeout_seconds,omitempty"`        // job だけ
	Mounts               []mountBody          `json:"mounts"`
	APIPermissions       []permissionBody     `json:"api_permissions"`
	Profile              string               `json:"profile,omitempty"` // 指定したときだけ
	CreatedAt            string               `json:"created_at"`
}

// newSpecResponse は Spec を応答の形にする。
// 秘密の値は、model が値を渡さない(PlainValue と PlainContent が false を返す)ので、ここで値を持つことがない。
func newSpecResponse(spec model.Spec) specResponse {
	response := specResponse{
		Version: spec.Version(), Image: spec.Image().String(), ImageDigest: spec.ImageDigest().String(), Command: spec.Command(), Args: spec.Args(),
		Env: []envResponse{}, Files: []fileResponse{}, Ports: []portBody{},
		StopGraceSeconds: spec.StopGraceSeconds(), DeployTimeoutSeconds: spec.DeployTimeoutSeconds(), Retries: spec.Retries(), TimeoutSeconds: spec.TimeoutSeconds(),
		Mounts: []mountBody{}, APIPermissions: []permissionBody{}, Profile: string(spec.Profile()), CreatedAt: spec.CreatedAt().UTC().Format(time.RFC3339Nano),
		Resources: resourcesResponse{
			CPUMillis: spec.Resources().CPUMillis, MemoryMiB: spec.Resources().MemoryMiB, EphemeralStorageMiB: spec.Resources().EphemeralStorageMiB,
		},
	}
	if health := spec.HealthCheck(); !health.IsEmpty() {
		response.HealthCheck = &healthCheckResponse{Readiness: newProbeResponse(health.Readiness()), Liveness: newProbeResponse(health.Liveness())}
	}
	for _, mount := range spec.Mounts() {
		response.Mounts = append(response.Mounts, mountBody{Volume: mount.Volume(), Path: mount.Path(), ReadOnly: mount.ReadOnly()})
	}
	for _, permission := range spec.APIPermissions() {
		response.APIPermissions = append(response.APIPermissions, permissionBody{Action: string(permission.Action()), Workload: permission.Workload()})
	}
	for _, env := range spec.Env() {
		item := envResponse{Name: env.Name(), Secret: env.IsSecret()}
		if value, ok := env.PlainValue(); ok {
			item.Value = &value
		}
		response.Env = append(response.Env, item)
	}
	for _, file := range spec.Files() {
		item := fileResponse{Path: file.Path(), Secret: file.IsSecret()}
		if content, ok := file.PlainContent(); ok {
			item.Content = &content
		}
		response.Files = append(response.Files, item)
	}
	for _, port := range spec.Ports() {
		response.Ports = append(response.Ports, portBody{Name: port.Name().String(), Port: port.Number(), Protocol: string(port.Protocol())})
	}
	return response
}
