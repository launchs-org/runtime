package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/log/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeLogService は、受け取った入力を記録する LogService の偽物。
type fakeLogService struct {
	input model.LogQueryInput
	err   error
}

// page は決めた1行を返す。
func (fake *fakeLogService) page(input model.LogQueryInput) (model.LogPage, error) {
	fake.input = input
	entry := model.LogEntry{
		ID: 1, Time: time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC), WorkloadID: "w-1",
		Instance: "pod", SpecVersion: 2, Stream: model.LogStdout, Message: "<hello>",
	}
	return model.LogPage{Items: []model.LogEntry{entry}}, fake.err
}

// ListByWorkload は記録して返す。
func (fake *fakeLogService) ListByWorkload(_ context.Context, _ sharedmodel.WorkloadID, input model.LogQueryInput) (model.LogPage, error) {
	return fake.page(input)
}

// ListByTenant は記録して返す。
func (fake *fakeLogService) ListByTenant(_ context.Context, _ sharedmodel.TenantID, input model.LogQueryInput) (model.LogPage, error) {
	return fake.page(input)
}

// newMux は、controller の API の一覧だけを並べる。
func newMux(ctrl *LogController) http.Handler {
	mux := http.NewServeMux()
	for _, route := range ctrl.Routes() {
		mux.HandleFunc(route.Pattern, route.Handler)
	}
	return mux
}

// TestLogController_Routes は、Workload の鍵に、Workload のログだけを、ログの権限と追尾の制限を付けて開くことを確かめる。
func TestLogController_Routes(test *testing.T) {
	for _, route := range NewLogController(nil, nil, nil).Routes() {
		if route.Pattern == "GET /api/v1/tenants/{tenant_id}/logs" {
			if route.Action != "" {
				test.Errorf("Tenant のログは開かないはずが %q でした", route.Action)
			}
			continue
		}
		if route.Action != rule.ActionLogs || !route.Follow {
			test.Errorf("%s は、ログの権限と追尾の制限が付くはずが %+v でした", route.Pattern, route)
		}
	}
}

// TestLogController_List は、クエリの受け渡し、応答の形、エラーの番号を確かめる。
func TestLogController_List(test *testing.T) {
	const id = "01997a3e-0000-7000-8000-000000000001"
	cases := []struct {
		name   string
		path   string
		err    error
		status int
		want   []string
		absent string
	}{
		{name: "Workload のログ", path: "/api/v1/workloads/" + id + "/logs?since=a&stream=b&limit=5", status: http.StatusOK,
			want: []string{`"message":"<hello>"`, `"partial":false`, `"next_cursor":null`, `"spec_version":2`}, absent: "workload_id"},
		{name: "Tenant のログは workload_id を返し、follow は見ない", path: "/api/v1/tenants/" + id + "/logs?since=a&stream=b&limit=5&follow=true",
			status: http.StatusOK, want: []string{`"workload_id":"w-1"`}},
		{name: "limit が範囲の外", path: "/api/v1/workloads/" + id + "/logs?limit=10001", status: http.StatusBadRequest, want: []string{"limit"}},
		{name: "Tenant の limit が範囲の外", path: "/api/v1/tenants/" + id + "/logs?limit=0", status: http.StatusBadRequest, want: []string{"limit"}},
		{name: "Workload が無い", path: "/api/v1/workloads/" + id + "/logs", err: rule.ErrWorkloadNotFound, status: http.StatusNotFound},
		{name: "Tenant が無い", path: "/api/v1/tenants/" + id + "/logs", err: rule.ErrTenantNotFound, status: http.StatusNotFound},
		{name: "cursor が不正", path: "/api/v1/workloads/" + id + "/logs", err: rule.ErrInvalidCursor, status: http.StatusBadRequest, want: []string{"cursor"}},
		{name: "ID の形でない", path: "/api/v1/workloads/x/logs", status: http.StatusNotFound},
		{name: "Tenant の ID の形でない", path: "/api/v1/tenants/x/logs", status: http.StatusNotFound},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeLogService{err: testCase.err}
			router := newMux(NewLogController(fake, nil, time.Now))
			request := httptest.NewRequestWithContext(test.Context(), http.MethodGet, testCase.path, nil)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			body := recorder.Body.String()
			if recorder.Code != testCase.status {
				test.Fatalf("%d のはずが %d でした: %s", testCase.status, recorder.Code, body)
			}
			for _, want := range testCase.want {
				if !strings.Contains(body, want) {
					test.Errorf("%s を含むはずが %s でした", want, body)
				}
			}
			if testCase.absent != "" && strings.Contains(body, testCase.absent) {
				test.Errorf("%s を含まないはずが %s でした", testCase.absent, body)
			}
			if testCase.status == http.StatusOK && (fake.input.Since != "a" || fake.input.Stream != "b" || fake.input.Limit != 5 || fake.input.Follow != "") {
				test.Errorf("クエリの値が渡るはずが %+v でした", fake.input)
			}
		})
	}
}
