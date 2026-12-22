package e2e

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// specBodyOf は、デプロイの本文(Spec そのもの)を作る。イメージは決まったものを使い、fields を足す。
func specBodyOf(fields map[string]any) map[string]any {
	body := map[string]any{"image": e2eImage}
	for key, value := range fields {
		body[key] = value
	}
	return body
}

// deploySpec は、新しい Spec を送り(202)、読んだ Workload を返す。
func deploySpec(test *testing.T, id string, fields map[string]any) workload {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + id + "/specs", body: specBodyOf(fields)})
	expectStatus(test, response, http.StatusAccepted)
	return decodeWorkload(test, response)
}

// rollbackTo は、指定した版に巻き戻し(202)、読んだ Workload を返す。
func rollbackTo(test *testing.T, id string, version int) workload {
	test.Helper()
	response := send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + id + "/rollback", body: map[string]any{"version": version}})
	expectStatus(test, response, http.StatusAccepted)
	return decodeWorkload(test, response)
}

// waitDeployed は、Workload が running で、今の版が version で、反映済みの版も version になるのを待つ。
// 待つ間、running なのに反映済みの版が追いついていない状態(版の切り替えの途中で running と言うこと)を見たら、失敗にする。
func waitDeployed(test *testing.T, id string, version, count int) workload {
	test.Helper()
	return waitWorkload(test, id, "版 "+strconv.Itoa(version)+" で running になること", workloadReadyTimeout, func(current workload) bool {
		caughtUp := current.ObservedSpecVersion != nil && *current.ObservedSpecVersion == version
		if current.Status == "running" && current.SpecVersion == version && !caughtUp {
			test.Fatalf("反映済みの版が追いつく前に running と言いました: %+v", current)
		}
		return current.Status == "running" && current.SpecVersion == version && current.ReadyCount == count && caughtUp
	})
}

// podIdentities は、Workload の Pod の、UID と作られた時刻の組を、並べて返す。Pod が入れ替わったかを見分けるため。
func podIdentities(test *testing.T, tenantID, workloadID string) []string {
	test.Helper()
	var identities []string
	for _, pod := range podsOf(test, tenantID, workloadID) {
		identities = append(identities, string(pod.UID)+"@"+pod.CreationTimestamp.UTC().Format(time.RFC3339Nano))
	}
	sort.Strings(identities)
	return identities
}

// sameStrings は、2つの並べた文字列が同じかを返す。
func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// workloadGeneration は、DB の workloads の generation と updated_at を読む。同じ中身の送り直しが、何も書かないことを確かめるため。
func workloadGeneration(test *testing.T, id string) (int64, time.Time) {
	test.Helper()
	db, err := sql.Open("pgx", env.databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	defer func() {
		// 確かめた後の片付けなので、閉じる失敗は見ない
		_ = db.Close()
	}()
	var generation int64
	var updatedAt time.Time
	if err := db.QueryRowContext(test.Context(), `SELECT generation, updated_at FROM workloads WHERE id = $1`, id).Scan(&generation, &updatedAt); err != nil {
		test.Fatal(err)
	}
	return generation, updatedAt
}

// specCount は、Spec の版の数を、Spec の一覧の API から数える。
func specCount(test *testing.T, id string) int {
	test.Helper()
	count := 0
	cursor := ""
	for {
		response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + id + "/specs?limit=20" + cursor})
		expectStatus(test, response, http.StatusOK)
		var page struct {
			Items      []map[string]any `json:"items"`
			NextCursor *string          `json:"next_cursor"`
		}
		if err := json.Unmarshal(response.body, &page); err != nil {
			test.Fatal(err)
		}
		count += len(page.Items)
		if page.NextCursor == nil {
			return count
		}
		cursor = "&cursor=" + *page.NextCursor
	}
}

// servicePorts は、Service の、ポートの番号と protocol を、並べた文字列で返す(例: 80/TCP)。Service が無ければ nil と false。
func servicePorts(test *testing.T, namespace, name string) ([]string, bool) {
	test.Helper()
	service, err := env.kube.CoreV1().Services(namespace).Get(test.Context(), name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, false
	}
	if err != nil {
		test.Fatal(err)
	}
	var ports []string
	for _, port := range service.Spec.Ports {
		ports = append(ports, strconv.Itoa(int(port.Port))+"/"+string(port.Protocol))
	}
	sort.Strings(ports)
	return ports, true
}

// waitServicePorts は、Service のポートが want(番号/protocol の一覧)になるのを待つ。want が nil なら、Service が消えるのを待つ。
func waitServicePorts(test *testing.T, namespace, name string, want []string) {
	test.Helper()
	sort.Strings(want)
	eventually(test, 90*time.Second, "Service のポートが変わること", func() (bool, string, error) {
		ports, found := servicePorts(test, namespace, name)
		if want == nil {
			return !found, "Service がまだあります", nil
		}
		return found && sameStrings(ports, want), "今のポート: " + joinPorts(ports, found), nil
	})
}

// joinPorts は、説明のために、ポートの一覧を1つの文字列にする。
func joinPorts(ports []string, found bool) string {
	if !found {
		return "Service なし"
	}
	text := ""
	for _, port := range ports {
		text += port + " "
	}
	return text
}

// podsAreNot は、Workload の Pod が、before のどれとも違う(全部入れ替わった)ことを返す。
func podsAreNot(test *testing.T, tenantID, workloadID string, before []string) bool {
	test.Helper()
	old := map[string]bool{}
	for _, identity := range before {
		old[identity] = true
	}
	for _, pod := range activePods(test, tenantID, workloadID) {
		if old[string(pod.UID)+"@"+pod.CreationTimestamp.UTC().Format(time.RFC3339Nano)] {
			return false
		}
	}
	return true
}

// podSpecVersions は、動いている Pod のラベルの版を返す。
func podSpecVersions(test *testing.T, tenantID, workloadID string) []string {
	test.Helper()
	var versions []string
	for _, pod := range activePods(test, tenantID, workloadID) {
		versions = append(versions, pod.Labels["launchs.org/spec-version"])
	}
	return versions
}

// activePods は、Workload の Pod のうち、終わっておらず、消えている途中でもないものを返す。
// 古い版の Pod は、止める指示の後も、猶予の間は Running のまま残るので、入れ替わったかを見るときは、消えている途中のものを除く。
func activePods(test *testing.T, tenantID, workloadID string) []corev1.Pod {
	test.Helper()
	var active []corev1.Pod
	for _, pod := range livePods(test, tenantID, workloadID) {
		if pod.DeletionTimestamp == nil {
			active = append(active, pod)
		}
	}
	return active
}

// waitRecentLogs は、Workload の消えていない Pod のログに、直近の 10 秒以内に marker が出るのを待つ。
// 前に出た行ではなく、今も届いていることを確かめるため(通信が続いているかの確認に使う)。
func waitRecentLogs(test *testing.T, tenantID, workloadID, marker string, timeout time.Duration) {
	test.Helper()
	eventually(test, timeout, "Pod のログに直近で "+marker+" が出ること", func() (bool, string, error) {
		since := int64(10)
		for _, pod := range activePods(test, tenantID, workloadID) {
			stream, err := env.kube.CoreV1().Pods("t-"+tenantID).GetLogs(pod.Name, &corev1.PodLogOptions{SinceSeconds: &since}).Stream(test.Context())
			if err != nil {
				continue // 起動の前は読めない。待つ
			}
			text, readErr := io.ReadAll(stream)
			_ = stream.Close() // 読み終えた後の片付けなので、閉じる失敗は見ない
			if readErr == nil && strings.Contains(string(text), marker) {
				return true, "", nil
			}
		}
		return false, "直近のログに " + marker + " がまだありません", nil
	})
}

// waitPodOfVersion は、Workload に、指定した版のラベルの Pod(消えていないもの)ができるのを待つ。
// 起動に失敗する版でも、Pod は作られるので、「その版の反映が Kubernetes に届いた」ことの確認に使う。
func waitPodOfVersion(test *testing.T, tenantID, workloadID, version string) {
	test.Helper()
	eventually(test, 90*time.Second, "版 "+version+" の Pod ができること", func() (bool, string, error) {
		for _, pod := range activePods(test, tenantID, workloadID) {
			if pod.Labels["launchs.org/spec-version"] == version {
				return true, "", nil
			}
		}
		return false, "今の Pod の版: " + strings.Join(podSpecVersions(test, tenantID, workloadID), ","), nil
	})
}
