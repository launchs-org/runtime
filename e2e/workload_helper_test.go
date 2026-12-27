package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// e2eImage は、E2E の Workload が使う唯一のイメージ。busybox の wget と sh が入っているので、通信の確認にも使える。
// Docker Hub の取得回数の制限に当たりにくいよう、1つだけにして、名前を1か所にまとめる。
const e2eImage = "nginx:1.27-alpine"

// workloadReadyTimeout は、Workload が running になるのを待つ上限(イメージの取得を含む)。
const workloadReadyTimeout = 150 * time.Second

// workload は、API の Workload。
type workload struct {
	ID                  string   `json:"id"`
	TenantID            string   `json:"tenant_id"`
	Name                string   `json:"name"`
	Type                string   `json:"type"`
	Count               *int     `json:"count"`
	SpecVersion         int      `json:"spec_version"`
	ObservedSpecVersion *int     `json:"observed_spec_version"`
	Status              string   `json:"status"`
	Reasons             []reason `json:"reasons"`
	ReadyCount          int      `json:"ready_count"`
	InternalAddress     *string  `json:"internal_address"`
	ExitCode            *int     `json:"exit_code"`
	Output              *string  `json:"output"`
	FinishedAt          *string  `json:"finished_at"`
}

// reason は、API の Workload の理由。
type reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// spec は、API の Spec のうち、E2E が見る項目。
type spec struct {
	Version     int    `json:"version"`
	Image       string `json:"image"`
	ImageDigest string `json:"image_digest"`
}

// instance は、API の Instance。
type instance struct {
	ID          string `json:"id"`
	SpecVersion int    `json:"spec_version"`
	State       string `json:"state"`
}

// workloadBody は、Workload の作成の本文を作る。spec には、イメージと、決まった引数を足す。
func workloadBody(name string, count int, specFields map[string]any) map[string]any {
	specBody := map[string]any{"image": e2eImage}
	for key, value := range specFields {
		specBody[key] = value
	}
	return map[string]any{"name": name, "type": "long_running", "count": count, "spec": specBody}
}

// decodeWorkload は、応答の本文を Workload として読む。
func decodeWorkload(test *testing.T, response apiResponse) workload {
	test.Helper()
	var result workload
	if err := json.Unmarshal(response.body, &result); err != nil {
		test.Fatalf("Workload の形で読めません: %v(%s)", err, response.body)
	}
	return result
}

// createWorkload は Workload を作り(202)、読んだ Workload を返す。
func createWorkload(test *testing.T, tenantID string, body any) workload {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/tenants/" + tenantID + "/workloads", body: body})
	expectStatus(test, response, http.StatusAccepted)
	return decodeWorkload(test, response)
}

// getWorkload は Workload を取得する(200 でなければテストを止める)。
func getWorkload(test *testing.T, id string) workload {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id})
	expectStatus(test, response, http.StatusOK)
	return decodeWorkload(test, response)
}

// scaleWorkload は台数を変える(202)。
func scaleWorkload(test *testing.T, id string, count int) workload {
	test.Helper()
	response := send(test, request{method: http.MethodPatch, path: "/api/v1/workloads/" + id, body: map[string]any{"count": count}})
	expectStatus(test, response, http.StatusAccepted)
	return decodeWorkload(test, response)
}

// waitWorkload は、condition が true になるまで Workload を取得し続ける。
func waitWorkload(test *testing.T, id, description string, timeout time.Duration, condition func(current workload) bool) workload {
	test.Helper()
	var current workload
	eventually(test, timeout, description, func() (bool, string, error) {
		current = getWorkload(test, id)
		return condition(current), summarize(current), nil
	})
	return current
}

// waitRunning は、Workload が running で、台数がそろい、反映済みの版が今の版になるのを待つ。
func waitRunning(test *testing.T, id string, count int) workload {
	test.Helper()
	return waitWorkload(test, id, "Workload が running になること", workloadReadyTimeout, func(current workload) bool {
		return current.Status == "running" && current.ReadyCount == count &&
			current.ObservedSpecVersion != nil && *current.ObservedSpecVersion == current.SpecVersion
	})
}

// summarize は、待っている間の状態を、時間切れのときの説明にする。
func summarize(current workload) string {
	text := current.Status + " ready=" + strconv.Itoa(current.ReadyCount)
	for _, item := range current.Reasons {
		text += " " + item.Code
	}
	return text
}

// deleteWorkload は Workload の削除を受け付けさせる(202、deleting)。
func deleteWorkload(test *testing.T, id string) {
	test.Helper()
	response := send(test, request{method: http.MethodDelete, path: "/api/v1/workloads/" + id})
	expectStatus(test, response, http.StatusAccepted)
	if deleting := decodeWorkload(test, response); deleting.Status != "deleting" {
		test.Fatalf("deleting のはずが %s でした", response.body)
	}
}

// getSpec は Spec の版を取得する。
func getSpec(test *testing.T, id string, version int) spec {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id + "/specs/" + strconv.Itoa(version)})
	expectStatus(test, response, http.StatusOK)
	var result spec
	if err := json.Unmarshal(response.body, &result); err != nil {
		test.Fatal(err)
	}
	return result
}

// listInstances は Instance の一覧を取得する。
func listInstances(test *testing.T, id string) []instance {
	test.Helper()
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id + "/instances"})
	expectStatus(test, response, http.StatusOK)
	var page struct {
		Items []instance `json:"items"`
	}
	if err := json.Unmarshal(response.body, &page); err != nil {
		test.Fatal(err)
	}
	return page.Items
}

// createReadyTenant は Tenant を作り、ready になるのを待つ(テストの最後に消える)。
func createReadyTenant(test *testing.T, name string, quota map[string]any) tenant {
	test.Helper()
	body := map[string]any{"name": name}
	if quota != nil {
		body["quota"] = quota
	}
	created := createTenant(test, body)
	return waitTenantReady(test, created.ID)
}

// podsOf は、Workload の Pod を、検証用のクラスタから読む。
func podsOf(test *testing.T, tenantID, workloadID string) []corev1.Pod {
	test.Helper()
	pods, err := env.kube.CoreV1().Pods("t-"+tenantID).List(test.Context(), metav1.ListOptions{LabelSelector: "launchs.org/workload-id=" + workloadID})
	if err != nil {
		test.Fatal(err)
	}
	return pods.Items
}

// podLogs は、Pod のコンテナの標準出力を読む(exec は使わない)。
func podLogs(ctx context.Context, tenantID, podName string) (string, error) {
	stream, err := env.kube.CoreV1().Pods("t-"+tenantID).GetLogs(podName, &corev1.PodLogOptions{}).Stream(ctx)
	if err != nil {
		return "", err
	}
	defer func() {
		// 読み終えた後の片付けなので、閉じる失敗は見ない
		_ = stream.Close()
	}()
	body, err := io.ReadAll(stream)
	return string(body), err
}

// waitLogs は、Workload の Pod のログに marker が出るのを待ち、そのログを返す。
// 消えている途中の Pod(古い版の Pod が、止める指示の後も猶予の間は残る)のログは見ない。
// 見ると、入れ替わる前の古い Pod のログで、新しい版に切り替わったと誤って判断するため。
func waitLogs(test *testing.T, tenantID, workloadID, marker string, timeout time.Duration) string {
	test.Helper()
	var logs string
	eventually(test, timeout, "Pod のログに "+marker+" が出ること", func() (bool, string, error) {
		for _, pod := range podsOf(test, tenantID, workloadID) {
			if pod.DeletionTimestamp != nil {
				continue
			}
			text, err := podLogs(test.Context(), tenantID, pod.Name)
			if err != nil {
				continue // 起動の前は読めない。待つ
			}
			if strings.Contains(text, marker) {
				logs = text
				return true, "", nil
			}
		}
		return false, "ログに " + marker + " がまだありません", nil
	})
	return logs
}
