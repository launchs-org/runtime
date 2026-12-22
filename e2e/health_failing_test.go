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
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 1, map[string]any{"ports": httpPort(), "deploy_timeout_seconds": 60}))
	waitDeployed(test, created.ID, 1, 1)
	oldPods := podIdentities(test, tenantRow.ID, created.ID)

	deploySpec(test, created.ID, map[string]any{
		"deploy_timeout_seconds": 60, "command": []string{"sh"}, "args": []string{"-c", "echo UP; sleep 3; exit 1"},
	})
	waitReason(test, created.ID, "crash_loop", 90*time.Second)
	degraded := waitDegraded(test, created.ID, "deploy_timeout", 120*time.Second)
	if codes := reasonCodes(degraded); len(codes) != 2 || codes[0] != "crash_loop" || codes[1] != "deploy_timeout" {
		test.Errorf("大事な順に crash_loop、deploy_timeout のはずが %v でした", codes)
	}
	consistently(test, 8*time.Second, "古い版の Pod が動き続けること", func() (bool, string) {
		current := podIdentities(test, tenantRow.ID, created.ID)
		return containsString(current, oldPods[0]), "今の Pod: " + joinPorts(current, true)
	})

	// 正しい中身を送ると running に戻り、理由は消える
	deploySpec(test, created.ID, map[string]any{"ports": httpPort(), "files": []map[string]any{{"path": "/tmp/fixed", "content": "ok"}}})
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
	waitDegraded(test, created.ID, "oom_killed", 120*time.Second)
	if elapsed := time.Since(started); elapsed >= 300*time.Second {
		test.Errorf("時間切れ(600 秒)を待たずに degraded になるはずが %s かかりました", elapsed)
	}
	if current := getWorkload(test, created.ID); hasReason(current, "deploy_timeout") {
		test.Errorf("時間切れの理由は付かないはずが %v でした", reasonCodes(current))
	}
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
