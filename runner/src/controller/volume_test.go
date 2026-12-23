package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeVolumeService は、決めた Volume かエラーを返す。
type fakeVolumeService struct{ err error }

// volume は決めた Volume を返す。
func (fake *fakeVolumeService) volume() (model.Volume, error) {
	return model.RestoreVolume(model.VolumeRecord{ID: "v-1", TenantID: "t-1", Name: "data", SizeGiB: 3, Shared: true}), fake.err
}

// Create は決めた値を返す。
func (fake *fakeVolumeService) Create(context.Context, sharedmodel.TenantID, model.VolumeInput) (model.Volume, error) {
	return fake.volume()
}

// Get は決めた値を返す。
func (fake *fakeVolumeService) Get(context.Context, sharedmodel.VolumeID) (model.Volume, error) {
	return fake.volume()
}

// List は1件返す。
func (fake *fakeVolumeService) List(context.Context, sharedmodel.TenantID, int, string) (model.VolumePage, error) {
	volume, err := fake.volume()
	return model.VolumePage{Items: []model.Volume{volume}}, err
}

// Resize は決めた値を返す。
func (fake *fakeVolumeService) Resize(context.Context, sharedmodel.VolumeID, *int) (model.Volume, error) {
	return fake.volume()
}

// Delete は決めた値を返す。
func (fake *fakeVolumeService) Delete(context.Context, sharedmodel.VolumeID) (model.Volume, error) {
	return fake.volume()
}

// TestVolumeController_API は、各 API の番号と応答の形、エラーの code を確かめる。
func TestVolumeController_API(test *testing.T) {
	const id = "01997a3e-0000-7000-8000-000000000001"
	cases := []struct {
		name   string
		method string
		path   string
		body   string
		err    error
		status int
		want   string
	}{
		{"作成", http.MethodPost, "/api/v1/tenants/" + id + "/volumes", `{"name":"data","size_gib":3}`, nil, http.StatusAccepted, `"status":"creating"`},
		{"取得", http.MethodGet, "/api/v1/volumes/" + id, "", nil, http.StatusOK, `"shared":true`},
		{"一覧", http.MethodGet, "/api/v1/tenants/" + id + "/volumes", "", nil, http.StatusOK, `"next_cursor":null`},
		{"容量", http.MethodPatch, "/api/v1/volumes/" + id, `{"size_gib":4}`, nil, http.StatusAccepted, `"reason":null`},
		{"削除", http.MethodDelete, "/api/v1/volumes/" + id, "", nil, http.StatusAccepted, `"size_gib":3`},
		{"知らない項目", http.MethodPatch, "/api/v1/volumes/" + id, `{"shared":true}`, nil, http.StatusBadRequest, "invalid_request"},
		{"作成の本文が壊れている", http.MethodPost, "/api/v1/tenants/" + id + "/volumes", `{`, nil, http.StatusBadRequest, "invalid_request"},
		{"無い", http.MethodGet, "/api/v1/volumes/" + id, "", model.ErrVolumeNotFound, http.StatusNotFound, "not_found"},
		{"ID の形でない", http.MethodGet, "/api/v1/volumes/x", "", nil, http.StatusNotFound, "not_found"},
		{"削除中", http.MethodPatch, "/api/v1/volumes/" + id, `{"size_gib":4}`, model.ErrVolumeDeleting, http.StatusConflict, "deleting"},
		{"name の重複", http.MethodPost, "/api/v1/tenants/" + id + "/volumes", `{}`, model.ErrVolumeNameTaken, http.StatusConflict, "name_taken"},
		{"上限", http.MethodPost, "/api/v1/tenants/" + id + "/volumes", `{}`, model.ErrVolumeQuotaExceeded, http.StatusConflict, "quota_exceeded"},
		{"増やしている途中", http.MethodPatch, "/api/v1/volumes/" + id, `{"size_gib":4}`, model.ErrVolumeResizing, http.StatusConflict, "volume_resizing"},
		{"一覧の Tenant が無い", http.MethodGet, "/api/v1/tenants/" + id + "/volumes", "", model.ErrTenantNotFound, http.StatusNotFound, "not_found"},
		{"一覧の limit", http.MethodGet, "/api/v1/tenants/" + id + "/volumes?limit=0", "", nil, http.StatusBadRequest, "limit"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			router := NewRouter(NewHealthController(fakePinger{}, fakePinger{}), Access{Authenticator: fakeAuthenticator{validToken: testToken}}, Controllers{
				Tenants: NewTenantController(&fakeTenantService{}), Workloads: NewWorkloadController(&fakeWorkloadService{}, model.ClusterDomain{}),
				Instances: NewInstanceController(&fakeInstanceService{}), Logs: NewLogController(&fakeLogService{}, nil, nil),
				Volumes: NewVolumeController(&fakeVolumeService{err: testCase.err}),
			})
			request := httptest.NewRequestWithContext(test.Context(), testCase.method, testCase.path, strings.NewReader(testCase.body))
			request.Header.Set("Authorization", "Bearer "+testToken)
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != testCase.status || !strings.Contains(recorder.Body.String(), testCase.want) {
				test.Errorf("%d と %s のはずが %d %s でした", testCase.status, testCase.want, recorder.Code, recorder.Body.String())
			}
		})
	}
}
