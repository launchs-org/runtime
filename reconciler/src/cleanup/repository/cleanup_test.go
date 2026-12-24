//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"
)

// TestCleanupRepository_ExistingIDs は、削除を受け付けた行も、あるものとして返すことを確かめる。
func TestCleanupRepository_ExistingIDs(test *testing.T) {
	db := fixture.OpenWithVersions(test)
	fixture.ExecAll(test, db, "UPDATE workloads SET delete_requested_at = now()")
	ids, err := NewCleanupRepository(db).ExistingIDs(test.Context())
	if err != nil || !ids.Tenants[fixture.ReadyTenantID] || !ids.Workloads[fixture.VersionedWorkloadID] || len(ids.Volumes) != 0 || len(ids.Routes) != 0 {
		test.Errorf("Tenant と Workload があるはずが %+v、%v でした", ids, err)
	}
}
