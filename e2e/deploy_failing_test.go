package e2e

import (
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestDeploy_FailingVersionKeepsOldPort は、起動に失敗する版をデプロイしても、ポートの name、番号、protocol、有無のどれを変えても、
// 古い版の Pod が動き続け、同じ Tenant から古い番号で届き続けることを確かめる。
// 失敗のさせ方は2つ。存在しないコマンド(コンテナが一瞬も動かない)と、起動してすぐ落ちる版(readiness を通る前に落ちる。
// minReadySeconds で、準備できたとみなされない)。最後に、動く版を送ると、新しい番号だけになる。
func TestDeploy_FailingVersionKeepsOldPort(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-deploy-failing", nil)
	namespace := "t-" + tenantRow.ID
	server := createWorkload(test, tenantRow.ID, workloadBody("server", 1, portServerFields(80, "p80", nil)))
	waitDeployed(test, server.ID, 1, 1)
	probe := createWorkload(test, tenantRow.ID, workloadBody("probe", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", portProbeScript},
	}))
	waitDeployed(test, probe.ID, 1, 1)
	waitRecentLogs(test, tenantRow.ID, probe.ID, "R80 p80", 60*time.Second)
	oldPods := podIdentities(test, tenantRow.ID, server.ID)

	neverRuns := map[string]any{"command": []string{"/no/such/binary"}}
	crashesSoon := map[string]any{"command": []string{"sh"}, "args": []string{"-c", "echo UP; sleep 3; exit 1"}}
	cases := []struct {
		name      string
		fields    func() map[string]any
		wantPorts []string // 失敗している間の、Service のポート
	}{
		{"ポートの name だけを変え、コンテナが一瞬も動かない", func() map[string]any {
			return withPorts(portServerFields(80, "x", neverRuns), []map[string]any{{"name": "renamed", "port": 80, "protocol": "http"}})
		}, []string{"80/TCP"}},
		{"ポートの番号を変え、コンテナが一瞬も動かない", func() map[string]any { return portServerFields(81, "x", neverRuns) }, []string{"80/TCP", "81/TCP"}},
		{"ポートの protocol を変え、コンテナが一瞬も動かない", func() map[string]any {
			return withPorts(portServerFields(80, "x", neverRuns), []map[string]any{{"name": "http", "port": 80, "protocol": "udp"}})
		}, []string{"80/TCP", "80/UDP"}},
		{"ポートを無くし、コンテナが一瞬も動かない", func() map[string]any { return map[string]any{"command": []string{"/no/such/binary"}} }, []string{"80/TCP"}},
		{"番号を変え、起動して 3 秒で落ちる(準備できたとみなされる前に落ちる)", func() map[string]any { return portServerFields(81, "x", crashesSoon) }, []string{"80/TCP", "81/TCP"}},
	}
	version := 1
	for _, testCase := range cases {
		version++
		failedVersion := version
		test.Run(testCase.name, func(test *testing.T) {
			// 前の失敗の後に、戻さずに続ける。失敗が続いても、最後に終わった版 1 のポートは、注釈から消えない
			deploySpec(test, server.ID, testCase.fields())
			waitPodOfVersion(test, tenantRow.ID, server.ID, strconv.Itoa(failedVersion))
			waitServicePorts(test, namespace, "server", append([]string(nil), testCase.wantPorts...))
			// 失敗している間、古い Pod が止められず、古い番号で届き続ける
			consistently(test, 12*time.Second, "古い Pod が動き続けること", func() (bool, string) {
				for _, identity := range oldPods {
					if !containsString(podIdentities(test, tenantRow.ID, server.ID), identity) {
						return false, "古い Pod が無くなりました: " + strings.Join(podIdentities(test, tenantRow.ID, server.ID), ",")
					}
				}
				for _, pod := range activePods(test, tenantRow.ID, server.ID) {
					if pod.Labels["launchs.org/spec-version"] == "1" && pod.DeletionTimestamp != nil {
						return false, "古い Pod を止めています"
					}
				}
				return true, ""
			})
			waitRecentLogs(test, tenantRow.ID, probe.ID, "R80 p80", 30*time.Second)
			if current := getWorkload(test, server.ID); current.Status == "running" && current.SpecVersion == failedVersion {
				test.Errorf("失敗する版が running になりました: %+v", current)
			}
		})
	}

	// 失敗している最中に Service が消されても、版 1 のポートで戻る(今の Service からは読まず、Deployment の注釈から作るため)
	if err := env.kube.CoreV1().Services(namespace).Delete(test.Context(), "server", metav1.DeleteOptions{}); err != nil {
		test.Fatalf("Service の削除: %v", err)
	}
	waitServicePorts(test, namespace, "server", []string{"80/TCP", "81/TCP"})
	waitRecentLogs(test, tenantRow.ID, probe.ID, "R80 p80", 60*time.Second)

	// 動く版を送ると、新しい番号で届き、古い番号と古い Pod は片付く
	deploySpec(test, server.ID, portServerFields(81, "p81-final", nil))
	waitDeployed(test, server.ID, version+1, 1)
	waitServicePorts(test, namespace, "server", []string{"81/TCP"})
	waitRecentLogs(test, tenantRow.ID, probe.ID, "R81 p81-final", 60*time.Second)
}

// withPorts は、Spec の項目の ports を差し替えて返す。
func withPorts(fields map[string]any, ports []map[string]any) map[string]any {
	fields["ports"] = ports
	return fields
}

// containsString は、一覧に値があるかを返す。
func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
