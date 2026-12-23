package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/web"
	"github.com/launchs-org/runner/model"
)

// 偽物の部品

type fakeAuthenticator struct {
	validToken string
}

func (fake fakeAuthenticator) Authenticate(_ context.Context, token string) (auth.Principal, error) {
	if token == fake.validToken {
		return auth.Principal{Kind: auth.PrincipalPaaS}, nil
	}
	return auth.Principal{}, auth.ErrUnauthorized
}

type fakePinger struct {
	err error
}

func (fake fakePinger) Ping(context.Context) error {
	return fake.err
}

const testToken = "test-token-0123456789-0123456789-abcd"

func newTestRouter(databaseErr, clusterErr error) http.Handler {
	health := NewHealthController(fakePinger{err: databaseErr}, fakePinger{err: clusterErr})
	return NewRouter(health, Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}), Instances: NewInstanceController(&fakeInstanceService{})})
}

// decodeError は応答の本文をエラーの形として読む。形が違えばテストを失敗にする。
func decodeError(test *testing.T, recorder *httptest.ResponseRecorder) web.ErrorContent {
	test.Helper()
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json" {
		test.Fatalf("Content-Type が application/json のはずが %q でした", contentType)
	}
	var body web.ErrorBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		test.Fatalf("エラーの形で読めません: %v(%s)", err, recorder.Body.String())
	}
	if body.Error.Code == "" || body.Error.Message == "" {
		test.Fatalf("code と message が入っていません: %s", recorder.Body.String())
	}
	return body.Error
}

func TestRouter_Healthz(test *testing.T) {
	cases := []struct {
		name        string
		databaseErr error
		clusterErr  error
		wantStatus  int
		wantCode    string
	}{
		{name: "DB と Kubernetes に接続できれば 200", wantStatus: http.StatusOK},
		{name: "DB に接続できなければ 503", databaseErr: errors.New("切断"), wantStatus: http.StatusServiceUnavailable, wantCode: web.CodeDatabaseUnavailable},
		{name: "Kubernetes に接続できなければ 503", clusterErr: errors.New("権限が無い"), wantStatus: http.StatusServiceUnavailable, wantCode: web.CodeClusterUnavailable},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			recorder := httptest.NewRecorder()
			// 鍵は付けない(/healthz は認証なしで呼べる)
			newTestRouter(testCase.databaseErr, testCase.clusterErr).ServeHTTP(recorder, httptest.NewRequestWithContext(test.Context(), http.MethodGet, "/healthz", nil))
			if recorder.Code != testCase.wantStatus {
				test.Fatalf("HTTP の番号が %d のはずが %d でした", testCase.wantStatus, recorder.Code)
			}
			if testCase.wantCode != "" {
				if got := decodeError(test, recorder); got.Code != testCase.wantCode {
					test.Errorf("code が %q のはずが %q でした", testCase.wantCode, got.Code)
				}
				if body := recorder.Body.String(); strings.Contains(body, "切断") || strings.Contains(body, "権限が無い") {
					test.Error("原因の詳しい中身が応答に出ています")
				}
			}
		})
	}
}

func TestRouter_APIRequiresAuth(test *testing.T) {
	cases := []struct {
		name          string
		authorization string
		wantStatus    int
		wantCode      string
	}{
		{name: "鍵が無ければ 401", authorization: "", wantStatus: http.StatusUnauthorized, wantCode: web.CodeUnauthorized},
		{name: "違う鍵なら 401", authorization: "Bearer wrong", wantStatus: http.StatusUnauthorized, wantCode: web.CodeUnauthorized},
		{name: "Bearer が無ければ 401", authorization: testToken, wantStatus: http.StatusUnauthorized, wantCode: web.CodeUnauthorized},
		{name: "Basic なら 401", authorization: "Basic " + testToken, wantStatus: http.StatusUnauthorized, wantCode: web.CodeUnauthorized},
		{name: "Bearer の後が空なら 401", authorization: "Bearer ", wantStatus: http.StatusUnauthorized, wantCode: web.CodeUnauthorized},
		{name: "正しい鍵なら認証を通り、知らないパスは 404", authorization: "Bearer " + testToken, wantStatus: http.StatusNotFound, wantCode: web.CodeNotFound},
		{name: "方式の名前は大文字と小文字を区別しない", authorization: "bearer " + testToken, wantStatus: http.StatusNotFound, wantCode: web.CodeNotFound},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			request := httptest.NewRequestWithContext(test.Context(), http.MethodGet, "/api/v1/no-such-path", nil)
			if testCase.authorization != "" {
				request.Header.Set("Authorization", testCase.authorization)
			}
			recorder := httptest.NewRecorder()
			newTestRouter(nil, nil).ServeHTTP(recorder, request)
			if recorder.Code != testCase.wantStatus {
				test.Fatalf("HTTP の番号が %d のはずが %d でした", testCase.wantStatus, recorder.Code)
			}
			if got := decodeError(test, recorder); got.Code != testCase.wantCode {
				test.Errorf("code が %q のはずが %q でした", testCase.wantCode, got.Code)
			}
			if testCase.wantStatus == http.StatusUnauthorized && recorder.Header().Get("WWW-Authenticate") == "" {
				test.Error("401 なのに WWW-Authenticate がありません")
			}
		})
	}
}

func TestRouter_UnknownPathOutsideAPI(test *testing.T) {
	recorder := httptest.NewRecorder()
	newTestRouter(nil, nil).ServeHTTP(recorder, httptest.NewRequestWithContext(test.Context(), http.MethodGet, "/unknown", nil))
	if recorder.Code != http.StatusNotFound {
		test.Fatalf("404 のはずが %d でした", recorder.Code)
	}
	if got := decodeError(test, recorder); got.Code != web.CodeNotFound {
		test.Errorf("code が not_found のはずが %q でした", got.Code)
	}
}
