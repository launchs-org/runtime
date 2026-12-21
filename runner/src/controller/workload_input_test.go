package controller

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/launchs-org/runner/model"
)

// TestWorkloadController_ListGiven は、まだ使えない一覧の項目(mounts、api_permissions)が、
// 省略、null、空の配列なら「送られていない」、それ以外は「送られた」として model に渡ることを確かめる。
func TestWorkloadController_ListGiven(test *testing.T) {
	cases := []struct {
		name  string
		field string
		given bool
	}{
		{"省略は送られていない", ``, false},
		{"null は送られていない", `,"mounts":null,"api_permissions":null`, false},
		{"空の配列は送られていない", `,"mounts":[],"api_permissions":[]`, false},
		{"空白入りの空の配列も送られていない", `,"mounts":[ ],"api_permissions":[
		]`, false},
		{"中身のある配列は送られた", `,"mounts":[{"volume":"v"}],"api_permissions":[{"action":"x"}]`, true},
		{"配列でない文字列は送られた", `,"mounts":"x","api_permissions":"y"`, true},
		{"オブジェクトは送られた", `,"mounts":{},"api_permissions":{}`, true},
		{"数は送られた", `,"mounts":1,"api_permissions":0`, true},
		{"false は送られた", `,"mounts":false,"api_permissions":false`, true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{workload: newFakeWorkload(test)}
			body := `{"name":"api","type":"long_running","count":1,"spec":{"image":"nginx"` + testCase.field + `}}`
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/tenants/" + validTenantID + "/workloads", body})
			if recorder.Code != http.StatusAccepted {
				test.Fatalf("受け取るはずが %d、%s でした", recorder.Code, recorder.Body.String())
			}
			spec := fake.createInput.Spec
			if spec.MountsGiven != testCase.given || spec.APIPermissionsGiven != testCase.given {
				test.Errorf("送られたかが %v のはずが mounts=%v、api_permissions=%v でした", testCase.given, spec.MountsGiven, spec.APIPermissionsGiven)
			}
		})
	}
}

// TestWorkloadController_SpecVersionRange は、版が int32 の範囲の外(DB の問い合わせが失敗する値)でも、500 でなく 404 になることを確かめる。
func TestWorkloadController_SpecVersionRange(test *testing.T) {
	base := "/api/v1/workloads/" + validWorkloadID + "/specs/"
	cases := []struct {
		name   string
		suffix string
		want   int
		called bool
	}{
		{"1 は通る", "1", http.StatusOK, true},
		{"int32 の最大は通る", "2147483647", http.StatusOK, true},
		{"int32 の最大 + 1 は 404", "2147483648", http.StatusNotFound, false},
		{"int64 の最大は 404", "9223372036854775807", http.StatusNotFound, false},
		{"int64 を超える値は 404", "99999999999999999999", http.StatusNotFound, false},
		{"+1 は別の書き方なので 404", "+1", http.StatusNotFound, false},
		{"01 は別の書き方なので 404", "01", http.StatusNotFound, false},
		{"0 は 404", "0", http.StatusNotFound, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeWorkloadService{spec: newSecretSpec(test)}
			recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, base + testCase.suffix, ""})
			if recorder.Code != testCase.want || (fake.called != "") != testCase.called {
				test.Errorf("%d(service を呼ぶか %v)のはずが %d、%q でした", testCase.want, testCase.called, recorder.Code, fake.called)
			}
		})
	}
}

// TestWorkloadController_SpecListLimit は、Spec の一覧の limit が 1 以上 20 以下で、既定が 10 であることを確かめる。
func TestWorkloadController_SpecListLimit(test *testing.T) {
	path := "/api/v1/workloads/" + validWorkloadID + "/specs"
	cases := []struct {
		query string
		want  int // 0 なら 400
	}{
		{"", 10}, {"?limit=1", 1}, {"?limit=20", 20}, {"?limit=0", 0}, {"?limit=21", 0}, {"?limit=500", 0}, {"?limit=x", 0},
	}
	for _, testCase := range cases {
		fake := &fakeWorkloadService{}
		recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, path + testCase.query, ""})
		if testCase.want == 0 {
			content := decodeError(test, recorder)
			if recorder.Code != http.StatusBadRequest || content.Code != codeInvalidRequest || fake.called != "" || len(content.Details) == 0 || content.Details[0].Field != "limit" {
				test.Errorf("%q は 400 のはずが %d でした", testCase.query, recorder.Code)
			}
			continue
		}
		if recorder.Code != http.StatusOK || fake.limit != testCase.want {
			test.Errorf("%q は limit %d のはずが %d、%d でした", testCase.query, testCase.want, recorder.Code, fake.limit)
		}
	}
	// Workload の一覧は、これまでどおり 500 まで
	listPath := "/api/v1/tenants/" + validTenantID + "/workloads"
	if recorder := callWorkloadAPI(test, &fakeWorkloadService{}, &fakeInstanceService{}, testRequest{http.MethodGet, listPath + "?limit=500", ""}); recorder.Code != http.StatusOK {
		test.Errorf("Workload の一覧は 500 まで通るはずが %d でした", recorder.Code)
	}
}

// TestWorkloadController_SpecCursorRejected は、Spec の一覧の cursor の不正が 500 でなく 400 になることを確かめる。
func TestWorkloadController_SpecCursorRejected(test *testing.T) {
	fake := &fakeWorkloadService{err: model.ErrInvalidCursor}
	recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodGet, "/api/v1/workloads/" + validWorkloadID + "/specs?cursor=bad", ""})
	content := decodeError(test, recorder)
	if recorder.Code != http.StatusBadRequest || content.Code != codeInvalidRequest || len(content.Details) == 0 || content.Details[0].Field != "cursor" {
		test.Errorf("400 invalid_request(cursor)のはずが %d、%+v でした", recorder.Code, content)
	}
}

// TestWorkloadController_DetailsCapped は、不正な項目が多くても、details は 100 件までで、切ったことを知らせることを確かめる。
func TestWorkloadController_DetailsCapped(test *testing.T) {
	for _, count := range []int{99, 100, 101, 5000} {
		problems := make([]model.FieldProblem, 0, count)
		for index := range count {
			problems = append(problems, model.FieldProblem{Field: fmt.Sprintf("spec.env[%d].name", index), Message: "不正"})
		}
		fake := &fakeWorkloadService{err: &model.InputError{Problems: problems}}
		recorder := callWorkloadAPI(test, fake, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/tenants/" + validTenantID + "/workloads",
			`{"name":"api","type":"long_running","count":1,"spec":{"image":"nginx"}}`})
		details := decodeError(test, recorder).Details
		want := min(count, 100)
		if count > 100 {
			want = 101 // 100 件と、切ったことを知らせる1件
		}
		if len(details) != want {
			test.Errorf("%d 件の不正の details は %d 件のはずが %d 件でした", count, want, len(details))
		}
		if count > 100 && !strings.Contains(details[len(details)-1].Message, fmt.Sprint(count-100)) {
			test.Errorf("最後の項目で、切った件数 %d を知らせるはずが %q でした", count-100, details[len(details)-1].Message)
		}
	}
}

// TestRequest_TypeErrorNoGoNames は、型の違いの応答に、Go の型の名前(controller.specRequest など)が出ないことを確かめる。
func TestRequest_TypeErrorNoGoNames(test *testing.T) {
	cases := []struct {
		name string
		body string
		want string // details の message に入るはずの言葉
	}{
		{"spec が文字列", `{"name":"api","spec":"x"}`, "オブジェクト"},
		{"count が文字列", `{"name":"api","count":"x"}`, "整数"},
		{"name が数", `{"name":1}`, "文字列"},
		{"env が文字列", `{"name":"api","spec":{"image":"a","env":"x"}}`, "配列"},
		{"env の value が数", `{"name":"api","spec":{"image":"a","env":[{"name":"A","value":1}]}}`, "文字列"},
		{"secret が文字列", `{"name":"api","spec":{"image":"a","env":[{"name":"A","value":"v","secret":"yes"}]}}`, "真偽値"},
		{"count が小数", `{"name":"api","count":1.5}`, "整数"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			recorder := callWorkloadAPI(test, &fakeWorkloadService{}, &fakeInstanceService{}, testRequest{http.MethodPost, "/api/v1/tenants/" + validTenantID + "/workloads", testCase.body})
			content := decodeError(test, recorder)
			if recorder.Code != http.StatusBadRequest || len(content.Details) == 0 {
				test.Fatalf("400 と details のはずが %d、%s でした", recorder.Code, recorder.Body.String())
			}
			message := content.Details[0].Message
			for _, goName := range []string{"controller.", "model.", "secret.", "main.", "*", "float64", "int64", "string", "bool"} {
				if strings.Contains(message, goName) || strings.Contains(recorder.Body.String(), "specRequest") {
					test.Errorf("Go の型の名前 %q が応答に出ています: %s", goName, recorder.Body.String())
				}
			}
			if !strings.Contains(message, testCase.want) {
				test.Errorf("details に %q が含まれるはずが %q でした", testCase.want, message)
			}
		})
	}
}
