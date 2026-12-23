package controller

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/workload/model"
)

// healthCheckCase は、ヘルスチェックの本文と、service に渡る入力の確かめ方。
type healthCheckCase struct {
	name  string
	body  string
	check func(health *model.HealthCheckInput) bool
}

// runHealthCheckCases は、本文を送って、202 になり、service に渡る入力が check を満たすことを確かめる。
func runHealthCheckCases(test *testing.T, path string, cases []healthCheckCase) {
	test.Helper()
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, path, testCase.body})
			if recorder.Code != http.StatusAccepted || !testCase.check(fake.specInput.HealthCheck) {
				test.Errorf("202 で入力が渡るはずが %d、%+v でした", recorder.Code, fake.specInput.HealthCheck)
			}
		})
	}
}

// TestWorkloadController_DeployHealthCheck は、ヘルスチェックの本文が model の入力になり、null と {} は省略として渡ることを確かめる。
func TestWorkloadController_DeployHealthCheck(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/specs"
	cases := []healthCheckCase{
		{"省略", `{"image":"nginx"}`, func(health *model.HealthCheckInput) bool { return health == nil }},
		{"null", `{"image":"nginx","health_check":null}`, func(health *model.HealthCheckInput) bool { return health == nil }},
		{"{}", `{"image":"nginx","health_check":{}}`, func(health *model.HealthCheckInput) bool {
			return health != nil && health.Readiness == nil && health.Liveness == nil
		}},
	}
	runHealthCheckCases(test, path, cases)
	cases = []healthCheckCase{
		{"readiness のすべての項目", `{"image":"nginx","health_check":{"readiness":{"type":"http","port":"web","path":"/h","initial_delay_seconds":1,"period_seconds":2,"timeout_seconds":3,"failure_threshold":4}}}`,
			func(health *model.HealthCheckInput) bool {
				probe := health.Readiness
				return health.Liveness == nil && probe.Type == "http" && probe.Port == "web" && probe.Path == "/h" &&
					*probe.InitialDelaySeconds == 1 && *probe.PeriodSeconds == 2 && *probe.TimeoutSeconds == 3 && *probe.FailureThreshold == 4
			}},
		{"liveness の command", `{"image":"nginx","health_check":{"liveness":{"type":"command","command":["a","b"]}}}`,
			func(health *model.HealthCheckInput) bool {
				return health.Readiness == nil && len(health.Liveness.Command) == 2 && health.Liveness.PeriodSeconds == nil
			}},
	}
	runHealthCheckCases(test, path, cases)
	test.Run("確認の知らない項目は 400", func(test *testing.T) {
		fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
		recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, path, `{"image":"nginx","health_check":{"readiness":{"type":"tcp","port":"web","x":1}}}`})
		if recorder.Code != http.StatusBadRequest || fake.called != "" {
			test.Errorf("400 のはずが %d でした", recorder.Code)
		}
	})
}

// TestNewSpecResponse_HealthCheck は、応答が、省いた確認を出さず、種類で使わない項目を出さないことを確かめる。
func TestNewSpecResponse_HealthCheck(test *testing.T) {
	spec, err := model.NewSpec("", model.SpecInput{
		Image: "nginx", Ports: []model.PortInput{{Name: "web", Port: 80, Protocol: "http"}},
		HealthCheck: &model.HealthCheckInput{Liveness: &model.ProbeInput{Type: "tcp", Port: "web"}},
	}, rule.Limits{MaxCount: 1, MaxCPUMillis: 4000, MaxMemoryMiB: 4096, MaxEphemeralStorageMiB: 4096, MaxDeployTimeoutSeconds: 3600})
	if err != nil {
		test.Fatal(err)
	}
	encoded, err := json.Marshal(newSpecResponse(spec))
	if err != nil {
		test.Fatal(err)
	}
	var decoded struct {
		HealthCheck map[string]map[string]any `json:"health_check"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		test.Fatal(err)
	}
	if _, has := decoded.HealthCheck["readiness"]; has || decoded.HealthCheck["liveness"]["port"] != "web" {
		test.Errorf("liveness だけが出るはずが %s でした", encoded)
	}
	if _, has := decoded.HealthCheck["liveness"]["path"]; has || decoded.HealthCheck["liveness"]["period_seconds"] != float64(10) {
		test.Errorf("path は出さず、既定値は出るはずが %s でした", encoded)
	}
	plain, _ := model.NewSpec("", model.SpecInput{Image: "nginx"}, rule.Limits{MaxCount: 1, MaxCPUMillis: 4000, MaxMemoryMiB: 4096, MaxEphemeralStorageMiB: 4096, MaxDeployTimeoutSeconds: 3600})
	encoded, _ = json.Marshal(newSpecResponse(plain))
	if json.Valid(encoded) && containsKey(encoded, "health_check") {
		test.Errorf("省いたときは health_check を出さないはずが %s でした", encoded)
	}
}

// containsKey は、JSON の一番上に key があるかを返す。
func containsKey(encoded []byte, key string) bool {
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return false
	}
	_, has := decoded[key]
	return has
}
