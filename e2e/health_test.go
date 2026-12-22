package e2e

import (
	"testing"
	"time"
)

// TestHealth_Restart は、再起動で、Pod がすべて入れ替わり、版は増えず、入れ替わる前に running にならないことを確かめる。
func TestHealth_Restart(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-restart", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 2, map[string]any{"ports": httpPort()}))
	waitDeployed(test, created.ID, 1, 2)
	before := podIdentities(test, tenantRow.ID, created.ID)
	specs := specCount(test, created.ID)

	restarted := restartWorkload(test, created.ID)
	if restarted.SpecVersion != 1 || restarted.Status == "running" {
		test.Fatalf("版は増えず、受け付けた直後は running でないはずが %+v でした", restarted)
	}
	waitWorkload(test, created.ID, "全部入れ替わって running になること", workloadReadyTimeout, func(current workload) bool {
		if current.Status != "running" {
			return false
		}
		// running と言うなら、入れ替わりが終わっている。古い Pod が残っていたら、先に running と言ったことになる
		if !podsAreNot(test, tenantRow.ID, created.ID, before) {
			test.Fatalf("古い Pod が残っているのに running と言いました: %+v", current)
		}
		return current.ReadyCount == 2
	})
	if got := getWorkload(test, created.ID); got.SpecVersion != 1 || specCount(test, created.ID) != specs {
		test.Errorf("再起動で版が増えないはずが %+v、Spec %d 件でした", got, specCount(test, created.ID))
	}
	if after := activePods(test, tenantRow.ID, created.ID); len(after) != 2 {
		test.Errorf("消えている途中のものを除いて、Pod は 2 台のはずが %d 台でした", len(after))
	}
}

// TestHealth_Readiness は、readiness が通らない版が running にならず、理由が付き、時間切れで degraded になることを確かめる。
func TestHealth_Readiness(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-readiness", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 1, map[string]any{
		"ports": httpPort(), "deploy_timeout_seconds": 60,
		"health_check": map[string]any{"readiness": map[string]any{"type": "http", "port": "http", "path": "/no-such-page", "period_seconds": 2, "failure_threshold": 3}},
	}))
	waitReason(test, created.ID, "readiness_failed", 120*time.Second)
	waitDegraded(test, created.ID, "deploy_timeout", 120*time.Second)
	consistently(test, 5*time.Second, "readiness が通らないうちは running にならないこと", func() (bool, string) {
		current := getWorkload(test, created.ID)
		return current.Status != "running" && current.ReadyCount == 0, summarize(current)
	})
	// 通る確認を送ると running になる
	deploySpec(test, created.ID, map[string]any{
		"ports": httpPort(), "health_check": map[string]any{"readiness": map[string]any{"type": "http", "port": "http", "path": "/", "period_seconds": 2}},
	})
	waitDeployed(test, created.ID, 2, 1)
	if current := getWorkload(test, created.ID); len(current.Reasons) != 0 {
		test.Errorf("running に戻れば reasons は空のはずが %v でした", reasonCodes(current))
	}
}

// TestHealth_Liveness は、liveness が失敗すると、コンテナが再起動されることを確かめる。
func TestHealth_Liveness(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-health-liveness", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("web", 1, map[string]any{
		"ports":        httpPort(),
		"health_check": map[string]any{"liveness": map[string]any{"type": "http", "port": "http", "path": "/no-such-page", "period_seconds": 2, "failure_threshold": 2}},
	}))
	eventually(test, 120*time.Second, "liveness の失敗でコンテナが再起動されること", func() (bool, string, error) {
		for _, pod := range podsOf(test, tenantRow.ID, created.ID) {
			for _, status := range pod.Status.ContainerStatuses {
				if status.RestartCount > 0 {
					return true, "", nil
				}
			}
		}
		return false, "まだ再起動していません", nil
	})
}
