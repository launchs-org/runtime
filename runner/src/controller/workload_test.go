package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// validWorkloadID は、パスに入れる、UUID の形の Workload の ID。
const validWorkloadID = "0190a1b2-0000-7000-8000-0000000000aa"

// fakeWorkloadService は、受け取った値を記録し、決めた結果を返す WorkloadService の偽物。
type fakeWorkloadService struct {
	workload    model.Workload
	page        model.WorkloadPage
	spec        model.Spec
	specPage    model.SpecPage
	err         error
	called      string
	createInput model.WorkloadInput
	tenantID    sharedmodel.TenantID
	scaleCount  *int
	limit       int
	cursor      string
	names       []string // List が受け取った、絞る name
	version     int
	specInput   model.SpecInput // Deploy が受け取った入力
}

// Create は、受け取った入力を記録する。
func (fake *fakeWorkloadService) Create(_ context.Context, tenantID sharedmodel.TenantID, input model.WorkloadInput) (model.Workload, error) {
	fake.called, fake.tenantID, fake.createInput = "create", tenantID, input
	return fake.workload, fake.err
}

// Get は、決めた Workload を返す。
func (fake *fakeWorkloadService) Get(context.Context, sharedmodel.WorkloadID) (model.Workload, error) {
	fake.called = "get"
	return fake.workload, fake.err
}

// List は、受け取った件数と cursor を記録する。
func (fake *fakeWorkloadService) List(_ context.Context, _ sharedmodel.TenantID, limit int, cursor string, names []string) (model.WorkloadPage, error) {
	fake.called, fake.limit, fake.cursor, fake.names = "list", limit, cursor, names
	return fake.page, fake.err
}

// Scale は、受け取った台数を記録する。
func (fake *fakeWorkloadService) Scale(_ context.Context, _ sharedmodel.WorkloadID, count *int) (model.Workload, error) {
	fake.called, fake.scaleCount = "scale", count
	return fake.workload, fake.err
}

// Restart は、呼ばれたことを記録する。
func (fake *fakeWorkloadService) Restart(context.Context, sharedmodel.WorkloadID) (model.Workload, error) {
	fake.called = "restart"
	return fake.workload, fake.err
}

// Delete は、呼ばれたことを記録する。
func (fake *fakeWorkloadService) Delete(context.Context, sharedmodel.WorkloadID) (model.Workload, error) {
	fake.called = "delete"
	return fake.workload, fake.err
}

// GetSpec は、受け取った版を記録する。
func (fake *fakeWorkloadService) GetSpec(_ context.Context, _ sharedmodel.WorkloadID, version int) (model.Spec, error) {
	fake.called, fake.version = "get_spec", version
	return fake.spec, fake.err
}

// ListSpecs は、受け取った件数と cursor を記録する。
func (fake *fakeWorkloadService) ListSpecs(_ context.Context, _ sharedmodel.WorkloadID, limit int, cursor string) (model.SpecPage, error) {
	fake.called, fake.limit, fake.cursor = "list_specs", limit, cursor
	return fake.specPage, fake.err
}

// fakeInstanceService は、決めた Instance を返す InstanceService の偽物。
type fakeInstanceService struct {
	instances []model.Instance
	err       error
}

// List は、決めた Instance かエラーを返す。
func (fake *fakeInstanceService) List(context.Context, sharedmodel.WorkloadID) ([]model.Instance, error) {
	return fake.instances, fake.err
}

// newFakeWorkload は、応答のテストに使う Workload を作る。
func newFakeWorkload(test *testing.T) model.Workload {
	test.Helper()
	count := 2
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: "api", Type: "long_running", Count: &count, Spec: model.SpecInput{
		Image: "nginx", Ports: []model.PortInput{{Name: "web", Port: 80, Protocol: "http"}},
	}}, model.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600})
	if err != nil {
		test.Fatal(err)
	}
	return model.NewWorkload(validWorkloadID, validTenantID, request, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
}

// intPtr は、整数の指す先を作る。
func intPtr(value int) *int { return &value }

// plain は、テストに使う、秘密の型の値の指す先を作る。
func plain(text string) *secret.Value {
	value := secret.NewValue(text)
	return &value
}

// secretText は、応答に出てはいけない秘密の値。
const secretText = "s3cr3t-value-must-not-leak"

// newSecretSpec は、秘密の値を平文のまま持つ Spec を作る(受け取った直後の形。応答にこの値が出ないことを確かめるため)。
func newSecretSpec(test *testing.T) model.Spec {
	test.Helper()
	spec, err := model.NewSpec("spec", model.SpecInput{
		Image: "nginx:1",
		Env:   []model.EnvInput{{Name: "PLAIN", Value: plain("visible")}, {Name: "TOKEN", Value: plain(secretText), Secret: true}},
		Files: []model.FileInput{{Path: "/etc/a", Content: plain("visible-file")}, {Path: "/etc/b", Content: plain(secretText), Secret: true}},
		Ports: []model.PortInput{{Name: "web", Port: 80, Protocol: "http"}},
	}, model.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600})
	if err != nil {
		test.Fatal(err)
	}
	return spec.Publish(1, model.ImageDigest("docker.io/library/nginx@sha256:abc"), time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
}

// testRequest は、テストが送る1回の API の呼び出し(メソッド、パス、本文)。
type testRequest struct {
	method, path, body string
}

// callWorkloadAPI は、認証つきで Workload の API を呼ぶ。
func callWorkloadAPI(test *testing.T, fake *fakeWorkloadService, instances *fakeInstanceService, call testRequest) *httptest.ResponseRecorder {
	test.Helper()
	health := NewHealthController(fakePinger{}, fakePinger{})
	router := NewRouter(health, Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(fake, model.ClusterDomain{}), Instances: NewInstanceController(instances)})
	request := httptest.NewRequestWithContext(test.Context(), call.method, call.path, strings.NewReader(call.body))
	request.Header.Set("Authorization", "Bearer "+testToken)
	if call.body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// TestWorkloadController_Create は、作成の入力と出力を確かめる。
func TestWorkloadController_Create(test *testing.T) {
	fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
	body := `{"name":"api","type":"long_running","count":2,"spec":{"image":"nginx:1.27","env":[{"name":"A","value":"b","secret":true}],
		"files":[{"path":"/etc/x","content":"c"},{"path":"/etc/y","content":"d","secret":true}],"ports":[{"name":"web","port":80,"protocol":"http"}],
		"command":["run"],"args":["--x","y"],
		"resources":{"cpu_millis":500,"memory_mib":512,"ephemeral_storage_mib":2048},"stop_grace_seconds":10,"deploy_timeout_seconds":60,
		"health_check":null,"mounts":[],"api_permissions":[]}}`
	recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/tenants/" + validTenantID + "/workloads", body})
	if recorder.Code != http.StatusAccepted {
		test.Fatalf("202 のはずが %d でした: %s", recorder.Code, recorder.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		test.Fatal(err)
	}
	for _, key := range []string{"id", "tenant_id", "name", "type", "count", "spec_version", "observed_spec_version", "restart_generation",
		"status", "reasons", "ready_count", "internal_address", "exit_code", "finished_at", "created_at"} {
		if _, found := response[key]; !found {
			test.Errorf("応答に %s がありません: %s", key, recorder.Body.String())
		}
	}
	if response["status"] != "progressing" || response["internal_address"] == nil || response["observed_spec_version"] != nil {
		test.Errorf("progressing で、アドレスがあり、観測した版は null のはずが %v でした", response)
	}
	if fake.tenantID != validTenantID {
		test.Errorf("パスの Tenant の ID が渡るはずが %s でした", fake.tenantID)
	}
	checkCreateInput(test, fake.createInput)
}

// checkCreateInput は、要求の本文が、service に渡る入力になっていることを確かめる。
func checkCreateInput(test *testing.T, input model.WorkloadInput) {
	test.Helper()
	cpu, memory, disk, grace, timeout := 500, 512, 2048, 10, 60
	want := model.WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(2), Spec: model.SpecInput{
		Image:   "nginx:1.27",
		Env:     []model.EnvInput{{Name: "A", Value: plain("b"), Secret: true}},
		Files:   []model.FileInput{{Path: "/etc/x", Content: plain("c")}, {Path: "/etc/y", Content: plain("d"), Secret: true}},
		Ports:   []model.PortInput{{Name: "web", Port: 80, Protocol: "http"}},
		Command: []string{"run"}, Args: []string{"--x", "y"},
		Resources:        model.ResourcesInput{CPUMillis: &cpu, MemoryMiB: &memory, EphemeralStorageMiB: &disk},
		StopGraceSeconds: &grace, DeployTimeoutSeconds: &timeout,
	}}
	if !reflect.DeepEqual(input, want) {
		test.Errorf("入力がすべて service に渡るはずが、\n得た値 %+v\n期待   %+v でした", input, want)
	}
}

// TestWorkloadController_CreateUnsupportedGiven は、まだ使えない項目が、受け取った上で model に渡ることを確かめる(知らない項目として断らない)。
func TestWorkloadController_CreateUnsupportedGiven(test *testing.T) {
	cases := []struct {
		name  string
		field string
		check func(input model.SpecInput) bool
	}{
		{"mounts", `"mounts":[{"volume":"data","path":"/data"}]`, func(input model.SpecInput) bool { return len(input.Mounts) == 1 && input.Mounts[0].Volume == "data" }},
		{"api_permissions", `"api_permissions":[{"action":"workload.read","workload":"*"}]`, func(input model.SpecInput) bool {
			return len(input.APIPermissions) == 1 && input.APIPermissions[0].Workload == "*"
		}},
		{"image_pull_auth", `"image_pull_auth":{"username":"u","password":"p"}`, func(input model.SpecInput) bool { return input.ImagePullAuthGiven }},
		{"retries", `"retries":3`, func(input model.SpecInput) bool { return input.Retries != nil }},
		{"timeout_seconds", `"timeout_seconds":60`, func(input model.SpecInput) bool { return input.TimeoutSeconds != nil }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"を model に渡す", func(test *testing.T) {
			fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
			body := `{"name":"api","type":"long_running","count":1,"spec":{"image":"nginx",` + testCase.field + `}}`
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/tenants/" + validTenantID + "/workloads", body})
			if recorder.Code != http.StatusAccepted || !testCase.check(fake.createInput.Spec) {
				test.Errorf("受け取って model に渡すはずが %d、%+v でした", recorder.Code, fake.createInput.Spec)
			}
		})
	}
}

// TestWorkloadController_CreateRejects は、本文の不正と、service のエラーが、番号と code に対応することを確かめる。
func TestWorkloadController_CreateRejects(test *testing.T) {
	const valid = `{"name":"api","type":"long_running","count":1,"spec":{"image":"nginx"}}`
	cases := []struct {
		name       string
		body       string
		serviceErr error
		wantStatus int
		wantCode   string
		wantField  string
		wantCalled bool
	}{
		{"知らない項目は 400", `{"name":"api","extra":1}`, nil, 400, web.CodeInvalidRequest, "extra", false},
		{"Spec の中の知らない項目は 400", `{"name":"api","spec":{"image":"a","nope":1}}`, nil, 400, web.CodeInvalidRequest, "nope", false},
		{"型が違えば 400", `{"name":"api","count":"x"}`, nil, 400, web.CodeInvalidRequest, "count", false},
		{"入力の不正は 400 で項目の場所つき", valid, &rule.InputError{Problems: []rule.FieldProblem{{Field: "spec.ports[0].port", Message: "範囲外"}}}, 400, web.CodeInvalidRequest, "spec.ports[0].port", true},
		{"env と files が大きすぎれば 400 spec_too_large", valid, model.ErrSpecTooLarge, 400, web.CodeSpecTooLarge, "spec", true},
		{"イメージが無ければ 400 image_not_found", valid, model.ErrImageNotFound, 400, web.CodeImageNotFound, "spec.image", true},
		{"レジストリに問い合わせられなければ 502", valid, model.ErrRegistryUnavailable, 502, web.CodeRegistryUnavailable, "", true},
		{"同じ name は 409 name_taken", valid, model.ErrNameTaken, 409, web.CodeNameTaken, "", true},
		{"数の上限は 409 quota_exceeded", valid, model.ErrQuotaExceeded, 409, web.CodeQuotaExceeded, "", true},
		{"Tenant が削除中なら 409 deleting", valid, rule.ErrTenantDeleting, 409, web.CodeDeleting, "", true},
		{"Tenant が無ければ 404", valid, rule.ErrTenantNotFound, 404, web.CodeNotFound, "", true},
		{"想定外のエラーは 500 で、中身を出さない", valid, errors.New("password=hunter2 で接続に失敗"), 500, web.CodeInternal, "", true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{err: testCase.serviceErr}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/tenants/" + validTenantID + "/workloads", testCase.body})
			content := decodeError(test, recorder)
			if recorder.Code != testCase.wantStatus || content.Code != testCase.wantCode {
				test.Errorf("%d %s のはずが %d %s でした", testCase.wantStatus, testCase.wantCode, recorder.Code, content.Code)
			}
			if testCase.wantField != "" && (len(content.Details) == 0 || content.Details[0].Field != testCase.wantField) {
				test.Errorf("details の項目が %s のはずが %+v でした", testCase.wantField, content.Details)
			}
			if (fake.called != "") != testCase.wantCalled {
				test.Errorf("service を呼ぶかが %v のはずが %q でした", testCase.wantCalled, fake.called)
			}
			if strings.Contains(recorder.Body.String(), "hunter2") {
				test.Error("内部のエラーの中身が応答に出ています")
			}
		})
	}
}

// TestWorkloadController_RequiresValidIDs は、形の違う ID と、JSON でない本文を断ることを確かめる。
func TestWorkloadController_RequiresValidIDs(test *testing.T) {
	cases := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{"Tenant の ID が UUID でなければ作成は 404", http.MethodPost, "/api/v1/tenants/abc/workloads", `{}`, 404},
		{"Tenant の ID が UUID でなければ一覧は 404", http.MethodGet, "/api/v1/tenants/abc/workloads", "", 404},
		{"Workload の ID が UUID でなければ取得は 404", http.MethodGet, "/api/v1/workloads/abc", "", 404},
		{"Workload の ID が UUID でなければ変更は 404", http.MethodPatch, "/api/v1/workloads/abc", `{"count":1}`, 404},
		{"Workload の ID が UUID でなければ削除は 404", http.MethodDelete, "/api/v1/workloads/abc", "", 404},
		{"Workload の ID が UUID でなければ Instance は 404", http.MethodGet, "/api/v1/workloads/abc/instances", "", 404},
		{"版が数でなければ 404", http.MethodGet, "/api/v1/workloads/" + validWorkloadID + "/specs/abc", "", 404},
		{"版が 0 なら 404", http.MethodGet, "/api/v1/workloads/" + validWorkloadID + "/specs/0", "", 404},
		{"版が負なら 404", http.MethodGet, "/api/v1/workloads/" + validWorkloadID + "/specs/-1", "", 404},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{testCase.method, testCase.path, testCase.body})
			if recorder.Code != testCase.wantStatus || fake.called != "" {
				test.Errorf("%d で service を呼ばないはずが %d、%q でした", testCase.wantStatus, recorder.Code, fake.called)
			}
		})
	}
	request := httptest.NewRequestWithContext(test.Context(), http.MethodPost, "/api/v1/tenants/"+validTenantID+"/workloads", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer "+testToken)
	request.Header.Set("Content-Type", "text/plain")
	recorder := httptest.NewRecorder()
	NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}), Instances: NewInstanceController(&fakeInstanceService{})}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnsupportedMediaType {
		test.Errorf("JSON でなければ 415 のはずが %d でした", recorder.Code)
	}
}

// TestWorkloadController_GetScaleDelete は、取得、台数の変更、削除の入出力とエラーの対応を確かめる。
func TestWorkloadController_GetScaleDelete(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID
	fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path, ""}); recorder.Code != http.StatusOK || fake.called != "get" {
		test.Errorf("取得は 200 のはずが %d でした", recorder.Code)
	}
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPatch, path, `{"count":3}`}); recorder.Code != http.StatusAccepted || *fake.scaleCount != 3 {
		test.Errorf("台数の変更は 202 で 3 を渡すはずが %d でした", recorder.Code)
	}
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPatch, path, `{}`}); recorder.Code != http.StatusAccepted || fake.scaleCount != nil {
		test.Errorf("count が無ければ nil を渡し、service が断るはずが %d でした", recorder.Code)
	}
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPatch, path, `{"count":1,"x":1}`}); recorder.Code != http.StatusBadRequest {
		test.Errorf("知らない項目は 400 のはずが %d でした", recorder.Code)
	}
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodDelete, path, ""}); recorder.Code != http.StatusAccepted || fake.called != "delete" {
		test.Errorf("削除は 202 のはずが %d でした", recorder.Code)
	}
	failures := []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{model.ErrWorkloadNotFound, 404, web.CodeNotFound},
		{model.ErrWorkloadDeleting, 409, web.CodeDeleting},
		{rule.ErrTenantDeleting, 409, web.CodeDeleting},
		{&rule.InputError{Problems: []rule.FieldProblem{{Field: "count", Message: "必須です"}}}, 400, web.CodeInvalidRequest},
	}
	for _, failure := range failures {
		fake.err = failure.err
		recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPatch, path, `{"count":1}`})
		if content := decodeError(test, recorder); recorder.Code != failure.wantStatus || content.Code != failure.wantCode {
			test.Errorf("%v は %d %s のはずが %d %s でした", failure.err, failure.wantStatus, failure.wantCode, recorder.Code, content.Code)
		}
	}
}

// TestWorkloadController_List は、一覧の limit と cursor が service に渡り、続きの cursor が返ることを確かめる。
func TestWorkloadController_List(test *testing.T) {
	workload := newFakeWorkload(test)
	fake := &fakeWorkloadService{page: model.WorkloadPage{Items: []model.Workload{workload}, NextCursor: "next-1"}}
	path := "/api/v1/tenants/" + validTenantID + "/workloads"
	recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + "?limit=7&cursor=abc", ""})
	if recorder.Code != http.StatusOK || fake.limit != 7 || fake.cursor != "abc" {
		test.Fatalf("limit 7 と cursor abc を渡すはずが %d、%d、%q でした", recorder.Code, fake.limit, fake.cursor)
	}
	var body struct {
		Items      []map[string]any `json:"items"`
		NextCursor *string          `json:"next_cursor"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || len(body.Items) != 1 || body.NextCursor == nil || *body.NextCursor != "next-1" {
		test.Errorf("items と next_cursor が返るはずが %s でした", recorder.Body.String())
	}
	fake.page = model.WorkloadPage{}
	recorder = callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path, ""})
	if recorder.Code != http.StatusOK || fake.limit != web.DefaultListLimit || !strings.Contains(recorder.Body.String(), `"items":[]`) || !strings.Contains(recorder.Body.String(), `"next_cursor":null`) {
		test.Errorf("既定の limit で、空の items と null の next_cursor のはずが %d、%s でした", fake.limit, recorder.Body.String())
	}
	for _, query := range []string{"?limit=0", "?limit=501", "?limit=x"} {
		if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + query, ""}); recorder.Code != http.StatusBadRequest {
			test.Errorf("%s は 400 のはずが %d でした", query, recorder.Code)
		}
	}
	fake.err = rule.ErrInvalidCursor
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + "?cursor=bad", ""}); recorder.Code != http.StatusBadRequest {
		test.Errorf("壊れた cursor は 400 のはずが %d でした", recorder.Code)
	}
}

// TestWorkloadController_SecretsNeverReturned は、Spec の応答に、秘密の値が入らず、secret の印だけが入ることを確かめる。
func TestWorkloadController_SecretsNeverReturned(test *testing.T) {
	spec := newSecretSpec(test)
	fake := &fakeWorkloadService{spec: spec, specPage: model.SpecPage{Items: []model.Spec{spec}}}
	path := "/api/v1/workloads/" + validWorkloadID + "/specs"
	for _, url := range []string{path + "/1", path} {
		recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, url, ""})
		if recorder.Code != http.StatusOK {
			test.Fatalf("200 のはずが %d でした", recorder.Code)
		}
		body := recorder.Body.String()
		if strings.Contains(body, secretText) {
			test.Errorf("%s の応答に秘密の値が出ています: %s", url, body)
		}
		for _, want := range []string{`"name":"TOKEN","secret":true}`, `"path":"/etc/b","secret":true}`, `"value":"visible"`, `"content":"visible-file"`,
			`"image_digest":"docker.io/library/nginx@sha256:abc"`, `"mounts":[]`, `"api_permissions":[]`} {
			if !strings.Contains(body, want) {
				test.Errorf("%s の応答に %s が含まれるはずが %s でした", url, want, body)
			}
		}
	}
	// 秘密の値は、value と content の項目そのものを入れない(null でもない)
	var response struct {
		Env []map[string]any `json:"env"`
	}
	recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + "/1", ""})
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		test.Fatal(err)
	}
	if _, found := response.Env[1]["value"]; found {
		test.Error("秘密の env に value の項目があってはいけません")
	}
}

// TestWorkloadController_SpecList は、Spec の一覧の cursor と、エラーの対応を確かめる。
func TestWorkloadController_SpecList(test *testing.T) {
	fake := &fakeWorkloadService{specPage: model.SpecPage{NextCursor: "v1"}}
	path := "/api/v1/workloads/" + validWorkloadID + "/specs"
	recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + "?limit=3&cursor=c", ""})
	if recorder.Code != http.StatusOK || fake.limit != 3 || fake.cursor != "c" || !strings.Contains(recorder.Body.String(), `"next_cursor":"v1"`) {
		test.Errorf("limit と cursor を渡し、続きが返るはずが %d、%s でした", recorder.Code, recorder.Body.String())
	}
	fake.err = model.ErrSpecNotFound
	if recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + "/9", ""}); recorder.Code != http.StatusNotFound || fake.version != 9 {
		test.Errorf("無い版は 404 のはずが %d でした", recorder.Code)
	}
}

// TestInstanceController_List は、Instance の一覧と、Kubernetes に届かないときの 503 を確かめる。
func TestInstanceController_List(test *testing.T) {
	started := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	lastError := "CrashLoopBackOff"
	instances := &fakeInstanceService{instances: []model.Instance{
		{ID: "api-1", SpecVersion: 1, State: model.InstanceRunning, Restarts: 2, StartedAt: &started},
		{ID: "api-2", SpecVersion: 1, State: model.InstanceFailed, LastError: &lastError},
	}}
	path := "/api/v1/workloads/" + validWorkloadID + "/instances"
	recorder := callWorkloadAPI(test, &fakeWorkloadService{}, instances, testRequest{http.MethodGet, path, ""})
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || recorder.Code != http.StatusOK || len(body.Items) != 2 {
		test.Fatalf("200 と 2 件のはずが %d、%s でした", recorder.Code, recorder.Body.String())
	}
	if body.Items[0]["state"] != "running" || body.Items[0]["started_at"] == nil || body.Items[0]["last_error"] != nil || body.Items[1]["last_error"] != "CrashLoopBackOff" || body.Items[1]["started_at"] != nil {
		test.Errorf("項目が写るはずが %v でした", body.Items)
	}
	instances.err = model.ErrClusterUnavailable
	recorder = callWorkloadAPI(test, &fakeWorkloadService{}, instances, testRequest{http.MethodGet, path, ""})
	if content := decodeError(test, recorder); recorder.Code != http.StatusServiceUnavailable || content.Code != web.CodeClusterUnavailable {
		test.Errorf("503 cluster_unavailable のはずが %d %s でした", recorder.Code, content.Code)
	}
	instances.err = model.ErrWorkloadNotFound
	if recorder := callWorkloadAPI(test, &fakeWorkloadService{}, instances, testRequest{http.MethodGet, path, ""}); recorder.Code != http.StatusNotFound {
		test.Errorf("Workload が無ければ 404 のはずが %d でした", recorder.Code)
	}
}

// TestWorkloadController_RequiresAuth は、Workload の API も、鍵が無ければ 401 になることを確かめる。
func TestWorkloadController_RequiresAuth(test *testing.T) {
	router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}), Instances: NewInstanceController(&fakeInstanceService{})})
	for _, path := range []string{"/api/v1/workloads/" + validWorkloadID, "/api/v1/workloads/" + validWorkloadID + "/instances", "/api/v1/tenants/" + validTenantID + "/workloads"} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(test.Context(), http.MethodGet, path, nil))
		if recorder.Code != http.StatusUnauthorized {
			test.Errorf("%s は 401 のはずが %d でした", path, recorder.Code)
		}
	}
}
