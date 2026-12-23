//go:build dbtest

package repository

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/volume/model"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
)

// newTenantRow は、使い捨てのデータベースと、容量の上限が volumeGiB の Tenant を作る。
func newTenantRow(test *testing.T, volumeGiB int) (*gorm.DB, sharedmodel.TenantID) {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	const id = "01997a3e-0000-7000-8000-0000000000aa"
	err = db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at) VALUES (?, 'tenant', 't-aa', 1, 1, 1, ?, 1, now(), now())`, id, volumeGiB).Error
	if err != nil {
		test.Fatal(err)
	}
	return db, id
}

// buildVolume は、決めた容量の Volume を作る。
func buildVolume(test *testing.T, tenantID sharedmodel.TenantID, name string, size int) model.Volume {
	test.Helper()
	id, err := model.NewVolumeID()
	if err != nil {
		test.Fatal(err)
	}
	volume, err := model.NewVolume(id, tenantID, model.VolumeInput{Name: name, SizeGiB: &size}, 1000, time.Now())
	if err != nil {
		test.Fatal(err)
	}
	return volume
}

// TestVolumeRepository_Operations は、保存、一覧、容量の変更、削除の受け付け、name の一意を確かめる。
func TestVolumeRepository_Operations(test *testing.T) {
	db, tenantID := newTenantRow(test, 50)
	repo := NewVolumeRepository(db)
	volume := buildVolume(test, tenantID, "data", 20)
	if err := repo.Create(test.Context(), volume); err != nil {
		test.Fatal(err)
	}
	if err := repo.Create(test.Context(), buildVolume(test, tenantID, "data", 1)); !errors.Is(err, model.ErrVolumeNameTaken) {
		test.Errorf("ErrVolumeNameTaken のはずが %v でした", err)
	}
	listed, err := repo.List(test.Context(), tenantID, nil, 10)
	if err != nil || len(listed) != 1 || listed[0].Status() != model.VolumeCreating {
		test.Fatalf("1件のはずが %d 件、%v でした", len(listed), err)
	}
	cursor := listed[0].Cursor()
	if rest, err := repo.List(test.Context(), tenantID, &cursor, 10); err != nil || len(rest) != 0 {
		test.Errorf("続きは無いはずが %d 件、%v でした", len(rest), err)
	}

	id := volume.Record().ID
	resize := func(size int) error {
		_, err := repo.Update(test.Context(), id, func(volume *model.Volume, budget model.VolumeBudget) error {
			return volume.Resize(&size, budget, 1000, time.Now())
		})
		return err
	}
	if err := resize(51); !errors.Is(err, model.ErrVolumeQuotaExceeded) {
		test.Errorf("ErrVolumeQuotaExceeded のはずが %v でした", err)
	}
	if err := resize(50); err != nil {
		test.Fatal(err)
	}
	// watcher の列は、runner の更新で消えない
	if err := db.Exec("UPDATE volumes SET status = 'ready', observed_size_gib = 50 WHERE id = ?", id.String()).Error; err != nil {
		test.Fatal(err)
	}
	if _, err := repo.Update(test.Context(), id, func(volume *model.Volume, _ model.VolumeBudget) error {
		volume.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	got, err := repo.Get(test.Context(), id)
	if err != nil || got.Status() != model.VolumeDeleting || *got.Record().Status != "ready" || got.Record().SizeGiB != 50 {
		test.Errorf("削除中で watcher の列が残るはずが %+v、%v でした", got.Record(), err)
	}
	// 削除中も、消え終わるまで合計に数える
	if err := repo.Create(test.Context(), buildVolume(test, tenantID, "more", 1)); !errors.Is(err, model.ErrVolumeQuotaExceeded) {
		test.Errorf("削除中も数えるので ErrVolumeQuotaExceeded のはずが %v でした", err)
	}

	if _, err := repo.Get(test.Context(), "01997a3e-0000-7000-8000-000000000009"); !errors.Is(err, model.ErrVolumeNotFound) {
		test.Errorf("ErrVolumeNotFound のはずが %v でした", err)
	}
	if _, err := repo.Update(test.Context(), "01997a3e-0000-7000-8000-000000000009", nil); !errors.Is(err, model.ErrVolumeNotFound) {
		test.Errorf("ErrVolumeNotFound のはずが %v でした", err)
	}
	if _, err := repo.List(test.Context(), "01997a3e-0000-7000-8000-000000000009", nil, 1); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("ErrTenantNotFound のはずが %v でした", err)
	}
}

// TestVolumeRepository_QuotaConcurrent は、同時に作っても、合計の上限を超えないことを確かめる。
func TestVolumeRepository_QuotaConcurrent(test *testing.T) {
	db, tenantID := newTenantRow(test, 50)
	repo := NewVolumeRepository(db)
	var group sync.WaitGroup
	results := make(chan error, 10)
	for number := range 10 {
		volume := buildVolume(test, tenantID, fmt.Sprintf("v%d", number), 20)
		group.Go(func() { results <- repo.Create(test.Context(), volume) })
	}
	group.Wait()
	close(results)
	created := 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, model.ErrVolumeQuotaExceeded):
			test.Errorf("ErrVolumeQuotaExceeded のはずが %v でした", err)
		}
	}
	if created != 2 {
		test.Errorf("20GiB は2つまでのはずが %d 個できました", created)
	}
}
