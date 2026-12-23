package model

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
)

// TestSpec_Job は、job の項目の既定値、範囲の端、使えない項目を確かめる。
func TestSpec_Job(test *testing.T) {
	low := testLimits()
	low.MaxJobRetries, low.MaxJobTimeoutSeconds = 1, 60
	cases := []struct {
		name    string
		spec    SpecInput
		limits  rule.Limits
		field   string // 断る項目。空なら通る
		retries int
		timeout int
	}{
		{name: "既定値", spec: SpecInput{}, limits: testLimits(), retries: 3, timeout: 3600},
		{name: "上限が既定より小さければ上限", spec: SpecInput{}, limits: low, retries: 1, timeout: 60},
		{name: "下の端", spec: SpecInput{Retries: intPtr(0), TimeoutSeconds: intPtr(1)}, limits: testLimits(), retries: 0, timeout: 1},
		{name: "上の端", spec: SpecInput{Retries: intPtr(10), TimeoutSeconds: intPtr(86400)}, limits: testLimits(), retries: 10, timeout: 86400},
		{name: "空の ports と health_check は省略と同じ", spec: SpecInput{Ports: []PortInput{}, HealthCheck: &HealthCheckInput{}}, limits: testLimits(), retries: 3, timeout: 3600},
		{name: "retries が負", spec: SpecInput{Retries: intPtr(-1)}, limits: testLimits(), field: "spec.retries"},
		{name: "retries が上限超え", spec: SpecInput{Retries: intPtr(11)}, limits: testLimits(), field: "spec.retries"},
		{name: "timeout が 0", spec: SpecInput{TimeoutSeconds: intPtr(0)}, limits: testLimits(), field: "spec.timeout_seconds"},
		{name: "timeout が上限超え", spec: SpecInput{TimeoutSeconds: intPtr(86401)}, limits: testLimits(), field: "spec.timeout_seconds"},
		{name: "ports は使えない", spec: SpecInput{Ports: []PortInput{{Name: "web", Port: 80, Protocol: "http"}}}, limits: testLimits(), field: "spec.ports"},
		{name: "health_check は使えない", spec: SpecInput{HealthCheck: &HealthCheckInput{Liveness: &ProbeInput{Type: "command", Command: []string{"true"}}}}, limits: testLimits(), field: "spec.health_check"},
		{name: "deploy_timeout_seconds は使えない", spec: SpecInput{DeployTimeoutSeconds: intPtr(60)}, limits: testLimits(), field: "spec.deploy_timeout_seconds"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			testCase.spec.Image = "nginx:1"
			request, err := NewWorkloadRequest(WorkloadInput{Name: "migrate", Type: "job", Spec: testCase.spec}, testCase.limits)
			if testCase.field != "" {
				if !hasField(problemFields(err), testCase.field) {
					test.Fatalf("%s が断られるはずが %v でした", testCase.field, err)
				}
				return
			}
			if err != nil {
				test.Fatal(err)
			}
			spec := request.Spec()
			if *spec.Retries() != testCase.retries || *spec.TimeoutSeconds() != testCase.timeout || spec.DeployTimeoutSeconds() != 0 {
				test.Errorf("retries %d、timeout %d のはずが %d、%d でした", testCase.retries, testCase.timeout, *spec.Retries(), *spec.TimeoutSeconds())
			}
		})
	}
}

// TestWorkload_Job は、job の最初の状態と、long_running だけの操作を断ることを確かめる。
func TestWorkload_Job(test *testing.T) {
	now := time.Unix(100, 0)
	request, err := NewWorkloadRequest(WorkloadInput{Name: "migrate", Type: "job", Spec: validSpecInput()}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	workload := NewWorkload("w-1", "t-1", request, now)
	if workload.Status() != WorkloadRunning || workload.Count() != nil || workload.RestartGeneration() != nil {
		test.Fatalf("job は running で、台数と再起動は無いはずが %+v でした", workload.Record())
	}
	operations := map[string]func(target *Workload) error{
		"台数":   func(target *Workload) error { return target.Scale(1, now) },
		"再起動":  func(target *Workload) error { return target.Restart(now) },
		"デプロイ": func(target *Workload) error { return target.Deploy(request.Spec(), now) },
		"巻き戻し": func(target *Workload) error { return target.Rollback(1, &SpecRecord{}, now) },
	}
	for name, operate := range operations {
		target := workload
		if err := operate(&target); !errors.Is(err, ErrNotSupportedForJob) {
			test.Errorf("%s は ErrNotSupportedForJob のはずが %v でした", name, err)
		}
		target.RequestDelete(now)
		if err := operate(&target); !errors.Is(err, rule.ErrWorkloadDeleting) {
			test.Errorf("%s は、削除中なら ErrWorkloadDeleting のはずが %v でした", name, err)
		}
	}
}
