package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/usage/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeUsageService は、受け取った条件を記録し、決めた使用量かエラーを返す偽物。
type fakeUsageService struct {
	input model.QueryInput
	err   error
}

func (fake *fakeUsageService) Read(_ context.Context, _ sharedmodel.WorkloadID, input model.QueryInput) (model.Usage, error) {
	fake.input = input
	at, received := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), int64(5)
	return model.Usage{
		Query: model.Query{Since: at, Until: at.Add(time.Hour), Step: 30 * time.Second}, Resources: model.Resources{CPUMillis: 500, MemoryMiB: 256},
		Points: []model.Point{{Time: at, Instances: 1, CPUMicrosAvg: 1500, CPUMicrosMax: 264, MemoryAvg: 10, MemoryMax: 20, ReceivedBytes: &received}},
	}, fake.err
}

// TestUsageController_Read は、クエリの読み方、応答の形、エラーの番号と、Workload の鍵に開いていないことを確かめる。
func TestUsageController_Read(test *testing.T) {
	const workload = "/api/v1/workloads/01997a3e-0000-7000-8000-000000000001/usage"
	cases := []struct {
		name   string
		path   string
		err    error
		status int
		want   []string
	}{
		{name: "使用量を返す", path: workload + "?since=2026-12-25T00:00:00Z&until=2026-12-25T01:00:00Z&step=30", status: http.StatusOK, want: []string{
			`"step_seconds":30`, `"resources":{"cpu_millis":500,"memory_mib":256}`, `"time":"2026-12-25T00:00:00Z"`, `"cpu_millis_avg":1.5`, `"cpu_millis_max":0.264`,
			`"memory_bytes_max":20`, `"received_bytes":5`, `"sent_bytes":null`,
		}},
		{name: "間違いは、まとめて返す", path: workload + "?since=x&step=y", status: http.StatusBadRequest, want: []string{`"since"`, `"step"`}},
		{name: "範囲の間違いは 400", path: workload, err: rule.NewInputError("step", "m"), status: http.StatusBadRequest, want: []string{`"step"`}},
		{name: "Workload が無ければ 404", path: workload, err: rule.ErrWorkloadNotFound, status: http.StatusNotFound},
		{name: "ID の形が違えば 404 か 400", path: "/api/v1/workloads/x/usage", status: http.StatusNotFound},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeUsageService{err: testCase.err}
			mux := http.NewServeMux()
			for _, route := range NewUsageController(fake).Routes() {
				if route.Action != "" {
					test.Error("Workload の鍵には開かないはずです")
				}
				mux.HandleFunc(route.Pattern, route.Handler)
			}
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequestWithContext(test.Context(), http.MethodGet, testCase.path, nil))
			if recorder.Code != testCase.status {
				test.Fatalf("%d のはずが %d でした: %s", testCase.status, recorder.Code, recorder.Body)
			}
			for _, want := range testCase.want {
				if !strings.Contains(recorder.Body.String(), want) {
					test.Errorf("応答に %s がありません: %s", want, recorder.Body)
				}
			}
			if testCase.status == http.StatusOK && (fake.input.Since == nil || fake.input.Until == nil || *fake.input.StepSeconds != 30) {
				test.Errorf("条件が渡っていません: %+v", fake.input)
			}
		})
	}
}
