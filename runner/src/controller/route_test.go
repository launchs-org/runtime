package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeRouteService は、決めた Route かエラーを返す。
type fakeRouteService struct{ err error }

// route は決めた Route を返す。
func (fake *fakeRouteService) route() (model.Route, error) {
	return model.RestoreRoute(model.RouteRecord{ID: "r-1", TenantID: "t-1", Host: "a.example.com", Path: "/api", WorkloadID: "w-1", Port: "web"}), fake.err
}

// Create は決めた値を返す。
func (fake *fakeRouteService) Create(context.Context, sharedmodel.TenantID, model.RouteInput) (model.Route, error) {
	return fake.route()
}

// Get は決めた値を返す。
func (fake *fakeRouteService) Get(context.Context, sharedmodel.RouteID) (model.Route, error) {
	return fake.route()
}

// List は1件返す。
func (fake *fakeRouteService) List(context.Context, model.RouteQuery, string) (model.RoutePage, error) {
	route, err := fake.route()
	return model.RoutePage{Items: []model.Route{route}}, err
}

// Retarget は決めた値を返す。
func (fake *fakeRouteService) Retarget(context.Context, sharedmodel.RouteID, model.RouteChange) (model.Route, error) {
	return fake.route()
}

// Delete は決めた値を返す。
func (fake *fakeRouteService) Delete(context.Context, sharedmodel.RouteID) (model.Route, error) {
	return fake.route()
}

// TestRouteController_API は、各 API の番号と応答の形、エラーの code を確かめる。
func TestRouteController_API(test *testing.T) {
	const id = "01997a3e-0000-7000-8000-000000000001"
	const one, many = "/api/v1/routes/" + id, "/api/v1/tenants/" + id + "/routes"
	cases := []struct {
		name   string
		method string
		path   string
		body   string
		err    error
		status int
		want   string
	}{
		{"作成", http.MethodPost, many, `{"host":"a.example.com","path":"/api","workload_id":"w","port":"web"}`, nil, http.StatusAccepted, `"status":"creating"`},
		{"取得", http.MethodGet, one, "", nil, http.StatusOK, `"host":"a.example.com"`},
		{"一覧", http.MethodGet, many + "?workload_id=" + id, "", nil, http.StatusOK, `"next_cursor":null`},
		{"付け替え", http.MethodPatch, one, `{"port":"web"}`, nil, http.StatusAccepted, `"reason":null`},
		{"削除", http.MethodDelete, one, "", nil, http.StatusAccepted, `"path":"/api"`},
		{"host は変えられない", http.MethodPatch, one, `{"host":"b.example.com"}`, nil, http.StatusBadRequest, "invalid_request"},
		{"作成の本文が壊れている", http.MethodPost, many, `{`, nil, http.StatusBadRequest, "invalid_request"},
		{"無い", http.MethodGet, one, "", model.ErrRouteNotFound, http.StatusNotFound, "not_found"},
		{"ID の形でない", http.MethodDelete, "/api/v1/routes/x", "", nil, http.StatusNotFound, "not_found"},
		{"削除中", http.MethodPatch, one, `{"port":"web"}`, model.ErrRouteDeleting, http.StatusConflict, "deleting"},
		{"他の Tenant の host", http.MethodPost, many, `{}`, model.ErrHostTaken, http.StatusConflict, "host_taken"},
		{"同じ host と path", http.MethodPost, many, `{}`, model.ErrRouteConflict, http.StatusConflict, "route_conflict"},
		{"job", http.MethodPost, many, `{}`, model.ErrRouteTargetIsJob, http.StatusConflict, "route_target_not_long_running"},
		{"向け先が無い", http.MethodPost, many, `{}`, model.ErrWorkloadNotFound, http.StatusNotFound, "Workload"},
		{"向け先が削除中", http.MethodPost, many, `{}`, model.ErrWorkloadDeleting, http.StatusConflict, "deleting"},
		{"一覧の Tenant が無い", http.MethodGet, many, "", model.ErrTenantNotFound, http.StatusNotFound, "not_found"},
		{"一覧の limit", http.MethodGet, many + "?limit=0", "", nil, http.StatusBadRequest, "limit"},
		{"一覧の workload_id", http.MethodGet, many + "?workload_id=x", "", nil, http.StatusBadRequest, "workload_id"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{
				Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}),
				Instances: NewInstanceController(&fakeInstanceService{}), Logs: NewLogController(&fakeLogService{}, nil, nil),
				Volumes: NewVolumeController(&fakeVolumeService{}), Routes: NewRouteController(&fakeRouteService{err: testCase.err}),
			})
			request := httptest.NewRequestWithContext(test.Context(), testCase.method, testCase.path, strings.NewReader(testCase.body))
			request.Header.Set("Authorization", "Bearer "+testToken)
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != testCase.status || !strings.Contains(recorder.Body.String(), testCase.want) {
				test.Errorf("%d と %s のはずが %d %s でした", testCase.status, testCase.want, recorder.Code, recorder.Body.String())
			}
		})
	}
}

// TestRouteController_WorkloadConflicts は、Route のために断った Workload の操作の code を確かめる。
func TestRouteController_WorkloadConflicts(test *testing.T) {
	for want, err := range map[string]error{"route_targets_workload": model.ErrRouteTargetsWorkload, "port_used_by_route": model.ErrPortUsedByRoute} {
		recorder := httptest.NewRecorder()
		writeWorkloadError(test.Context(), recorder, err)
		if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), `"`+want+`"`) {
			test.Errorf("409 %s のはずが %d %s でした", want, recorder.Code, recorder.Body.String())
		}
	}
}
