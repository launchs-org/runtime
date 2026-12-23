package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// validTenantID は、パスに入れる、UUID の形の Tenant の ID。
const validTenantID = "0190a1b2-0000-7000-8000-000000000001"

// workloadToken は、偽物の認証が Workload の鍵とみなす文字列。
const workloadToken = "lk_test"

// fakeAccess は、認証、権限、回数の制限の偽物。
type fakeAccess struct {
	principal    auth.Principal
	authErr      error
	denied       bool // 権限の確認で断る
	limited      bool // 回数の制限で断る
	followDenied bool
	actions      []rule.Action // 確かめた操作
	follows      int           // 始めて、まだ終えていない追尾
}

// Authenticate は、workloadToken なら Workload の鍵、testToken なら PaaS の鍵とする。
func (fake *fakeAccess) Authenticate(_ context.Context, token string) (auth.Principal, error) {
	switch {
	case fake.authErr != nil:
		return auth.Principal{}, fake.authErr
	case token == workloadToken:
		return fake.principal, nil
	case token == testToken:
		return auth.NewPaaSPrincipal(), nil
	default:
		return auth.Principal{}, auth.ErrUnauthorized
	}
}

// Authorize は、確かめた操作を記録する。
func (fake *fakeAccess) Authorize(_ context.Context, _ auth.Principal, action rule.Action, _ sharedmodel.WorkloadID) error {
	fake.actions = append(fake.actions, action)
	if fake.denied {
		return auth.ErrForbidden
	}
	return nil
}

// Allow は、決めたとおりに返す。
func (fake *fakeAccess) Allow(string) (int, bool) { return 7, !fake.limited }

// StartFollow は、始めた数を数える。
func (fake *fakeAccess) StartFollow(string) bool {
	if fake.followDenied {
		return false
	}
	fake.follows++
	return true
}

// EndFollow は、終えた分を引く。
func (fake *fakeAccess) EndFollow(string) { fake.follows-- }

// fakeFeature は、権限を書いた API、書いていない API、追尾のある API を1つずつ持つ機能の偽物。
type fakeFeature struct{}

// Routes は、どれも 200 を返す API の一覧を返す。
func (fakeFeature) Routes() []web.Route {
	succeed := func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusOK) }
	return []web.Route{
		{Pattern: "GET /api/v1/workloads/{workload_id}/opened", Handler: succeed, Action: rule.ActionRead},
		{Pattern: "GET /api/v1/workloads/{workload_id}/closed", Handler: succeed},
		{Pattern: "GET /api/v1/workloads/{workload_id}/followed", Handler: succeed, Action: rule.ActionLogs, Follow: true},
	}
}

// callWithKey は、鍵を付けて API を呼ぶ。target は「メソッド パス」。
func callWithKey(test *testing.T, access *fakeAccess, workloads *fakeWorkloadService, token, target string) *httptest.ResponseRecorder {
	test.Helper()
	router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: access, Authorizer: access, Limiter: access}, Controllers{
		Workloads: NewWorkloadController(workloads, model.ClusterDomain{}),
		Instances: NewInstanceController(&fakeInstanceService{}), Features: []Feature{fakeFeature{}},
	})
	method, path, _ := strings.Cut(target, " ")
	body := ""
	if method == http.MethodPatch {
		body = `{"count":2}`
	}
	request := httptest.NewRequestWithContext(test.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// newWorkloadPrincipal は、validTenantID の、権限を持つ呼び出し元を作る。
func newWorkloadPrincipal(permissions ...sharedmodel.PermissionRecord) auth.Principal {
	return auth.NewWorkloadPrincipal("key-1", validTenantID, permissions)
}

// TestAccess_WorkloadKeyRoutes は、Workload の鍵で使える API が決めたものだけで、それぞれ正しい操作の権限を確かめることを見る。
func TestAccess_WorkloadKeyRoutes(test *testing.T) {
	workload := "/api/v1/workloads/" + validWorkloadID
	tenant := "/api/v1/tenants/" + validTenantID
	cases := []struct {
		method string
		path   string
		action rule.Action // 空なら、権限によらず 403
	}{
		{http.MethodGet, workload, rule.ActionRead},
		{http.MethodGet, workload + "/specs", rule.ActionRead},
		{http.MethodGet, workload + "/specs/1", rule.ActionRead},
		{http.MethodGet, workload + "/instances", rule.ActionRead},
		{http.MethodGet, workload + "/opened", rule.ActionRead}, // 機能が権限を書いたもの
		{http.MethodGet, workload + "/closed", ""},              // 機能が権限を書いていないもの
		{http.MethodPatch, workload, rule.ActionScale},
		{http.MethodPost, workload + "/restart", rule.ActionRestart},
		{http.MethodGet, workload + "/followed", rule.ActionLogs},
		{http.MethodDelete, workload, ""},
		{http.MethodPost, workload + "/specs", ""},
		{http.MethodPost, workload + "/rollback", ""},
		{http.MethodPost, tenant + "/workloads", ""},
		{http.MethodGet, tenant + "/logs", ""},
		{http.MethodGet, tenant, ""},
		{http.MethodPatch, tenant, ""},
		{http.MethodDelete, tenant, ""},
		{http.MethodGet, "/api/v1/tenants", ""},
		{http.MethodPost, "/api/v1/tenants", ""},
		{http.MethodGet, tenant + "/volumes", ""},
		{http.MethodGet, tenant + "/routes", ""},
		{http.MethodGet, "/api/v1/nothing", ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.method+" "+testCase.path, func(test *testing.T) {
			access := &fakeAccess{principal: newWorkloadPrincipal()}
			recorder := callWithKey(test, access, &fakeWorkloadService{workload: newFakeWorkload(test)}, workloadToken, testCase.method+" "+testCase.path)
			if testCase.action == "" {
				if recorder.Code != http.StatusForbidden || decodeError(test, recorder).Code != web.CodeForbidden || len(access.actions) != 0 {
					test.Errorf("403 のはずが %d でした", recorder.Code)
				}
				return
			}
			if recorder.Code >= 300 || !slices.Equal(access.actions, []rule.Action{testCase.action}) {
				test.Errorf("%s を確かめて通すはずが %d、%v でした", testCase.action, recorder.Code, access.actions)
			}
			// 権限が無ければ、処理まで届かない
			workloads := &fakeWorkloadService{}
			denied := callWithKey(test, &fakeAccess{principal: newWorkloadPrincipal(), denied: true}, workloads, workloadToken, testCase.method+" "+testCase.path)
			if denied.Code != http.StatusForbidden || workloads.called != "" {
				test.Errorf("権限が無ければ 403 のはずが %d、%q でした", denied.Code, workloads.called)
			}
		})
	}
}

// TestAccess_TenantAuth は、鍵が無いか違えば、機能の API に届く前に 401 になることを確かめる。
func TestAccess_TenantAuth(test *testing.T) {
	for _, header := range []string{"", "Bearer wrong"} {
		request := httptest.NewRequestWithContext(test.Context(), http.MethodGet, "/api/v1/tenants", nil)
		if header != "" {
			request.Header.Set("Authorization", header)
		}
		recorder := httptest.NewRecorder()
		newTestRouter(nil, nil).ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			test.Errorf("鍵 %q は 401 のはずが %d でした", header, recorder.Code)
		}
	}
}

// TestAccess_ListFiltered は、一覧が、読める name だけに絞られることを確かめる。
func TestAccess_ListFiltered(test *testing.T) {
	path := "/api/v1/tenants/" + validTenantID + "/workloads"
	readAPI := newWorkloadPrincipal(sharedmodel.PermissionRecord{Action: "workload.read", Workload: "api"})
	workloads := &fakeWorkloadService{}
	if recorder := callWithKey(test, &fakeAccess{principal: readAPI}, workloads, workloadToken, "GET "+path); recorder.Code != http.StatusOK || !slices.Equal(workloads.names, []string{"api"}) {
		test.Errorf("api だけに絞るはずが %d、%v でした", recorder.Code, workloads.names)
	}
	workloads = &fakeWorkloadService{}
	if recorder := callWithKey(test, &fakeAccess{principal: newWorkloadPrincipal()}, workloads, workloadToken, "GET "+path); recorder.Code != http.StatusForbidden || workloads.called != "" {
		test.Errorf("読める対象が無ければ 403 のはずが %d でした", recorder.Code)
	}
	workloads = &fakeWorkloadService{}
	if recorder := callWithKey(test, &fakeAccess{}, workloads, testToken, "GET "+path); recorder.Code != http.StatusOK || workloads.names != nil {
		test.Errorf("PaaS の鍵は絞らないはずが %d、%v でした", recorder.Code, workloads.names)
	}
}

// TestAccess_Limits は、回数の制限が Workload の鍵だけに効き、認証を通らない鍵は数えないこと、DB の失敗を 401 にしないことを確かめる。
func TestAccess_Limits(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID
	cases := []struct {
		name   string
		access *fakeAccess
		token  string
		status int
	}{
		{"Workload の鍵は 429", &fakeAccess{limited: true}, workloadToken, http.StatusTooManyRequests},
		{"PaaS の鍵は制限しない", &fakeAccess{limited: true}, testToken, http.StatusOK},
		{"違う鍵は 401", &fakeAccess{limited: true}, "wrong", http.StatusUnauthorized},
		{"DB の失敗は 500", &fakeAccess{authErr: errors.New("DB に届かない")}, workloadToken, http.StatusInternalServerError},
	}
	for _, testCase := range cases {
		recorder := callWithKey(test, testCase.access, &fakeWorkloadService{workload: newFakeWorkload(test)}, testCase.token, "GET "+path)
		if recorder.Code != testCase.status {
			test.Errorf("%s: %d のはずが %d でした", testCase.name, testCase.status, recorder.Code)
		}
		if testCase.status == http.StatusTooManyRequests && (recorder.Header().Get("Retry-After") != "7" || decodeError(test, recorder).Code != web.CodeRateLimited) {
			test.Errorf("Retry-After と rate_limited を返すはずが %v でした", recorder.Header())
		}
	}
}

// TestAccess_FollowLimit は、追尾の枠を、終わったら返し、上限なら 429 にすることを確かめる。
func TestAccess_FollowLimit(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/followed?follow=true"
	access := &fakeAccess{principal: newWorkloadPrincipal()}
	callWithKey(test, access, &fakeWorkloadService{}, workloadToken, "GET "+path)
	if access.follows != 0 || len(access.actions) != 1 {
		test.Errorf("終わった追尾の枠は返すはずが %d でした", access.follows)
	}
	denied := &fakeAccess{principal: newWorkloadPrincipal(), followDenied: true}
	if recorder := callWithKey(test, denied, &fakeWorkloadService{}, workloadToken, "GET "+path); recorder.Code != http.StatusTooManyRequests || recorder.Header().Get("Retry-After") == "" {
		test.Errorf("429 のはずが %d でした", recorder.Code)
	}
}
