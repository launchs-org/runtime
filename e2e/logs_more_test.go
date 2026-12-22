package e2e

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// fluentBitRestarts は、Fluent Bit の Pod の再起動の回数の合計を返す。
func fluentBitRestarts(test *testing.T) int32 {
	test.Helper()
	pods, err := env.kube.CoreV1().Pods("launchs-system").List(test.Context(), metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=fluent-bit"})
	if err != nil {
		test.Fatal(err)
	}
	var total int32
	for _, pod := range pods.Items {
		for _, status := range pod.Status.ContainerStatuses {
			total += status.RestartCount
		}
	}
	return total
}

// floodScript は、改行なしで、約 40 秒、出し続けるスクリプト(1 つの行が終わらないまま、ログが溜まり続ける)。
const floodScript = `timeout 40 sh -c 'while true; do head -c 1000000 /dev/zero | tr "\0" f; done'; sleep 3600`

// TestLogs_NoNewlineFloodDoesNotStopOthers は、改行なしで大量に出し続けるコンテナがあっても、Fluent Bit が再起動せず、
// 同じノードの別の Tenant の、番号つきの行が欠けずに入ることを確かめる(行をつなぐ作りだと、メモリが尽きて落ちた)。
func TestLogs_NoNewlineFloodDoesNotStopOthers(test *testing.T) {
	flooder := createReadyTenant(test, "e2e-logs-flood", nil)
	other := createReadyTenant(test, "e2e-logs-flood-other", nil)
	ticker := createWorkload(test, other.ID, workloadBody("ticker", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", tickScript},
	}))
	waitRunning(test, ticker.ID, 1)
	before := fluentBitRestarts(test)
	flood := createWorkload(test, flooder.ID, workloadBody("flood", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", floodScript},
	}))
	waitRunning(test, flood.ID, 1)
	db := openDatabase(test)
	// 出し続けている間を過ぎるまで待つ
	time.Sleep(50 * time.Second)
	last := highestTick(test, other.ID, ticker.ID)
	eventually(test, logsTimeout, "別の Tenant の番号つきの行が、途中を欠かさず、最後まで入ること", func() (bool, string, error) {
		rows := logsOf(test, db, ticker.ID)
		for tick := 0; tick <= last; tick++ {
			if _, found := findRow(rows, "TICK-"+strconv.Itoa(tick)); !found {
				return false, "TICK-" + strconv.Itoa(tick) + " が無い", nil
			}
		}
		return true, "", nil
	})
	if after := fluentBitRestarts(test); after != before {
		test.Errorf("Fluent Bit が再起動しました(%d 回 → %d 回)", before, after)
	}
}

// TestLogs_LargeArgsWorkloadLogs は、args が 40KiB の Workload(Pod の情報が既定の 32KB を超える)のログが入ることを確かめる。
// Pod の情報を読めないと、ログが記録も残さず捨てられていた。
func TestLogs_LargeArgsWorkloadLogs(test *testing.T) {
	test.Parallel()
	marker := randomHex(test, 6)
	tenantRow := createReadyTenant(test, "e2e-logs-bigargs", nil)
	padding := strings.Repeat("a", 40*1024)
	created := createWorkload(test, tenantRow.ID, workloadBody("bigargs", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", `echo "BIGARGS-` + marker + `"; sleep 3600`, "--", padding},
	}))
	waitRunning(test, created.ID, 1)
	waitLogRows(test, openDatabase(test), created.ID, "args が大きい Workload のログが入ること", func(rows []logRow) bool {
		_, found := findRow(rows, "BIGARGS-"+marker)
		return found
	})
}

// TestLogs_FluentBitClusterRole は、Fluent Bit の ClusterRole の rules が、dev-docs/rbac.md の表と完全に同じことを確かめる
// (許可の判定だけでは、余計な権限が足されても気づけない)。
func TestLogs_FluentBitClusterRole(test *testing.T) {
	test.Parallel()
	role, err := env.kube.RbacV1().ClusterRoles().Get(test.Context(), "launchs-fluent-bit", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	if len(role.Rules) != 1 {
		test.Fatalf("rules は 1 つのはずが %d 個でした: %+v", len(role.Rules), role.Rules)
	}
	rule := role.Rules[0]
	sorted := func(values []string) string {
		copied := append([]string(nil), values...)
		slices.Sort(copied)
		return strings.Join(copied, ",")
	}
	if sorted(rule.APIGroups) != "" || sorted(rule.Resources) != "namespaces,pods" || sorted(rule.Verbs) != "get,list,watch" ||
		len(rule.ResourceNames) != 0 || len(rule.NonResourceURLs) != 0 {
		test.Errorf("pods と namespaces の get、list、watch だけのはずが %+v でした", rule)
	}
}

// TestLogs_LoggerMetricsReachCollector は、logger のメトリクスと、リーダーかどうかの gauge が、Collector に届くことを確かめる。
func TestLogs_LoggerMetricsReachCollector(test *testing.T) {
	test.Parallel()
	eventually(test, observabilityTimeout, "logger の受け取りの数とリーダーの gauge が Collector に届くこと", func() (bool, string, error) {
		logs := containerLogs(test, env.collector)
		received := metricSentBy(logs, "logger", "launchs.logger.lines.received")
		leader := metricSentBy(logs, "logger", "launchs.leader.active")
		return received && leader, "受け取り: " + boolText(received) + "、リーダー: " + boolText(leader), nil
	})
}
