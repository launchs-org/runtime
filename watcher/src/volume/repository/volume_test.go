//go:build dbtest

package repository

import (
	"testing"

	"github.com/launchs-org/watcher/base/fixture"

	"github.com/launchs-org/watcher/volume/model"
)

// TestVolumeRepository_Operations は、状態の書き込みと、削除を受け付けた行だけを消すことを確かめる。
func TestVolumeRepository_Operations(test *testing.T) {
	db := fixture.OpenWithTenant(test, false)
	const id = "0190a1b2-0000-7000-8000-0000000000cc"
	err := db.Exec(`INSERT INTO volumes (id, tenant_id, name, size_gib, shared, created_at, updated_at)
		VALUES (?, ?, 'data', 3, false, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, id, fixture.TenantID.String()).Error
	if err != nil {
		test.Fatal(err)
	}
	repo := NewVolumeRepository(db)
	reason := "増やせません"
	if err := repo.UpdateState(test.Context(), id, model.VolumeState{Status: model.VolumeResizing, Reason: &reason, ObservedSizeGiB: 2}); err != nil {
		test.Fatal(err)
	}
	volumes, err := repo.List(test.Context())
	if err != nil || len(volumes) != 1 || *volumes[0].Status != model.VolumeResizing || *volumes[0].Reason != reason || *volumes[0].ObservedSizeGiB != 2 {
		test.Fatalf("書いた状態が読めるはずが %+v、%v でした", volumes, err)
	}
	for _, step := range []struct {
		request bool
		want    int
	}{{false, 1}, {true, 0}} {
		if step.request {
			if err := db.Exec("UPDATE volumes SET delete_requested_at = now()").Error; err != nil {
				test.Fatal(err)
			}
		}
		if err := repo.Delete(test.Context(), id); err != nil {
			test.Fatal(err)
		}
		if volumes, err = repo.List(test.Context()); err != nil || len(volumes) != step.want {
			test.Errorf("%d 件のはずが %d 件、%v でした", step.want, len(volumes), err)
		}
	}
}
