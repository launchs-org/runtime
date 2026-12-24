//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	"github.com/launchs-org/shared/model"
)

// TestManifestMigrationRepository_MarkFailed は、degraded と理由を書くことと、後から変えられた行を変えないこと、反映が終わったかを読めることを確かめる。
func TestManifestMigrationRepository_MarkFailed(test *testing.T) {
	db := fixture.OpenWithVersions(test)
	records, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil || len(records) != 1 || !records[0].Settled {
		test.Fatalf("反映の終わった Workload が1つのはずが %+v、%v でした", records, err)
	}
	read := func() (status, code string) {
		test.Helper()
		row := db.Raw("SELECT COALESCE(status, ''), COALESCE(reasons->0->>'code', '') FROM workloads").Row()
		if err := row.Scan(&status, &code); err != nil {
			test.Fatal(err)
		}
		return status, code
	}
	repo := NewManifestMigrationRepository(db)
	stale := records[0]
	stale.Generation++
	if err := repo.MarkFailed(test.Context(), stale); err != nil {
		test.Fatal(err)
	}
	if status, _ := read(); status != "" {
		test.Errorf("generation が違えば書かないはずが %q でした", status)
	}
	if err := repo.MarkFailed(test.Context(), records[0]); err != nil {
		test.Fatal(err)
	}
	if status, code := read(); status != model.WorkloadStatusDegraded || code != model.ReasonMigrationFailed {
		test.Errorf("degraded と migration_failed のはずが %q、%q でした", status, code)
	}
	fixture.ExecAll(test, db, "UPDATE workloads SET settled_generation = NULL")
	if records, err = NewWorkloadRepository(db).List(test.Context()); err != nil || records[0].Settled {
		test.Errorf("まだ反映していなければ Settled でないはずが %+v、%v でした", records, err)
	}
}
