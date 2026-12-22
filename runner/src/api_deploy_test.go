package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/launchs-org/runner/model"
	"github.com/launchs-org/runner/service"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Deploy は、今の版と一番大きい版を plan に渡し、返された変更を保存する(repository と同じ動き)。
func (fake *memoryStore) Deploy(_ context.Context, id sharedmodel.WorkloadID, plan func(state model.DeployState) (*model.DeployChange, error)) (model.Workload, error) {
	for index, workload := range fake.workloads {
		if workload.ID() != id {
			continue
		}
		state := model.DeployState{Workload: workload}
		for _, record := range fake.specs {
			if record.WorkloadID != id {
				continue
			}
			state.LatestVersion = max(state.LatestVersion, record.Version)
			if record.Version == workload.SpecVersion() {
				state.Current = record
			}
		}
		change, err := plan(state)
		if err != nil || change == nil {
			return workload, err
		}
		fake.specs = append(fake.specs, change.Spec)
		fake.workloads[index] = change.Workload
		return change.Workload, nil
	}
	return model.Workload{}, model.ErrWorkloadNotFound
}

// Rollback は、指定した版の行を change に渡し、保存する。
func (fake *memoryStore) Rollback(_ context.Context, id sharedmodel.WorkloadID, version int, change func(workload *model.Workload, target *model.SpecRecord) error) (model.Workload, error) {
	for index, workload := range fake.workloads {
		if workload.ID() != id {
			continue
		}
		var target *model.SpecRecord
		for _, record := range fake.specs {
			if record.WorkloadID == id && record.Version == version {
				found := record
				target = &found
			}
		}
		if err := change(&workload, target); err != nil {
			return model.Workload{}, err
		}
		fake.workloads[index] = workload
		return workload, nil
	}
	return model.Workload{}, model.ErrWorkloadNotFound
}

// deployBody は、秘密の値(canaryValue())を env と files に持つ、デプロイの本文を作る。plain は、秘密でない env の値。
func deployBody(plainValue string) string {
	return `{"image":"nginx:1.27","env":[{"name":"PLAIN","value":"` + plainValue + `"},{"name":"TOKEN","value":"` + canaryValue() + `","secret":true}],` +
		`"files":[{"path":"/etc/key","content":"` + canaryValue() + `","secret":true}]}`
}

// specVersionOf は、Workload の応答から spec_version を読む。
func specVersionOf(test *testing.T, body string) int {
	test.Helper()
	var response struct {
		SpecVersion int `json:"spec_version"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		test.Fatalf("応答を読めません: %v: %s", err, body)
	}
	return response.SpecVersion
}

// TestAPI_DeployRoundTrip は、本物の暗号化の道具で、作成した版の秘密の値を、デプロイの比較が復号できること
// (同じ中身なら版が増えず、違えば増え、新しい版の暗号文が新しい版の置き場所に結び付くこと)と、
// どの場合も応答とログに値が出ないことを確かめる。
func TestAPI_DeployRoundTrip(test *testing.T) {
	harness := newAPIHarness(test, stubImages{}, newCipher(test))
	status, body := harness.call(test, http.MethodPost, "/api/v1/tenants/"+testTenant+"/workloads", secretBody("api", ""))
	if status != http.StatusAccepted {
		test.Fatalf("作成は 202 のはずが %d、%s でした", status, body)
	}
	specsPath := "/api/v1/workloads/" + harness.store.workloads[0].ID().String() + "/specs"

	status, body = harness.call(test, http.MethodPost, specsPath, deployBody("visible"))
	if status != http.StatusAccepted || specVersionOf(test, body) != 1 || len(harness.store.specs) != 1 {
		test.Errorf("同じ中身(秘密の値も)なら版 1 のままのはずが %d、%s でした", status, body)
	}
	status, body = harness.call(test, http.MethodPost, specsPath, deployBody("changed"))
	if status != http.StatusAccepted || specVersionOf(test, body) != 2 || len(harness.store.specs) != 2 {
		test.Fatalf("秘密でない値が違えば版 2 のはずが %d、%s でした", status, body)
	}
	status, body = harness.call(test, http.MethodPost, specsPath, deployBody("changed"))
	if status != http.StatusAccepted || specVersionOf(test, body) != 2 || len(harness.store.specs) != 2 {
		test.Errorf("版 2 と同じ中身なら版 2 のままのはずが %d、%s でした(新しい版の暗号文を復号して比べられていません)", status, body)
	}
	status, body = harness.call(test, http.MethodPost, specsPath, strings.Replace(deployBody("changed"), canaryValue()+`","secret":true}],"files"`, "other"+`","secret":true}],"files"`, 1))
	if status != http.StatusAccepted || specVersionOf(test, body) != 3 {
		test.Errorf("秘密の値が違えば版 3 のはずが %d、%s でした", status, body)
	}
	for _, text := range []string{harness.logs.String(), body} {
		if strings.Contains(text, canaryValue()) {
			test.Errorf("秘密の値が出ています: %s", text)
		}
	}
}

// TestAPI_DeploySecretsNeverLeak は、秘密の値を含むデプロイが、入力の不正、イメージの失敗のどれになっても、応答にもログにも値が出ないことを確かめる。
func TestAPI_DeploySecretsNeverLeak(test *testing.T) {
	cases := []struct {
		name       string
		images     service.ImageResolver
		body       string
		wantStatus int
	}{
		{"入力の不正(400)", stubImages{}, strings.Replace(deployBody("v"), `"image":"nginx:1.27"`, `"image":""`, 1), http.StatusBadRequest},
		{"レジストリが使えない(502)", stubImages{err: model.ErrRegistryUnavailable}, deployBody("v"), http.StatusBadGateway},
		{"イメージが無い(400)", stubImages{err: model.ErrImageNotFound}, deployBody("v"), http.StatusBadRequest},
		{"まだ使えない項目(400)", stubImages{}, strings.Replace(deployBody("v"), `"image"`, `"health_check":{},"image"`, 1), http.StatusBadRequest},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			harness := newAPIHarness(test, stubImages{}, newCipher(test))
			if status, body := harness.call(test, http.MethodPost, "/api/v1/tenants/"+testTenant+"/workloads", secretBody("api", "")); status != http.StatusAccepted {
				test.Fatalf("作成は 202 のはずが %d、%s でした", status, body)
			}
			harness.setImages(testCase.images)
			path := "/api/v1/workloads/" + harness.store.workloads[0].ID().String() + "/specs"
			status, body := harness.call(test, http.MethodPost, path, testCase.body)
			if status != testCase.wantStatus || strings.Contains(body, canaryValue()) || strings.Contains(harness.logs.String(), canaryValue()) {
				test.Errorf("%d で値が出ないはずが %d、%s、%s でした", testCase.wantStatus, status, body, harness.logs.String())
			}
		})
	}
}
