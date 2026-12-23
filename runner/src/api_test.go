package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apikeymodel "github.com/launchs-org/runner/api_key/model"
	apikeyservice "github.com/launchs-org/runner/api_key/service"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/controller"
	"github.com/launchs-org/runner/model"
	"github.com/launchs-org/runner/service"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// canaryValue は、API に送り、どこにも出てはいけない秘密の値(見張り用の偽の値)を返す。
// 文字列の定数にしないのは、秘密の値の検査(gitleaks)に、本物の鍵と見間違えられないようにするため。
func canaryValue() string { return strings.Repeat("canary-", 3) + "end" }

// testPaaSKey は、テストで使う PaaS の鍵(32 文字以上の偽の値)を返す。canaryValue と同じ理由で、関数にする。
func testPaaSKey() string { return strings.Repeat("paas-", 8) }

// memoryStore は、メモリの中に Workload と Spec を持つ service.WorkloadStore の偽物。
type memoryStore struct {
	workloads []model.Workload
	specs     []model.SpecRecord
	createErr error // 設定すると、作成がこのエラーで失敗する
}

// Create は保存する。
func (fake *memoryStore) Create(_ context.Context, workload model.Workload, spec model.SpecRecord) error {
	if fake.createErr != nil {
		return fake.createErr
	}
	fake.workloads, fake.specs = append(fake.workloads, workload), append(fake.specs, spec)
	return nil
}

// Get は ID で探す。
func (fake *memoryStore) Get(_ context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	for _, workload := range fake.workloads {
		if workload.ID() == id {
			return workload, nil
		}
	}
	return model.Workload{}, rule.ErrWorkloadNotFound
}

// List は全部返す。
func (fake *memoryStore) List(context.Context, sharedmodel.TenantID, *model.WorkloadCursor, int, []string) ([]model.Workload, error) {
	return fake.workloads, nil
}

// Update は、change を適用して保存する。
func (fake *memoryStore) Update(_ context.Context, id sharedmodel.WorkloadID, change func(*model.Workload) error) (model.Workload, error) {
	for index := range fake.workloads {
		if fake.workloads[index].ID() == id {
			if err := change(&fake.workloads[index]); err != nil {
				return model.Workload{}, err
			}
			return fake.workloads[index], nil
		}
	}
	return model.Workload{}, rule.ErrWorkloadNotFound
}

// GetSpec は、保存した Spec を戻して返す。
func (fake *memoryStore) GetSpec(_ context.Context, id sharedmodel.WorkloadID, version int) (model.Spec, error) {
	for _, record := range fake.specs {
		if record.WorkloadID == id && record.Version == version {
			return model.RestoreSpec(record), nil
		}
	}
	return model.Spec{}, model.ErrSpecNotFound
}

// ListSpecs は、保存した Spec を全部返す。
func (fake *memoryStore) ListSpecs(_ context.Context, id sharedmodel.WorkloadID, _ *model.SpecCursor, _ int, _ int64) ([]model.Spec, bool, error) {
	var specs []model.Spec
	for _, record := range fake.specs {
		if record.WorkloadID == id {
			specs = append(specs, model.RestoreSpec(record))
		}
	}
	return specs, false, nil
}

// readyTenants は、いつも使える Tenant を返す service.TenantReader の偽物。
type readyTenants struct{}

// Get は使える Tenant を返す。
func (readyTenants) Get(_ context.Context, id sharedmodel.TenantID) (model.Tenant, error) {
	return model.RestoreTenant(model.TenantRecord{ID: id}), nil
}

// stubImages は、決めた結果を返す service.ImageResolver の偽物。
type stubImages struct{ err error }

// Resolve は、決めたエラーか、固定した digest を返す。
func (fake stubImages) Resolve(_ context.Context, image model.ImageRef) (model.ImageDigest, error) {
	if fake.err != nil {
		return "", fake.err
	}
	return model.ImageDigest("docker.io/library/" + strings.SplitN(image.String(), ":", 2)[0] + "@sha256:abc"), nil
}

// swapImages は、問い合わせ先を後から差し替えられる service.ImageResolver。
// 作成は成功させ、その後のデプロイだけレジストリの失敗にする、といったテストに使う。
type swapImages struct{ inner service.ImageResolver }

// Resolve は、今の問い合わせ先に任せる。
func (fake *swapImages) Resolve(ctx context.Context, image model.ImageRef) (model.ImageDigest, error) {
	return fake.inner.Resolve(ctx, image)
}

// failingSealer は、必ず失敗する service.SecretSealer の偽物。
type failingSealer struct{}

// Seal は必ず失敗する。
func (failingSealer) Seal(secret.Value, secret.Slot) (secret.Sealed, error) {
	return secret.Sealed{}, errors.New("暗号化に失敗")
}

// okPinger は、いつも成功する、/healthz の確認の偽物。
type okPinger struct{}

// Ping は成功する。
func (okPinger) Ping(context.Context) error { return nil }

// apiHarness は、controller から service、model までを本物でつなぎ、保存先と外部への問い合わせだけを偽物にした API。
type apiHarness struct {
	router http.Handler
	store  *memoryStore
	logs   *bytes.Buffer
	images *swapImages
}

// newAPIHarness は、API を組み立てる。ログは、このテストの間だけバッファーに集める。
func newAPIHarness(test *testing.T, images service.ImageResolver, sealer service.SecretSealer) *apiHarness {
	test.Helper()
	return newAPIHarnessOpening(test, images, sealer, newCipher(test))
}

// newAPIHarnessOpening は、保存した秘密の値を復号する道具(opener)も指定して、API を組み立てる。
// 暗号化と違う鍵で復号させ、復号の失敗を作るのに使う。
func newAPIHarnessOpening(test *testing.T, images service.ImageResolver, sealer service.SecretSealer, opener service.SecretOpener) *apiHarness {
	test.Helper()
	logs := &bytes.Buffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	test.Cleanup(func() { slog.SetDefault(previous) })

	key, err := apikeymodel.NewPaaSKey(testPaaSKey())
	if err != nil {
		test.Fatal(err)
	}
	store := &memoryStore{}
	swappable := &swapImages{inner: images}
	workloads := service.NewWorkloadService(service.WorkloadDependencies{
		Store: store, Tenants: readyTenants{}, Images: swappable, Sealer: sealer, Opener: opener, NewID: model.NewWorkloadID,
		Now:    func() time.Time { return time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC) },
		Limits: model.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600, MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400},
	})
	router := controller.NewRouter(controller.NewHealthController(okPinger{}, okPinger{}), controller.Access{Authenticator: apikeyservice.NewAuthService(key, nil, nil)}, controller.Controllers{Tenants: controller.NewTenantController(nil), Workloads: controller.NewWorkloadController(workloads, model.ClusterDomain{}), Instances: controller.NewInstanceController(nil)})
	return &apiHarness{router: router, store: store, logs: logs, images: swappable}
}

// call は、認証つきで API を呼び、応答の本文を返す。
func (harness *apiHarness) call(test *testing.T, method, path, body string) (int, string) {
	test.Helper()
	request := httptest.NewRequestWithContext(test.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testPaaSKey())
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	harness.router.ServeHTTP(recorder, request)
	return recorder.Code, recorder.Body.String()
}

// secretBody は、秘密の値(canaryValue())を env と files に持つ作成の本文を作る。extra は、Spec に足す JSON の断片。
func secretBody(name, extra string) string {
	return `{"name":"` + name + `","type":"long_running","count":1,"spec":{"image":"nginx:1.27","env":[` +
		`{"name":"TOKEN","value":"` + canaryValue() + `","secret":true},{"name":"PLAIN","value":"visible"}],` +
		`"files":[{"path":"/etc/key","content":"` + canaryValue() + `","secret":true}]` + extra + `}}`
}

// TestAPI_SecretsNeverLeak は、秘密の値を含む要求が、成功、入力の不正(400)、レジストリの失敗(502)、内部の失敗(500)のどれになっても、
// 応答にもログにも値が出ないことを確かめる。controller から service、model までを本物でつないで確かめる。
func TestAPI_SecretsNeverLeak(test *testing.T) {
	path := "/api/v1/tenants/" + testTenant + "/workloads"
	cases := []struct {
		name       string
		images     service.ImageResolver
		sealer     service.SecretSealer
		body       string
		wantStatus int
	}{
		{"成功(202)", stubImages{}, newCipher(test), secretBody("api", ""), http.StatusAccepted},
		{"name の不正(400)", stubImages{}, newCipher(test), secretBody("BAD NAME", ""), http.StatusBadRequest},
		{"別の項目の不正と同時(400)", stubImages{}, newCipher(test), secretBody("api", `,"resources":{"memory_mib":0},"mounts":[{"volume":"data","path":"relative"}]`), http.StatusBadRequest},
		{"value が無い項目と同時(400)", stubImages{}, newCipher(test), strings.Replace(secretBody("api", ""), `"value":"visible"`, `"x":1`, 1), http.StatusBadRequest},
		{"秘密の値の NUL(400)", stubImages{}, newCipher(test), strings.Replace(secretBody("api", ""), canaryValue(), canaryValue()+`\u0000`, 1), http.StatusBadRequest},
		{"レジストリの想定外のエラー(500)", stubImages{err: errors.New("registry: " + model.ErrRegistryUnavailable.Error() + ": HTTP 500")}, newCipher(test), secretBody("api", ""), http.StatusInternalServerError},
		{"レジストリが使えない(502)", stubImages{err: model.ErrRegistryUnavailable}, newCipher(test), secretBody("api", ""), http.StatusBadGateway},
		{"イメージが無い(400)", stubImages{err: model.ErrImageNotFound}, newCipher(test), secretBody("api", ""), http.StatusBadRequest},
		{"暗号化の失敗(500)", stubImages{}, failingSealer{}, secretBody("api", ""), http.StatusInternalServerError},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			harness := newAPIHarness(test, testCase.images, testCase.sealer)
			status, body := harness.call(test, http.MethodPost, path, testCase.body)
			if status != testCase.wantStatus {
				test.Errorf("%d のはずが %d でした: %s", testCase.wantStatus, status, body)
			}
			if strings.Contains(body, canaryValue()) {
				test.Errorf("応答に秘密の値が出ています: %s", body)
			}
			if strings.Contains(harness.logs.String(), canaryValue()) {
				test.Errorf("ログに秘密の値が出ています: %s", harness.logs.String())
			}
			if status == http.StatusInternalServerError && strings.Contains(body, "暗号化に失敗") {
				test.Errorf("500 の応答に内部のエラーの文が出ています: %s", body)
			}
			if status == http.StatusAccepted {
				checkStoredWithoutSecret(test, harness)
			}
		})
	}
}

// checkStoredWithoutSecret は、保存された Spec に平文の秘密の値が無く、取得の API の応答にも値が出ないことを確かめる。
func checkStoredWithoutSecret(test *testing.T, harness *apiHarness) {
	test.Helper()
	record := harness.store.specs[0]
	if record.Env[0].Value != nil || record.Env[0].Ciphertext == "" || record.Files[0].Content != nil || record.Files[0].Ciphertext == "" {
		test.Errorf("秘密の値は暗号文だけで保存されるはずが %+v、%+v でした", record.Env[0], record.Files[0])
	}
	id := harness.store.workloads[0].ID().String()
	for _, path := range []string{"/api/v1/workloads/" + id + "/specs/1", "/api/v1/workloads/" + id + "/specs", "/api/v1/workloads/" + id} {
		status, body := harness.call(test, http.MethodGet, path, "")
		if status != http.StatusOK || strings.Contains(body, canaryValue()) || strings.Contains(body, record.Env[0].Ciphertext) {
			test.Errorf("%s: 200 で、値も暗号文も出ないはずが %d、%s でした", path, status, body)
		}
	}
}

// TestAPI_ValueRequired は、env の value と files の content が、省略と null で 400(項目の場所つき)になり、空文字は通ることを、
// controller から model まで通して確かめる。
func TestAPI_ValueRequired(test *testing.T) {
	path := "/api/v1/tenants/" + testTenant + "/workloads"
	cases := []struct {
		name       string
		spec       string
		wantStatus int
		wantField  string
	}{
		{"env の value の省略", `"env":[{"name":"A"}]`, http.StatusBadRequest, "spec.env[0].value"},
		{"env の value が null", `"env":[{"name":"A","value":null}]`, http.StatusBadRequest, "spec.env[0].value"},
		{"2つ目の env の value の省略", `"env":[{"name":"A","value":"x"},{"name":"B"}]`, http.StatusBadRequest, "spec.env[1].value"},
		{"env の value が空文字", `"env":[{"name":"A","value":""}]`, http.StatusAccepted, ""},
		{"files の content の省略", `"files":[{"path":"/a"}]`, http.StatusBadRequest, "spec.files[0].content"},
		{"files の content が null", `"files":[{"path":"/a","content":null,"secret":true}]`, http.StatusBadRequest, "spec.files[0].content"},
		{"files の content が空文字", `"files":[{"path":"/a","content":""}]`, http.StatusAccepted, ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			harness := newAPIHarness(test, stubImages{}, newCipher(test))
			body := `{"name":"api","type":"long_running","count":1,"spec":{"image":"nginx",` + testCase.spec + `}}`
			status, response := harness.call(test, http.MethodPost, path, body)
			if status != testCase.wantStatus {
				test.Fatalf("%d のはずが %d、%s でした", testCase.wantStatus, status, response)
			}
			if testCase.wantField != "" && !strings.Contains(response, `"field":"`+testCase.wantField+`"`) {
				test.Errorf("details に %s が含まれるはずが %s でした", testCase.wantField, response)
			}
		})
	}
}

// testTenant は、テストで使う Tenant の ID。
const testTenant = "0190a1b2-0000-7000-8000-00000000aaaa"

// newCipher は、テストに使う、本物の暗号化の道具を作る(鍵は本番の値ではない)。
func newCipher(test *testing.T) *secret.Cipher {
	test.Helper()
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// setImages は、以後の問い合わせ先を差し替える。
func (harness *apiHarness) setImages(images service.ImageResolver) {
	harness.images.inner = images
}
