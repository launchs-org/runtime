package e2e

import (
	"net/http"
	"testing"
	"time"
)

// TestHealth_CrashLoopKeepsOldVersion は、すぐ落ちる中身で crash_loop が付き、時間切れで degraded になり、
// 古い版の Pod が動き続けることと、正しい中身を送ると running に戻ることを確かめる。
func TestHealth_CrashLoopKeepsOldVersion(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-crash", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("server", 1, portServerFields(80, "p80", map[string]any{"deploy_timeout_seconds": 60})))
	waitDeployed(test, created.ID, 1, 1)
	probe := createWorkload(test, tenantRow.ID, workloadBody("probe", 1, map[string]any{"command": []string{"sh"}, "args": []string{"-c", portProbeScript}}))
	waitDeployed(test, probe.ID, 1, 1)
	waitRecentLogs(test, tenantRow.ID, probe.ID, "R80 p80", 60*time.Second)
	oldPods := podIdentities(test, tenantRow.ID, created.ID)

	// すぐに終わらせる。数秒動いて落ちる中身は、負荷で kubelet が遅れると、準備できて 10 秒たったと見えることがあり、確かめが不安定になる
	deploySpec(test, created.ID, portServerFields(80, "p80-new", map[string]any{
		"deploy_timeout_seconds": 60, "command": []string{"sh"}, "args": []string{"-c", "echo UP; exit 1"},
	}))
	waitReason(test, created.ID, "crash_loop", 90*time.Second)
	degraded := waitDegraded(test, created.ID, "deploy_timeout", 120*time.Second)
	if codes := reasonCodes(degraded); len(codes) != 2 || codes[0] != "crash_loop" || codes[1] != "deploy_timeout" {
		test.Errorf("大事な順に crash_loop、deploy_timeout のはずが %v でした", codes)
	}
	consistently(test, 8*time.Second, "古い版の Pod が動き続けること", func() (bool, string) {
		current := podIdentities(test, tenantRow.ID, created.ID)
		return containsString(current, oldPods[0]), "今の Pod: " + joinPorts(current, true)
	})
	// 同じ Tenant から、古い番号で、古い版に届き続ける
	waitRecentLogs(test, tenantRow.ID, probe.ID, "R80 p80", 30*time.Second)

	// 正しい中身を送ると running に戻り、理由は消える
	deploySpec(test, created.ID, portServerFields(80, "p80-fixed", nil))
	waitDeployed(test, created.ID, 3, 1)
	if current := getWorkload(test, created.ID); len(current.Reasons) != 0 {
		test.Errorf("running に戻れば reasons は空のはずが %v でした", reasonCodes(current))
	}
}

// TestHealth_OutOfMemory は、メモリを使い切る中身が、時間切れを待たずに degraded(oom_killed)になることを確かめる。
func TestHealth_OutOfMemory(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-oom", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 1, map[string]any{"ports": httpPort()}))
	waitDeployed(test, created.ID, 1, 1)

	started := time.Now()
	deploySpec(test, created.ID, map[string]any{
		"deploy_timeout_seconds": 600, "command": []string{"tail"}, "args": []string{"/dev/zero"},
		"resources": map[string]any{"memory_mib": 16},
	})
	// コンテナの最初のプロセスそのもの(tail)がメモリを使い切る。sh を通すと、kill されるのが子になる。
	// 検証用の k3s の runtime が Error(137)と報告する環境では、このテストは失敗になる(飛ばさない)
	var degraded workload
	eventually(test, 150*time.Second, "degraded で reasons に oom_killed が入ること", func() (bool, string, error) {
		degraded = getWorkload(test, created.ID)
		if degraded.Status == "degraded" && hasReason(degraded, "oom_killed") {
			return true, "", nil
		}
		if killedWithoutOOMReport(test, tenantRow.ID, created.ID) {
			test.Fatalf("メモリ不足で kill されたのに、runtime が OOMKilled と報告しません(Error / 137)。飛ばさずに失敗にします: %s", describePods(test, tenantRow.ID, created.ID))
		}
		return false, summarize(degraded) + " | " + describePods(test, tenantRow.ID, created.ID), nil
	})
	if elapsed := time.Since(started); elapsed >= 300*time.Second {
		test.Errorf("時間切れ(600 秒)を待たずに degraded になるはずが %s かかりました", elapsed)
	}
	if current := getWorkload(test, created.ID); hasReason(current, "deploy_timeout") {
		test.Errorf("時間切れの理由は付かないはずが %v でした", reasonCodes(current))
	}
}

// killedWithoutOOMReport は、新しい版のコンテナが 137 で kill され、3 回以上再起動しても、理由が OOMKilled と報告されないかを返す。
func killedWithoutOOMReport(test *testing.T, tenantID, workloadID string) bool {
	test.Helper()
	for _, pod := range podsOf(test, tenantID, workloadID) {
		for _, status := range pod.Status.ContainerStatuses {
			last := status.LastTerminationState.Terminated
			if last != nil && last.ExitCode == 137 && last.Reason != "OOMKilled" && status.RestartCount >= 3 {
				return true
			}
		}
	}
	return false
}

// TestHealth_ImagePullFailure は、取れないイメージに image_pull_failed が付き、時間切れで degraded になることを確かめる。
func TestHealth_ImagePullFailure(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-pull", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 1, map[string]any{"ports": httpPort()}))
	waitDeployed(test, created.ID, 1, 1)

	missing := "docker.io/library/nginx@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	response := send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + created.ID + "/specs", body: map[string]any{"image": missing, "deploy_timeout_seconds": 60}})
	expectStatus(test, response, http.StatusAccepted)
	pending := waitReason(test, created.ID, "image_pull_failed", 90*time.Second)
	if pending.Status == "degraded" && !hasReason(pending, "deploy_timeout") {
		test.Errorf("取得の失敗だけでは、時間切れの前に degraded にしないはずが %+v でした", pending)
	}
	waitDegraded(test, created.ID, "deploy_timeout", 120*time.Second)
}

// TestHealth_QuotaExceeded は、Tenant の上限を超える台数にすると degraded(quota_exceeded)になり、戻すと running に戻ることを確かめる。
func TestHealth_QuotaExceeded(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-quota", map[string]any{"cpu_millis": 500})
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 2, map[string]any{"ports": httpPort(), "deploy_timeout_seconds": 60}))
	waitDeployed(test, created.ID, 1, 2)

	scaleWorkload(test, created.ID, 3)
	waitReason(test, created.ID, "quota_exceeded", 90*time.Second)
	waitDegraded(test, created.ID, "quota_exceeded", 120*time.Second)

	scaleWorkload(test, created.ID, 2)
	waitWorkload(test, created.ID, "台数を戻すと running に戻ること", workloadReadyTimeout, func(current workload) bool {
		return current.Status == "running" && current.ReadyCount == 2 && len(current.Reasons) == 0
	})
}
