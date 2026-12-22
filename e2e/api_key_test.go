package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// callerScript は、渡された鍵と URL で、対象の台数を 2 にし、結果の番号を出し続ける sh のスクリプト。
const callerScript = `while :; do
code=$(curl -s -m 5 -o /dev/null -w '%{http_code}' -X PATCH -H "Authorization: Bearer $LAUNCHS_API_TOKEN" -H 'Content-Type: application/json' -d '{"count":2}' "$LAUNCHS_API_URL/api/v1/workloads/$TARGET")
echo "RESULT scale $code"; sleep 3; done`

// outsiderScript は、権限の無い Workload から、API に届くかを確かめる sh のスクリプト。届くはずの先(インターネット)も同じ Pod から確かめる。
const outsiderScript = `sleep 5; code=$(curl -s -m 5 -o /dev/null -w '%{http_code}' "$API/healthz"); echo "RESULT api $code"
nc -z -w 5 registry-1.docker.io 443 && echo "RESULT internet reached" || echo "RESULT internet blocked"
echo "RESULT token [${LAUNCHS_API_TOKEN:-none}]"; echo PROBE_DONE; sleep 3600`

// allow は、api_permissions の1つを作る。
func allow(action, target string) map[string]any {
	return map[string]any{"action": action, "workload": target}
}

// podEnv は、Pod の環境変数を名前で探す。無ければテストを止める。
func podEnv(test *testing.T, pod corev1.Pod, name string) corev1.EnvVar {
	test.Helper()
	for _, item := range pod.Spec.Containers[0].Env {
		if item.Name == name {
			return item
		}
	}
	test.Fatalf("Pod に %s があるはずです", name)
	return corev1.EnvVar{}
}

// keyOfVersion は、指定した版の Pod に渡された鍵を、Secret から読む(検証用のクラスタの管理者の権限で)。
func keyOfVersion(test *testing.T, tenantID, workloadID, version string) string {
	test.Helper()
	for _, pod := range activePods(test, tenantID, workloadID) {
		if pod.Labels["launchs.org/spec-version"] != version {
			continue
		}
		reference := podEnv(test, pod, "LAUNCHS_API_TOKEN").ValueFrom.SecretKeyRef
		stored, err := env.kube.CoreV1().Secrets("t-"+tenantID).Get(test.Context(), reference.Name, metav1.GetOptions{})
		if err != nil {
			test.Fatal(err)
		}
		return string(stored.Data[reference.Key])
	}
	test.Fatalf("版 %s の Pod がありません", version)
	return ""
}

// sendWithKey は、Workload の鍵で runner に送る。
func sendWithKey(test *testing.T, key, method, path string, body any) apiResponse {
	test.Helper()
	authorization := "Bearer " + key
	return send(test, request{method: method, path: path, body: body, authorization: &authorization})
}

// waitKeyRejected は、鍵が 401 になるのを待つ。
func waitKeyRejected(test *testing.T, key, path string) {
	test.Helper()
	eventually(test, time.Minute, "鍵が 401 になること", func() (bool, string, error) {
		response := sendWithKey(test, key, http.MethodGet, path, nil)
		return response.status == http.StatusUnauthorized, http.StatusText(response.status), nil
	})
}

// TestAPIKey_FromInside は、権限のある Workload の中から対象の台数を変えられることと、権限の無い Workload からは API に届かないことを確かめる。
func TestAPIKey_FromInside(test *testing.T) {
	test.Parallel()
	owner := createReadyTenant(test, "e2e-key-inside", nil)
	target := createWorkload(test, owner.ID, workloadBody("worker", 1, nil))
	caller := createWorkload(test, owner.ID, workloadBody("scaler", 1, map[string]any{
		"command": []string{"sh", "-c", callerScript}, "env": []map[string]any{{"name": "TARGET", "value": target.ID}},
		"api_permissions": []map[string]any{allow("workload.scale", "worker")},
	}))
	waitRunning(test, caller.ID, 1)
	waitLogs(test, owner.ID, caller.ID, "RESULT scale 202", 2*time.Minute)
	waitRunning(test, target.ID, 2)

	url := podEnv(test, activePods(test, owner.ID, caller.ID)[0], "LAUNCHS_API_URL").Value
	outsider := createWorkload(test, owner.ID, workloadBody("outsider", 1, map[string]any{
		"command": []string{"sh", "-c", outsiderScript}, "env": []map[string]any{{"name": "API", "value": url}},
	}))
	logs := waitLogs(test, owner.ID, outsider.ID, "PROBE_DONE", 2*time.Minute)
	for _, want := range []string{"RESULT api 000", "RESULT internet reached", "RESULT token [none]"} {
		if !strings.Contains(logs, want) {
			test.Errorf("%q のはずですが、ログは次のとおりです:\n%s", want, logs)
		}
	}
}

// TestAPIKey_Permissions は、権限に無い操作、他の Workload、他の Tenant が 403 になることと、回数の制限を確かめる。
func TestAPIKey_Permissions(test *testing.T) {
	test.Parallel()
	owner, stranger := createReadyTenant(test, "e2e-key-perm", nil), createReadyTenant(test, "e2e-key-other", nil)
	target := createWorkload(test, owner.ID, workloadBody("worker", 0, nil))
	hidden := createWorkload(test, owner.ID, workloadBody("hidden", 0, nil))
	foreign := createWorkload(test, stranger.ID, workloadBody("worker", 0, nil))
	caller := createWorkload(test, owner.ID, workloadBody("caller", 1, map[string]any{"api_permissions": []map[string]any{allow("workload.read", "worker")}}))
	waitRunning(test, caller.ID, 1)
	key := keyOfVersion(test, owner.ID, caller.ID, "1")

	workloads := "/api/v1/workloads/"
	expectStatus(test, sendWithKey(test, key, http.MethodGet, workloads+target.ID, nil), http.StatusOK)
	list := sendWithKey(test, key, http.MethodGet, "/api/v1/tenants/"+owner.ID+"/workloads", nil)
	expectStatus(test, list, http.StatusOK)
	var page struct {
		Items []workload `json:"items"`
	}
	if err := json.Unmarshal(list.body, &page); err != nil || len(page.Items) != 1 || page.Items[0].ID != target.ID {
		test.Errorf("読める worker だけが返るはずが %s でした", list.body)
	}
	for _, denied := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, workloads + target.ID, map[string]any{"count": 1}},
		{http.MethodPost, workloads + target.ID + "/specs", specBodyOf(nil)},
		{http.MethodDelete, workloads + target.ID, nil},
		{http.MethodGet, workloads + hidden.ID, nil},
		{http.MethodGet, workloads + foreign.ID, nil},
		{http.MethodGet, "/api/v1/tenants/" + stranger.ID + "/workloads", nil},
		{http.MethodPost, "/api/v1/tenants/" + owner.ID + "/workloads", workloadBody("made", 1, nil)},
	} {
		// 回数の制限(1 秒に 5 回)に当たらないよう、間を空ける
		time.Sleep(250 * time.Millisecond)
		expectError(test, sendWithKey(test, key, denied.method, denied.path, denied.body), http.StatusForbidden, "forbidden")
	}

	limited := false
	for range 40 {
		response := sendWithKey(test, key, http.MethodGet, workloads+target.ID, nil)
		if response.status == http.StatusTooManyRequests {
			expectError(test, response, http.StatusTooManyRequests, "rate_limited")
			if response.header.Get("Retry-After") == "" {
				test.Error("429 には Retry-After が付くはずです")
			}
			limited = true
			break
		}
	}
	if !limited {
		test.Error("続けて 40 回呼ぶと 429 になるはずです")
	}
	for range 40 {
		getWorkload(test, target.ID) // PaaS の鍵は制限しない(200 でなければ止まる)
	}
}

// TestAPIKey_Rotation は、入れ替わった古い版の鍵と、削除した Workload の鍵が使えなくなり、巻き戻すと新しい鍵になることを確かめる。
func TestAPIKey_Rotation(test *testing.T) {
	test.Parallel()
	owner := createReadyTenant(test, "e2e-key-rotate", nil)
	fields := func(label string) map[string]any {
		return map[string]any{"env": []map[string]any{{"name": "LABEL", "value": label}}, "api_permissions": []map[string]any{allow("workload.read", "*")}}
	}
	caller := createWorkload(test, owner.ID, workloadBody("caller", 1, fields("one")))
	path := "/api/v1/workloads/" + caller.ID
	waitRunning(test, caller.ID, 1)
	first := keyOfVersion(test, owner.ID, caller.ID, "1")
	expectStatus(test, sendWithKey(test, first, http.MethodGet, path, nil), http.StatusOK)

	deploySpec(test, caller.ID, fields("two"))
	waitDeployed(test, caller.ID, 2, 1)
	second := keyOfVersion(test, owner.ID, caller.ID, "2")
	expectStatus(test, sendWithKey(test, second, http.MethodGet, path, nil), http.StatusOK)
	waitKeyRejected(test, first, path)

	rollbackTo(test, caller.ID, 1)
	waitDeployed(test, caller.ID, 1, 1)
	third := keyOfVersion(test, owner.ID, caller.ID, "1")
	if third == first {
		test.Error("巻き戻したら、新しい鍵になるはずです")
	}
	expectStatus(test, sendWithKey(test, third, http.MethodGet, path, nil), http.StatusOK)
	waitKeyRejected(test, second, path)
	expectStatus(test, sendWithKey(test, first, http.MethodGet, path, nil), http.StatusUnauthorized)

	deleteWorkload(test, caller.ID)
	expectStatus(test, sendWithKey(test, third, http.MethodGet, path, nil), http.StatusUnauthorized)
}
