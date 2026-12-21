package controller

import (
	"time"

	"github.com/launchs-org/runner/model"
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

// specResponse は Spec の応答(runner/docs/openapi.yaml の Spec)。
// まだ使えない項目のうち、mounts と api_permissions は空の配列で返す。
type specResponse struct {
	Version              int               `json:"version"`
	Image                string            `json:"image"`
	ImageDigest          string            `json:"image_digest"`
	Command              []string          `json:"command,omitempty"`
	Args                 []string          `json:"args,omitempty"`
	Env                  []envResponse     `json:"env"`
	Files                []fileResponse    `json:"files"`
	Ports                []portBody        `json:"ports"`
	Resources            resourcesResponse `json:"resources"`
	StopGraceSeconds     int               `json:"stop_grace_seconds"`
	DeployTimeoutSeconds int               `json:"deploy_timeout_seconds"`
	Mounts               []struct{}        `json:"mounts"`
	APIPermissions       []struct{}        `json:"api_permissions"`
	CreatedAt            string            `json:"created_at"`
}

// newSpecResponse は Spec を応答の形にする。
// 秘密の値は、model が値を渡さない(PlainValue と PlainContent が false を返す)ので、ここで値を持つことがない。
func newSpecResponse(spec model.Spec) specResponse {
	response := specResponse{
		Version: spec.Version(), Image: spec.Image(), ImageDigest: spec.ImageDigest(), Command: spec.Command(), Args: spec.Args(),
		Env: []envResponse{}, Files: []fileResponse{}, Ports: []portBody{},
		StopGraceSeconds: spec.StopGraceSeconds(), DeployTimeoutSeconds: spec.DeployTimeoutSeconds(),
		Mounts: []struct{}{}, APIPermissions: []struct{}{}, CreatedAt: spec.CreatedAt().UTC().Format(time.RFC3339Nano),
		Resources: resourcesResponse{
			CPUMillis: spec.Resources().CPUMillis, MemoryMiB: spec.Resources().MemoryMiB, EphemeralStorageMiB: spec.Resources().EphemeralStorageMiB,
		},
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

// instanceResponse は Instance の応答(runner/docs/openapi.yaml の Instance)。
type instanceResponse struct {
	ID          string  `json:"id"`
	SpecVersion int     `json:"spec_version"`
	State       string  `json:"state"`
	Restarts    int     `json:"restarts"`
	StartedAt   *string `json:"started_at"`
	LastError   *string `json:"last_error"`
}

// newInstanceResponse は Instance を応答の形にする。
func newInstanceResponse(instance model.Instance) instanceResponse {
	var startedAt *string
	if instance.StartedAt != nil {
		text := instance.StartedAt.UTC().Format(time.RFC3339Nano)
		startedAt = &text
	}
	return instanceResponse{
		ID: instance.ID, SpecVersion: instance.SpecVersion, State: string(instance.State), Restarts: instance.Restarts,
		StartedAt: startedAt, LastError: instance.LastError,
	}
}
