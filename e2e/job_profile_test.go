package e2e

import (
	"testing"
)

// userNamespaceScript は、user namespace を作れれば 0 で終わる。rootless のビルドが最初に必要とすること。
const userNamespaceScript = "unshare -U -r true"

// TestJob_RootlessBuildProfile は、rootless_build を指定した job だけが user namespace を作れることを確かめる。
// Tenant の namespace は baseline のままなので、この job の Pod が作れること自体が、baseline を通る確認になる。
func TestJob_RootlessBuildProfile(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-job-profile", map[string]any{"workloads": 2})

	relaxed := createJob(test, tenantRow.ID, "relaxed", userNamespaceScript, map[string]any{"profile": "rootless_build", "retries": 0})
	plain := createJob(test, tenantRow.ID, "plain", userNamespaceScript, map[string]any{"retries": 0})

	waitJob(test, relaxed.ID, "succeeded")
	waitJob(test, plain.ID, "failed")
}
