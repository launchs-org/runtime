package controller

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestWorkloadController_RouteActions は、Workload の鍵に開く API と、要る権限が、決めたとおりであることを確かめる。
// 権限を実際に確かめるのは router(runner/src/controller/access.go)で、そのテストは router の側にある。
func TestWorkloadController_RouteActions(test *testing.T) {
	workload := "/api/v1/workloads/{workload_id}"
	list := "GET /api/v1/tenants/{tenant_id}/workloads"
	want := map[string]rule.Action{ // 空は、権限では開かないもの
		"GET " + workload: rule.ActionRead, "GET " + workload + "/specs": rule.ActionRead,
		"GET " + workload + "/specs/{version}": rule.ActionRead, "GET " + workload + "/instances": rule.ActionRead,
		"PATCH " + workload: rule.ActionScale, "POST " + workload + "/restart": rule.ActionRestart,
		"DELETE " + workload: "", "POST " + workload + "/specs": "", "POST " + workload + "/rollback": "",
		"POST /api/v1/tenants/{tenant_id}/workloads": "", list: "",
	}
	got := map[string]rule.Action{}
	routes := append(NewWorkloadController(nil, rule.ClusterDomain{}).Routes(), NewInstanceController(nil).Routes()...)
	for _, route := range routes {
		got[route.Pattern] = route.Action
		if route.Filtered != (route.Pattern == list) || route.Follow {
			test.Errorf("自分で絞るのは一覧だけのはずが、%s が %v でした", route.Pattern, route.Filtered)
		}
	}
	if !maps.Equal(got, want) || len(routes) != len(want) {
		test.Errorf("%v のはずが %v でした", want, got)
	}
}

// TestWorkloadController_ListFiltered は、一覧が、読める name だけに絞られることを確かめる。
func TestWorkloadController_ListFiltered(test *testing.T) {
	readAPI := []sharedmodel.PermissionRecord{{Action: "workload.read", Workload: "api"}}
	cases := []struct {
		name      string
		principal auth.Principal
		status    int
		names     []string
	}{
		{"api だけに絞る", auth.NewWorkloadPrincipal("key-1", validTenantID, readAPI), http.StatusOK, []string{"api"}},
		{"読める対象が無ければ 403", auth.NewWorkloadPrincipal("key-1", validTenantID, nil), http.StatusForbidden, nil},
		{"PaaS の鍵は絞らない", auth.NewPaaSPrincipal(), http.StatusOK, nil},
		{"呼び出し元が分からなければ 403", auth.Principal{}, http.StatusForbidden, nil},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake, recorder := &fakeWorkloadService{}, httptest.NewRecorder()
			ctx := auth.WithPrincipal(test.Context(), testCase.principal)
			newMux(fake, nil).ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/tenants/"+validTenantID+"/workloads", nil))
			called := fake.called != ""
			if recorder.Code != testCase.status || !slices.Equal(fake.names, testCase.names) || called != (testCase.status == http.StatusOK) {
				test.Errorf("%d、%v のはずが %d、%v でした", testCase.status, testCase.names, recorder.Code, fake.names)
			}
		})
	}
}
