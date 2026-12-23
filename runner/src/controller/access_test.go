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
	sharedmodel "github.com/launchs-org/shared/model"
)

// validTenantID は、パスに入れる、UUID の形の Tenant の ID。
const validTenantID = "0190a1b2-0000-7000-8000-000000000001"

// validWorkloadID は、パスに入れる、UUID の形の Workload の ID。
const validWorkloadID = "0190a1b2-0000-7000-8000-0000000000aa"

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

// fakeFeature は、開き方の違う API を1つずつ持つ機能の偽物。呼ばれた API と、そのときの鍵を記録する。
type fakeFeature struct {
	called string
	keyID  string
}

// Routes は、どれも 200 を返す API の一覧を返す。
func (fake *fakeFeature) Routes() []web.Route {
	succeed := func(writer http.ResponseWriter, request *http.Request) {
		fake.called, fake.keyID = request.URL.Path, auth.PrincipalFrom(request.Context()).KeyID()
		writer.WriteHeader(http.StatusOK)
	}
	return []web.Route{
		{Pattern: "GET /api/v1/workloads/{workload_id}/opened", Handler: succeed, Action: rule.ActionRead},
		{Pattern: "POST /api/v1/workloads/{workload_id}/opened", Handler: succeed, Action: rule.ActionRestart},
		{Pattern: "GET /api/v1/workloads/{workload_id}/closed", Handler: succeed},
		{Pattern: "GET /api/v1/workloads/{workload_id}/followed", Handler: succeed, Action: rule.ActionLogs, Follow: true},
		{Pattern: "GET /api/v1/tenants/{tenant_id}/filtered", Handler: succeed, Filtered: true},
		{Pattern: "GET /api/v1/tenants/{tenant_id}/closed", Handler: succeed},
	}
}

// callWithKey は、鍵を付けて API を呼ぶ。target は「メソッド パス」。
func callWithKey(test *testing.T, access *fakeAccess, feature *fakeFeature, token, target string) *httptest.ResponseRecorder {
	test.Helper()
	router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: access, Authorizer: access, Limiter: access}, []Feature{feature})
	method, path, _ := strings.Cut(target, " ")
	request := httptest.NewRequestWithContext(test.Context(), method, path, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// newWorkloadPrincipal は、validTenantID の、権限を持つ呼び出し元を作る。
func newWorkloadPrincipal(permissions ...sharedmodel.PermissionRecord) auth.Principal {
	return auth.NewWorkloadPrincipal("key-1", validTenantID, permissions)
}

// TestAccess_WorkloadKeyRoutes は、Workload の鍵で使える API が、機能が権限を書いたものだけで、その権限を確かめることを見る。
// どの API にどの権限を書くかは、機能ごとのテストで確かめる。
func TestAccess_WorkloadKeyRoutes(test *testing.T) {
	workload := "/api/v1/workloads/" + validWorkloadID
	tenant := "/api/v1/tenants/" + validTenantID
	cases := []struct {
		target string
		action rule.Action // 空なら、権限によらず 403
	}{
		{"GET " + workload + "/opened", rule.ActionRead},
		{"POST " + workload + "/opened", rule.ActionRestart},
		{"GET " + workload + "/followed", rule.ActionLogs},
		{"DELETE " + workload + "/opened", ""}, // 開いているパスでも、メソッドが違えば開かない
		{"GET " + workload + "/closed", ""},
		{"GET " + tenant + "/closed", ""},
		{"GET /api/v1/nothing", ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.target, func(test *testing.T) {
			access, feature := &fakeAccess{principal: newWorkloadPrincipal()}, &fakeFeature{}
			recorder := callWithKey(test, access, feature, workloadToken, testCase.target)
			if testCase.action == "" {
				if recorder.Code != http.StatusForbidden || decodeError(test, recorder).Code != web.CodeForbidden || len(access.actions) != 0 || feature.called != "" {
					test.Errorf("403 のはずが %d でした", recorder.Code)
				}
				return
			}
			if recorder.Code != http.StatusOK || !slices.Equal(access.actions, []rule.Action{testCase.action}) {
				test.Errorf("%s を確かめて通すはずが %d、%v でした", testCase.action, recorder.Code, access.actions)
			}
			// 権限が無ければ、処理まで届かない
			unreached := &fakeFeature{}
			denied := callWithKey(test, &fakeAccess{principal: newWorkloadPrincipal(), denied: true}, unreached, workloadToken, testCase.target)
			if denied.Code != http.StatusForbidden || unreached.called != "" {
				test.Errorf("権限が無ければ 403 のはずが %d、%q でした", denied.Code, unreached.called)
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

// TestAccess_Filtered は、自分で絞る API が Workload の鍵にも開き、絞るための呼び出し元を受け取ることを確かめる。
func TestAccess_Filtered(test *testing.T) {
	feature := &fakeFeature{}
	recorder := callWithKey(test, &fakeAccess{principal: newWorkloadPrincipal()}, feature, workloadToken, "GET /api/v1/tenants/"+validTenantID+"/filtered")
	if recorder.Code != http.StatusOK || feature.keyID != "key-1" {
		test.Errorf("呼び出し元 key-1 で通るはずが %d、%q でした", recorder.Code, feature.keyID)
	}
}

// TestAccess_Limits は、回数の制限が Workload の鍵だけに効き、認証を通らない鍵は数えないこと、DB の失敗を 401 にしないことを確かめる。
func TestAccess_Limits(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/opened"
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
		recorder := callWithKey(test, testCase.access, &fakeFeature{}, testCase.token, "GET "+path)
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
	callWithKey(test, access, &fakeFeature{}, workloadToken, "GET "+path)
	if access.follows != 0 || len(access.actions) != 1 {
		test.Errorf("終わった追尾の枠は返すはずが %d でした", access.follows)
	}
	denied := &fakeAccess{principal: newWorkloadPrincipal(), followDenied: true}
	if recorder := callWithKey(test, denied, &fakeFeature{}, workloadToken, "GET "+path); recorder.Code != http.StatusTooManyRequests || recorder.Header().Get("Retry-After") == "" {
		test.Errorf("429 のはずが %d でした", recorder.Code)
	}
}
