package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// validTenantID は、パスに入れる、UUID の形の Tenant の ID。
const validTenantID = "0190a1b2-0000-7000-8000-000000000001"

// fakeTenantService は、受け取った値を記録し、決めた結果を返す TenantService の偽物。
type fakeTenantService struct {
	tenant     model.Tenant
	page       model.TenantPage
	err        error
	createName string
	createIn   model.QuotaInput
	listLimit  int
	listCursor string
	change     model.TenantChange
	called     string
}

// Create は、受け取った値を記録する。
func (fake *fakeTenantService) Create(_ context.Context, name string, quota model.QuotaInput) (model.Tenant, error) {
	fake.called, fake.createName, fake.createIn = "create", name, quota
	return fake.tenant, fake.err
}

// Get は、決めた Tenant を返す。
func (fake *fakeTenantService) Get(context.Context, sharedmodel.TenantID) (model.Tenant, error) {
	fake.called = "get"
	return fake.tenant, fake.err
}

// List は、受け取った件数と cursor を記録する。
func (fake *fakeTenantService) List(_ context.Context, limit int, cursor string) (model.TenantPage, error) {
	fake.called, fake.listLimit, fake.listCursor = "list", limit, cursor
	return fake.page, fake.err
}

// Update は、受け取った変更を記録する。
func (fake *fakeTenantService) Update(_ context.Context, _ sharedmodel.TenantID, change model.TenantChange) (model.Tenant, error) {
	fake.called, fake.change = "update", change
	return fake.tenant, fake.err
}

// Delete は、呼ばれたことを記録する。
func (fake *fakeTenantService) Delete(context.Context, sharedmodel.TenantID) (model.Tenant, error) {
	fake.called = "delete"
	return fake.tenant, fake.err
}

// newFakeTenant は、応答のテストに使う Tenant を作る。
func newFakeTenant(test *testing.T) model.Tenant {
	test.Helper()
	name, err := model.NewTenantName("org-1")
	if err != nil {
		test.Fatal(err)
	}
	quota := sharedmodel.Quota{CPUMillis: 2000, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10}
	return model.NewTenant(validTenantID, name, quota, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
}

// callTenantAPI は、認証つきで Tenant の API を呼ぶ。
func callTenantAPI(test *testing.T, fake *fakeTenantService, method, path, body string) *httptest.ResponseRecorder {
	test.Helper()
	health := NewHealthController(fakePinger{}, fakePinger{})
	router := NewRouter(health, Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(fake), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}), Instances: NewInstanceController(&fakeInstanceService{})})
	request := httptest.NewRequestWithContext(test.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testToken)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// TestTenantController_Create は、作成の入力と出力を確かめる。
func TestTenantController_Create(test *testing.T) {
	test.Run("202 と Tenant の JSON を返し、送った値を service に渡す", func(test *testing.T) {
		fake := &fakeTenantService{tenant: newFakeTenant(test)}
		recorder := callTenantAPI(test, fake, http.MethodPost, "/api/v1/tenants", `{"name":"org-1","quota":{"cpu_millis":500}}`)
		if recorder.Code != http.StatusAccepted {
			test.Fatalf("202 のはずが %d でした: %s", recorder.Code, recorder.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			test.Fatal(err)
		}
		for _, key := range []string{"id", "name", "status", "reason", "quota", "created_at"} {
			if _, found := body[key]; !found {
				test.Errorf("応答に %s がありません: %s", key, recorder.Body.String())
			}
		}
		if body["status"] != "creating" || body["reason"] != nil || len(body) != 6 {
			test.Errorf("status が creating で reason が null、項目は 6 つのはずが %v でした", body)
		}
		if fake.createName != "org-1" || fake.createIn.CPUMillis == nil || *fake.createIn.CPUMillis != 500 || fake.createIn.MemoryMiB != nil {
			test.Errorf("送った項目だけを渡すはずが %+v でした", fake.createIn)
		}
	})
}

// TestTenantController_CreateRejects は、作成の入力が不正なときの断り方を確かめる。
func TestTenantController_CreateRejects(test *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{"知らない項目は 400", `{"name":"a","extra":1}`, http.StatusBadRequest, web.CodeInvalidRequest, "extra"},
		{"name が無ければ 400", `{}`, http.StatusBadRequest, web.CodeInvalidRequest, "name"},
		{"型が違えば 400", `{"name":1}`, http.StatusBadRequest, web.CodeInvalidRequest, "name"},
		{"上限の型が違えば 400", `{"name":"a","quota":{"cpu_millis":"x"}}`, http.StatusBadRequest, web.CodeInvalidRequest, "quota.cpu_millis"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeTenantService{tenant: newFakeTenant(test)}
			recorder := callTenantAPI(test, fake, http.MethodPost, "/api/v1/tenants", testCase.body)
			content := decodeError(test, recorder)
			if recorder.Code != testCase.wantStatus || content.Code != testCase.wantCode {
				test.Errorf("%d %s のはずが %d %s でした", testCase.wantStatus, testCase.wantCode, recorder.Code, content.Code)
			}
			if len(content.Details) == 0 || content.Details[0].Field != testCase.wantField {
				test.Errorf("details の項目が %s のはずが %+v でした", testCase.wantField, content.Details)
			}
			if fake.called != "" {
				test.Error("入力が不正なら service を呼ばないはずです")
			}
		})
	}
	test.Run("JSON でなければ 415", func(test *testing.T) {
		request := httptest.NewRequestWithContext(test.Context(), http.MethodPost, "/api/v1/tenants", strings.NewReader("name=a"))
		request.Header.Set("Authorization", "Bearer "+testToken)
		request.Header.Set("Content-Type", "text/plain")
		recorder := httptest.NewRecorder()
		NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}), Instances: NewInstanceController(&fakeInstanceService{})}).ServeHTTP(recorder, request)
		if content := decodeError(test, recorder); recorder.Code != http.StatusUnsupportedMediaType || content.Code != web.CodeUnsupportedMediaType {
			test.Errorf("415 のはずが %d %s でした", recorder.Code, content.Code)
		}
	})
	test.Run("service の入力エラーは 400 で、項目ごとの理由を返す", func(test *testing.T) {
		fake := &fakeTenantService{err: &rule.InputError{Problems: []rule.FieldProblem{{Field: "quota.workloads", Message: "範囲の外"}}}}
		recorder := callTenantAPI(test, fake, http.MethodPost, "/api/v1/tenants", `{"name":"a"}`)
		content := decodeError(test, recorder)
		if recorder.Code != http.StatusBadRequest || content.Details[0].Field != "quota.workloads" {
			test.Errorf("400 と項目名のはずが %d %+v でした", recorder.Code, content)
		}
	})
}

// TestTenantController_Get は、取得と、ID の形の確認を確かめる。
func TestTenantController_Get(test *testing.T) {
	cases := []struct {
		name       string
		path       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"取得できれば 200", "/api/v1/tenants/" + validTenantID, nil, http.StatusOK, ""},
		{"無ければ 404", "/api/v1/tenants/" + validTenantID, rule.ErrTenantNotFound, http.StatusNotFound, web.CodeNotFound},
		{"ID が UUID でなければ 404", "/api/v1/tenants/abc", nil, http.StatusNotFound, web.CodeNotFound},
		{"想定外の失敗は 500 で、中身を出さない", "/api/v1/tenants/" + validTenantID, errors.New("password=secret"), http.StatusInternalServerError, web.CodeInternal},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeTenantService{tenant: newFakeTenant(test), err: testCase.err}
			recorder := callTenantAPI(test, fake, http.MethodGet, testCase.path, "")
			if recorder.Code != testCase.wantStatus {
				test.Fatalf("%d のはずが %d でした", testCase.wantStatus, recorder.Code)
			}
			if testCase.wantCode != "" {
				content := decodeError(test, recorder)
				if content.Code != testCase.wantCode || strings.Contains(recorder.Body.String(), "secret") {
					test.Errorf("code が %s で、内部の文を含まないはずが %s でした", testCase.wantCode, recorder.Body.String())
				}
			}
		})
	}
}

// TestTenantController_Update は、変更の入力と、削除中の 409 を確かめる。
func TestTenantController_Update(test *testing.T) {
	test.Run("202 を返し、送った項目だけを渡す", func(test *testing.T) {
		fake := &fakeTenantService{tenant: newFakeTenant(test)}
		recorder := callTenantAPI(test, fake, http.MethodPatch, "/api/v1/tenants/"+validTenantID, `{"quota":{"workloads":3}}`)
		if recorder.Code != http.StatusAccepted || fake.change.Name != nil || *fake.change.Quota.Workloads != 3 {
			test.Errorf("202 と workloads だけの変更のはずが %d、%+v でした", recorder.Code, fake.change)
		}
	})
	test.Run("削除中は 409 の deleting", func(test *testing.T) {
		fake := &fakeTenantService{err: rule.ErrTenantDeleting}
		recorder := callTenantAPI(test, fake, http.MethodPatch, "/api/v1/tenants/"+validTenantID, `{"name":"x"}`)
		if content := decodeError(test, recorder); recorder.Code != http.StatusConflict || content.Code != web.CodeDeleting {
			test.Errorf("409 deleting のはずが %d %s でした", recorder.Code, content.Code)
		}
	})
	test.Run("本文が空の JSON なら、service の入力エラーを 400 にする", func(test *testing.T) {
		fake := &fakeTenantService{err: &rule.InputError{Problems: []rule.FieldProblem{{Field: "body", Message: "変える項目を1つ以上送ってください"}}}}
		if recorder := callTenantAPI(test, fake, http.MethodPatch, "/api/v1/tenants/"+validTenantID, `{}`); recorder.Code != http.StatusBadRequest {
			test.Errorf("400 のはずが %d でした", recorder.Code)
		}
	})
	test.Run("ID が UUID でなければ 404", func(test *testing.T) {
		if recorder := callTenantAPI(test, &fakeTenantService{}, http.MethodPatch, "/api/v1/tenants/x", `{"name":"a"}`); recorder.Code != http.StatusNotFound {
			test.Errorf("404 のはずが %d でした", recorder.Code)
		}
	})
}

// TestTenantController_Delete は、削除を確かめる。
func TestTenantController_Delete(test *testing.T) {
	fake := &fakeTenantService{tenant: newFakeTenant(test)}
	if recorder := callTenantAPI(test, fake, http.MethodDelete, "/api/v1/tenants/"+validTenantID, ""); recorder.Code != http.StatusAccepted || fake.called != "delete" {
		test.Errorf("202 のはずが %d(%s)でした", recorder.Code, fake.called)
	}
	fake.err = rule.ErrTenantNotFound
	if recorder := callTenantAPI(test, fake, http.MethodDelete, "/api/v1/tenants/"+validTenantID, ""); recorder.Code != http.StatusNotFound {
		test.Errorf("404 のはずが %d でした", recorder.Code)
	}
	if recorder := callTenantAPI(test, fake, http.MethodDelete, "/api/v1/tenants/zzz", ""); recorder.Code != http.StatusNotFound {
		test.Errorf("UUID でなければ 404 のはずが %d でした", recorder.Code)
	}
}

// TestTenantController_List は、一覧の limit と cursor を確かめる。
func TestTenantController_List(test *testing.T) {
	test.Run("項目を省くと既定の件数で、続きが無ければ next_cursor は null", func(test *testing.T) {
		fake := &fakeTenantService{page: model.TenantPage{Items: []model.Tenant{newFakeTenant(test)}}}
		recorder := callTenantAPI(test, fake, http.MethodGet, "/api/v1/tenants", "")
		var body struct {
			Items      []map[string]any `json:"items"`
			NextCursor *string          `json:"next_cursor"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			test.Fatal(err)
		}
		if recorder.Code != http.StatusOK || len(body.Items) != 1 || body.NextCursor != nil || fake.listLimit != 100 {
			test.Errorf("200、1 件、cursor なし、件数 100 のはずが %d、%d 件、%v、%d でした", recorder.Code, len(body.Items), body.NextCursor, fake.listLimit)
		}
	})
	test.Run("limit と cursor を service に渡し、next_cursor を返す", func(test *testing.T) {
		fake := &fakeTenantService{page: model.TenantPage{Items: []model.Tenant{newFakeTenant(test)}, NextCursor: "next"}}
		recorder := callTenantAPI(test, fake, http.MethodGet, "/api/v1/tenants?limit=2&cursor=abc", "")
		if fake.listLimit != 2 || fake.listCursor != "abc" || !strings.Contains(recorder.Body.String(), `"next_cursor":"next"`) {
			test.Errorf("limit 2、cursor abc、next_cursor next のはずが %d、%s、%s でした", fake.listLimit, fake.listCursor, recorder.Body.String())
		}
	})
	test.Run("items が空でも [] を返す(null にしない)", func(test *testing.T) {
		recorder := callTenantAPI(test, &fakeTenantService{}, http.MethodGet, "/api/v1/tenants", "")
		if !strings.Contains(recorder.Body.String(), `"items":[]`) {
			test.Errorf("items は [] のはずが %s でした", recorder.Body.String())
		}
	})
	test.Run("limit の不正は、service を呼ばずに 400", func(test *testing.T) { rejectLimits(test) })
}

// rejectLimits は、範囲の外の limit が 400 になり、service が呼ばれないことを確かめる。
func rejectLimits(test *testing.T) {
	test.Helper()
	for _, query := range []string{"limit=0", "limit=501", "limit=abc", "limit=-1"} {
		test.Run("範囲の外の "+query+" は 400", func(test *testing.T) {
			fake := &fakeTenantService{}
			recorder := callTenantAPI(test, fake, http.MethodGet, "/api/v1/tenants?"+query, "")
			if content := decodeError(test, recorder); recorder.Code != http.StatusBadRequest || content.Details[0].Field != "limit" || fake.called != "" {
				test.Errorf("400 で項目 limit のはずが %d %+v でした", recorder.Code, content)
			}
		})
	}
}

// TestTenantController_ListRejects は、一覧の limit と cursor が不正なときの断り方を確かめる。
func TestTenantController_ListRejects(test *testing.T) {
	test.Run("壊れた cursor は 400", func(test *testing.T) {
		recorder := callTenantAPI(test, &fakeTenantService{err: rule.ErrInvalidCursor}, http.MethodGet, "/api/v1/tenants?cursor=zzz", "")
		if content := decodeError(test, recorder); recorder.Code != http.StatusBadRequest || content.Details[0].Field != "cursor" {
			test.Errorf("400 で項目 cursor のはずが %d %+v でした", recorder.Code, content)
		}
	})
}

// TestTenantController_Auth は、Tenant の API にも既存の認証が効くことを確かめる。
func TestTenantController_Auth(test *testing.T) {
	health := NewHealthController(fakePinger{}, fakePinger{})
	router := NewRouter(health, Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}), Instances: NewInstanceController(&fakeInstanceService{})})
	for _, header := range []string{"", "Bearer wrong"} {
		request := httptest.NewRequestWithContext(test.Context(), http.MethodGet, "/api/v1/tenants", nil)
		if header != "" {
			request.Header.Set("Authorization", header)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			test.Errorf("鍵 %q は 401 のはずが %d でした", header, recorder.Code)
		}
	}
}
