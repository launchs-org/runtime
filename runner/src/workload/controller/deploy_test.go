package controller

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Deploy は、受け取った入力を記録する。
func (fake *fakeWorkloadService) Deploy(_ context.Context, _ sharedmodel.WorkloadID, input model.SpecInput) (model.Workload, error) {
	fake.called, fake.specInput = "deploy", input
	return fake.workload, fake.err
}

// Rollback は、受け取った版を記録する。
func (fake *fakeWorkloadService) Rollback(_ context.Context, _ sharedmodel.WorkloadID, version model.SpecVersion) (model.Workload, error) {
	fake.called, fake.version = "rollback", version.Int()
	return fake.workload, fake.err
}

// TestWorkloadController_Deploy は、デプロイの本文(Spec そのもの)が service の入力になり、202 と Workload を返すことを確かめる。
func TestWorkloadController_Deploy(test *testing.T) {
	fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
	body := `{"image":"nginx:1.28","env":[{"name":"A","value":"b","secret":true}],"ports":[{"name":"web","port":80,"protocol":"http"}],"command":["run"]}`
	recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/workloads/" + validWorkloadID + "/specs", body})
	if recorder.Code != http.StatusAccepted || fake.called != "deploy" {
		test.Fatalf("202 で deploy を呼ぶはずが %d、%q でした: %s", recorder.Code, fake.called, recorder.Body.String())
	}
	want := model.SpecInput{
		Image: "nginx:1.28", Env: []model.EnvInput{{Name: "A", Value: plain("b"), Secret: true}},
		Ports: []model.PortInput{{Name: "web", Port: 80, Protocol: "http"}}, Command: []string{"run"},
	}
	if !reflect.DeepEqual(fake.specInput, want) {
		test.Errorf("本文が入力になるはずが %+v でした", fake.specInput)
	}
	if !strings.Contains(recorder.Body.String(), `"spec_version"`) {
		test.Errorf("Workload を返すはずが %s でした", recorder.Body.String())
	}
}

// TestWorkloadController_DeployRejects は、デプロイの本文とエラーが、番号と code と項目の場所(spec. なし)に対応することを確かめる。
func TestWorkloadController_DeployRejects(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/specs"
	cases := []struct {
		name       string
		body       string
		serviceErr error
		wantStatus int
		wantCode   string
		wantField  string
		wantCalled bool
	}{
		{"知らない項目は 400", `{"image":"a","nope":1}`, nil, 400, web.CodeInvalidRequest, "nope", false},
		{"Spec を spec の下に包んで送ると、知らない項目で 400", `{"spec":{"image":"a"}}`, nil, 400, web.CodeInvalidRequest, "spec", false},
		{"入力の不正は 400", `{"image":"a"}`, &rule.InputError{Problems: []rule.FieldProblem{{Field: "ports[0].port", Message: "範囲外"}}}, 400, web.CodeInvalidRequest, "ports[0].port", true},
		{"env と files が大きすぎれば 400 spec_too_large(場所に spec. が付かない)", `{"image":"a"}`, model.ErrSpecTooLarge, 400, web.CodeSpecTooLarge, "env", true},
		{"イメージが無ければ 400 image_not_found(場所は image)", `{"image":"a"}`, rule.ErrImageNotFound, 400, web.CodeImageNotFound, "image", true},
		{"レジストリに問い合わせられなければ 502", `{"image":"a"}`, rule.ErrRegistryUnavailable, 502, web.CodeRegistryUnavailable, "", true},
		{"削除中なら 409 deleting", `{"image":"a"}`, rule.ErrWorkloadDeleting, 409, web.CodeDeleting, "", true},
		{"Tenant が削除中なら 409 deleting", `{"image":"a"}`, rule.ErrTenantDeleting, 409, web.CodeDeleting, "", true},
		{"Workload が無ければ 404", `{"image":"a"}`, rule.ErrWorkloadNotFound, 404, web.CodeNotFound, "", true},
		{"想定外のエラーは 500 で、中身を出さない", `{"image":"a"}`, errors.New("password=hunter2"), 500, web.CodeInternal, "", true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{err: testCase.serviceErr}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, path, testCase.body})
			content := decodeError(test, recorder)
			if recorder.Code != testCase.wantStatus || content.Code != testCase.wantCode {
				test.Errorf("%d %s のはずが %d %s でした", testCase.wantStatus, testCase.wantCode, recorder.Code, content.Code)
			}
			if testCase.wantField != "" && (len(content.Details) == 0 || content.Details[0].Field != testCase.wantField) {
				test.Errorf("details の項目が %s のはずが %+v でした", testCase.wantField, content.Details)
			}
			if (fake.called != "") != testCase.wantCalled || strings.Contains(recorder.Body.String(), "hunter2") {
				test.Errorf("service を呼ぶかが %v のはずが %q でした", testCase.wantCalled, fake.called)
			}
		})
	}
}

// TestWorkloadController_Restart は、再起動が 202 を返し、エラーが番号と code に対応することを確かめる。
func TestWorkloadController_Restart(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/restart"
	cases := []struct {
		name       string
		path       string
		serviceErr error
		wantStatus int
		wantCode   string
		wantCalled bool
	}{
		{"受け付けたら 202", path, nil, 202, "", true},
		{"削除中なら 409 deleting", path, rule.ErrWorkloadDeleting, 409, web.CodeDeleting, true},
		{"job なら 409 not_supported_for_job", path, model.ErrNotSupportedForJob, 409, web.CodeNotSupportedForJob, true},
		{"無ければ 404", path, rule.ErrWorkloadNotFound, 404, web.CodeNotFound, true},
		{"ID が UUID でなければ 404(service を呼ばない)", "/api/v1/workloads/abc/restart", nil, 404, web.CodeNotFound, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{workload: newFakeWorkload(test), err: testCase.serviceErr}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, testCase.path, ""})
			if recorder.Code != testCase.wantStatus || (fake.called == "restart") != testCase.wantCalled {
				test.Fatalf("%d で呼ぶかが %v のはずが %d、%q でした", testCase.wantStatus, testCase.wantCalled, recorder.Code, fake.called)
			}
			if testCase.wantCode != "" && decodeError(test, recorder).Code != testCase.wantCode {
				test.Errorf("code が %s のはずが %s でした", testCase.wantCode, recorder.Body.String())
			}
		})
	}
}

// TestWorkloadController_Rollback は、巻き戻しの本文(version)が service に渡り、エラーが番号と code に対応することを確かめる。
func TestWorkloadController_Rollback(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/rollback"
	cases := []struct {
		name       string
		path       string
		body       string
		serviceErr error
		wantStatus int
		wantCode   string
		wantCalled bool
	}{
		{"版を渡すと 202", path, `{"version":3}`, nil, 202, "", true},
		{"version が無ければ 400", path, `{}`, nil, 400, web.CodeInvalidRequest, false},
		{"知らない項目は 400", path, `{"version":1,"x":1}`, nil, 400, web.CodeInvalidRequest, false},
		{"版が数でなければ 400", path, `{"version":"1"}`, nil, 400, web.CodeInvalidRequest, false},
		{"版が無ければ 404", path, `{"version":9}`, model.ErrSpecNotFound, 404, web.CodeNotFound, true},
		{"削除中なら 409 deleting", path, `{"version":1}`, rule.ErrWorkloadDeleting, 409, web.CodeDeleting, true},
		{"0 以下の版は 400(service を呼ばない)", path, `{"version":0}`, nil, 400, web.CodeInvalidRequest, false},
		{"int32 を超える版は 404(service を呼ばない)", path, `{"version":4294967296}`, nil, 404, web.CodeNotFound, false},
		{"Workload の ID が UUID でなければ 404", "/api/v1/workloads/abc/rollback", `{"version":1}`, nil, 404, web.CodeNotFound, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{workload: newFakeWorkload(test), err: testCase.serviceErr}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, testCase.path, testCase.body})
			if recorder.Code != testCase.wantStatus || (fake.called != "") != testCase.wantCalled {
				test.Fatalf("%d で呼ぶかが %v のはずが %d、%q でした", testCase.wantStatus, testCase.wantCalled, recorder.Code, fake.called)
			}
			if testCase.wantCode != "" && decodeError(test, recorder).Code != testCase.wantCode {
				test.Errorf("code が %s のはずが %s でした", testCase.wantCode, recorder.Body.String())
			}
		})
	}
	fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
	callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, path, `{"version":3}`})
	if fake.version != 3 {
		test.Errorf("版 3 が渡るはずが %d でした", fake.version)
	}
}
