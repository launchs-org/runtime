package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeFollowService は、決めたものを送るか、決めたエラーを返す。
type fakeFollowService struct {
	err    error
	wait   time.Duration // 1行を送る前に待つ時間
	lastID string
}

// Follow は、エラーが無ければ、位置と1行を送る。
func (fake *fakeFollowService) Follow(_ context.Context, _ sharedmodel.WorkloadID, _ model.LogQueryInput, lastEventID string, sink model.LogSink) error {
	fake.lastID = lastEventID
	if fake.err != nil {
		return fake.err
	}
	if err := sink.Position(model.LogPosition{Xid: 1}); err != nil {
		return err
	}
	time.Sleep(fake.wait)
	return sink.Entries([]model.LogEntry{{Xid: 2, ID: 3, Instance: "pod", Stream: model.LogStdout, Message: "<a>\nb", Time: time.Unix(0, 0)}})
}

// TestLogController_Follow は、SSE の形、サーバーの期限を超えて送れること、始める前のエラーを確かめる。
func TestLogController_Follow(test *testing.T) {
	const path = "/api/v1/workloads/01997a3e-0000-7000-8000-000000000001/logs?follow=true"
	cases := []struct {
		name   string
		fake   *fakeFollowService
		status int
		want   []string
	}{
		{name: "サーバーの期限より長くつないでも届く", fake: &fakeFollowService{wait: 300 * time.Millisecond}, status: http.StatusOK,
			want: []string{
				"id: " + model.LogPosition{Xid: 1}.Encode() + "\n\n",
				"id: " + model.LogPosition{Xid: 2, ID: 3}.Encode() + "\ndata: {",
				`"message":"<a>\nb"`, "}\n\n",
			}},
		{name: "上限", fake: &fakeFollowService{err: model.ErrTooManyLogFollows}, status: http.StatusTooManyRequests, want: []string{"rate_limited"}},
		{name: "Workload が無い", fake: &fakeFollowService{err: model.ErrWorkloadNotFound}, status: http.StatusNotFound},
		{name: "入力の不正", fake: &fakeFollowService{err: rule.NewInputError("cursor", "x")}, status: http.StatusBadRequest, want: []string{"cursor"}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{
				Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}),
				Instances: NewInstanceController(&fakeInstanceService{}), Logs: NewLogController(&fakeLogService{}, testCase.fake, time.Now),
			})
			server := httptest.NewUnstartedServer(router)
			server.Config.ReadTimeout, server.Config.WriteTimeout = 100*time.Millisecond, 100*time.Millisecond
			server.Start()
			defer server.Close()
			request, err := http.NewRequestWithContext(test.Context(), http.MethodGet, server.URL+path, nil)
			if err != nil {
				test.Fatal(err)
			}
			request.Header.Set("Authorization", "Bearer "+testToken)
			request.Header.Set("Last-Event-ID", "abc")
			response, err := server.Client().Do(request)
			if err != nil {
				test.Fatal(err)
			}
			defer func() { _ = response.Body.Close() }() // テストの後片付け
			body, err := io.ReadAll(response.Body)
			if err != nil || response.StatusCode != testCase.status || testCase.fake.lastID != "abc" {
				test.Fatalf("%d のはずが %d、%q、%v でした: %s", testCase.status, response.StatusCode, testCase.fake.lastID, err, body)
			}
			for _, want := range testCase.want {
				if !strings.Contains(string(body), want) {
					test.Errorf("%q を含むはずが %q でした", want, body)
				}
			}
			if testCase.status == http.StatusOK && response.Header.Get("Content-Type") != "text/event-stream" {
				test.Errorf("Content-Type が違います: %s", response.Header.Get("Content-Type"))
			}
			if testCase.status == http.StatusTooManyRequests && response.Header.Get("Retry-After") == "" {
				test.Error("Retry-After がありません")
			}
		})
	}
}

// TestLogController_FollowHead は、HEAD では追尾を始めないことを確かめる。
func TestLogController_FollowHead(test *testing.T) {
	// follow の手順が nil なので、呼んでしまえば panic する
	router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{
		Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}),
		Instances: NewInstanceController(&fakeInstanceService{}), Logs: NewLogController(&fakeLogService{}, nil, time.Now),
	})
	request := httptest.NewRequestWithContext(test.Context(), http.MethodHead, "/api/v1/workloads/01997a3e-0000-7000-8000-000000000001/logs?follow=true", nil)
	request.Header.Set("Authorization", "Bearer "+testToken)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusMethodNotAllowed {
		test.Errorf("405 のはずが %d でした", recorder.Code)
	}
}
