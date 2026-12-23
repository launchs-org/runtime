package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/history/model"
)

// fakeHistoryService は、受け取った条件を記録し、決めた1件を返す HistoryService の偽物。
type fakeHistoryService struct {
	query model.HistoryQuery
	err   error
}

// ListEvents は、1台減った履歴を返す。
func (fake *fakeHistoryService) ListEvents(_ context.Context, query model.HistoryQuery) (model.HistoryPage[model.WorkloadEvent], error) {
	fake.query = query
	status, ready, count := "running", 2, 2
	return model.HistoryPage[model.WorkloadEvent]{NextCursor: "next", Items: []model.WorkloadEvent{{
		Time: time.Date(2026, 12, 23, 6, 12, 20, 0, time.UTC), PreviousStatus: &status, PreviousReadyCount: &ready, Status: "running", ReadyCount: 1,
		Count: &count, SpecVersion: 1, Reasons: json.RawMessage(`[{"code": "crash_loop", "message": "m"}]`),
	}}}, fake.err
}

// ListExits は、終了コードと始まりの分からない終了を返す。
func (fake *fakeHistoryService) ListExits(_ context.Context, query model.HistoryQuery) (model.HistoryPage[model.InstanceExit], error) {
	fake.query = query
	return model.HistoryPage[model.InstanceExit]{Items: []model.InstanceExit{{
		Instance: "web-1", SpecVersion: 2, FinishedAt: time.Date(2026, 12, 23, 6, 12, 18, 0, time.UTC), Reason: "unknown",
	}}}, fake.err
}

// TestHistoryController_List は、条件の受け渡し、応答の形、エラーの番号を確かめる。
func TestHistoryController_List(test *testing.T) {
	workload := "/api/v1/workloads/" + "01997a3e-0000-7000-8000-000000000001"
	cases := []struct {
		name   string
		path   string
		err    error
		status int
		want   string
		limit  int
	}{
		{"状態の履歴", workload + "/events", nil, 200, `{"items":[{"time":"2026-12-23T06:12:20Z","previous_status":"running","previous_ready_count":2,"status":"running","ready_count":1,"count":2,"spec_version":1,"restart_generation":null,"reasons":[{"code":"crash_loop","message":"m"}]}],"next_cursor":"next"}`, 100},
		{"終わった Instance", workload + "/instance-exits?limit=5", nil, 200, `{"items":[{"instance":"web-1","spec_version":2,"started_at":null,"finished_at":"2026-12-23T06:12:18Z","exit_code":null,"reason":"unknown"}],"next_cursor":null}`, 5},
		{"limit が範囲の外", workload + "/events?limit=1001", nil, 400, "limit", 0},
		{"cursor が壊れている", workload + "/instance-exits?cursor=x", nil, 400, "cursor", 0},
		{"Workload が無い", workload + "/events", rule.ErrWorkloadNotFound, 404, "", 100},
		{"終わった Instance で Workload が無い", workload + "/instance-exits", rule.ErrWorkloadNotFound, 404, "", 100},
		{"ID の形でない", "/api/v1/workloads/x/events", nil, 404, "", 0},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeHistoryService{err: testCase.err}
			mux := http.NewServeMux()
			for _, route := range NewHistoryController(fake).Routes() {
				mux.HandleFunc(route.Pattern, route.Handler)
			}
			request := httptest.NewRequestWithContext(test.Context(), http.MethodGet, testCase.path, nil)
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, request)
			if recorder.Code != testCase.status || !strings.Contains(recorder.Body.String(), testCase.want) {
				test.Errorf("%d と %s のはずが %d %s でした", testCase.status, testCase.want, recorder.Code, recorder.Body.String())
			}
			if fake.query.Limit != testCase.limit {
				test.Errorf("limit は %d のはずが %d でした", testCase.limit, fake.query.Limit)
			}
		})
	}
}

// TestHistoryController_Actions は、Workload の鍵で使うときに、読む権限を求めることを確かめる。
func TestHistoryController_Actions(test *testing.T) {
	routes := NewHistoryController(nil).Routes()
	if len(routes) != 2 {
		test.Fatalf("2 つのはずが %d でした", len(routes))
	}
	for _, route := range routes {
		if route.Action != rule.ActionRead {
			test.Errorf("%s は %s のはずが %q でした", route.Pattern, rule.ActionRead, route.Action)
		}
	}
}
