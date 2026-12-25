package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/access/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeAccessService は、受け取った入力を記録する AccessService の偽物。
type fakeAccessService struct {
	input model.QueryInput
	err   error
}

// List は記録して、1件を返す。
func (fake *fakeAccessService) List(_ context.Context, _ sharedmodel.RouteID, input model.QueryInput) (model.Page, error) {
	fake.input = input
	address := "203.0.113.9"
	return model.Page{Items: []model.Entry{
		{Time: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), WorkloadID: "w-1", Method: "GET", Host: "h", Path: "/a", Status: 200, Duration: 12345 * time.Microsecond, SentBytes: 7, ClientIP: &address},
		{Time: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)},
	}, NextCursor: "next"}, fake.err
}

// TestAccessController_List は、応答の形と、エラーの番号と、入力の受け渡しを確かめる。
func TestAccessController_List(test *testing.T) {
	const path = "/api/v1/routes/01997a3e-0000-7000-8000-000000000001/access-logs"
	cases := []struct {
		name   string
		path   string
		err    error
		status int
		want   string
	}{
		{name: "一覧", path: path + "?status=2xx&path=/a&limit=5&since=s&until=u&cursor=c", status: http.StatusOK,
			want: `{"time":"2026-12-25T00:00:00Z","workload_id":"w-1","method":"GET","host":"h","path":"/a","status":200,"duration_ms":12.345,"sent_bytes":7,"client_ip":"203.0.113.9"}`},
		{name: "接続元が無ければ null", path: path, status: http.StatusOK, want: `"client_ip":null`},
		{name: "続きの位置", path: path, status: http.StatusOK, want: `"next_cursor":"next"`},
		{name: "UUID でない", path: "/api/v1/routes/x/access-logs", status: http.StatusNotFound, want: "not_found"},
		{name: "無い Route", path: path, err: model.ErrRouteNotFound, status: http.StatusNotFound, want: "not_found"},
		{name: "件数が数でない", path: path + "?limit=x", status: http.StatusBadRequest, want: "limit"},
		{name: "中の失敗", path: path, err: errors.New("秘密の値"), status: http.StatusInternalServerError, want: "internal"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeAccessService{err: testCase.err}
			mux := http.NewServeMux()
			for _, route := range NewAccessController(fake).Routes() {
				if route.Action != "" {
					test.Error("Workload の鍵には開かないはずです")
				}
				mux.HandleFunc(route.Pattern, route.Handler)
			}
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequestWithContext(test.Context(), http.MethodGet, testCase.path, nil))
			body := recorder.Body.String()
			if recorder.Code != testCase.status || !strings.Contains(body, testCase.want) || strings.Contains(body, "秘密") {
				test.Errorf("%d と %s のはずが %d %s でした", testCase.status, testCase.want, recorder.Code, body)
			}
			if testCase.name == "一覧" && fake.input != (model.QueryInput{Since: "s", Until: "u", Status: "2xx", Path: "/a", Cursor: "c", Limit: 5}) {
				test.Errorf("入力が違います: %+v", fake.input)
			}
		})
	}
}
