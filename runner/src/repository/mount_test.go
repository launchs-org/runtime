//go:build dbtest

package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// buildMounting は、data をマウントする Workload と Spec を作る。
func (fixture *workloadFixture) buildMounting(test *testing.T, tenantID sharedmodel.TenantID, name, kind string, count *int) (model.Workload, model.SpecRecord) {
	test.Helper()
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: name, Type: kind, Count: count, Spec: model.SpecInput{
		Image: "nginx:1.27", Mounts: []model.MountInput{{Volume: "data", Path: "/data"}},
	}}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	id, err := model.NewWorkloadID()
	if err != nil {
		test.Fatal(err)
	}
	spec, err := request.Spec().Publish(1, model.ImageDigest("docker.io/library/nginx@sha256:aaa"), time.Now()).Record(id, fixture.cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	return model.NewWorkload(id, tenantID, request, time.Now()), spec
}

// deleteVolume は、Volume の削除を受け付ける。
func deleteVolume(test *testing.T, repo *VolumeRepository, id sharedmodel.VolumeID) error {
	test.Helper()
	_, err := repo.Update(test.Context(), id, func(volume *model.Volume, _ model.VolumeBudget) error {
		return volume.RequestDelete(time.Now())
	})
	return err
}

// TestWorkloadRepository_Mounts は、保存と読み出し、専有の決まり、使っている間の削除、終わった job を数えないことを確かめる。
func TestWorkloadRepository_Mounts(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	volumes := NewVolumeRepository(fixture.db)
	one, two := 1, 2

	job, spec := fixture.buildMounting(test, tenant.ID(), "seed", "job", nil)
	if err := fixture.repo.Create(test.Context(), job, spec); !errors.Is(err, model.ErrMountVolumeMissing) {
		test.Fatalf("Volume が無ければ ErrMountVolumeMissing のはずが %v でした", err)
	}
	data := buildVolume(test, tenant.ID(), "data", 1)
	if err := volumes.Create(test.Context(), data); err != nil {
		test.Fatal(err)
	}
	if err := fixture.repo.Create(test.Context(), job, spec); err != nil {
		test.Fatal(err)
	}
	stored, err := fixture.repo.GetSpec(test.Context(), job.ID(), 1)
	if err != nil || len(stored.Mounts()) != 1 || stored.Mounts()[0].Volume() != "data" {
		test.Fatalf("mounts が読めるはずが %v でした", err)
	}
	got, err := volumes.Get(test.Context(), data.Record().ID)
	if err != nil || len(got.Record().MountedBy) != 1 || got.Record().MountedBy[0] != job.ID().String() {
		test.Fatalf("job が使っているはずが %+v、%v でした", got.Record().MountedBy, err)
	}
	if err := deleteVolume(test, volumes, data.Record().ID); !errors.Is(err, model.ErrVolumeInUse) {
		test.Errorf("使っている間は ErrVolumeInUse のはずが %v でした", err)
	}
	web, webSpec := fixture.buildMounting(test, tenant.ID(), "web", "long_running", &one)
	if err := fixture.repo.Create(test.Context(), web, webSpec); !errors.Is(err, model.ErrVolumeInUse) {
		test.Errorf("2つ目は ErrVolumeInUse のはずが %v でした", err)
	}

	// 終わった job は数えない
	if err := fixture.db.Exec("UPDATE workloads SET finished_at = now() WHERE id = ?", job.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	big, bigSpec := fixture.buildMounting(test, tenant.ID(), "big", "long_running", &two)
	if err := fixture.repo.Create(test.Context(), big, bigSpec); !errors.Is(err, model.ErrDedicatedVolumeCount) {
		test.Errorf("2 台は ErrDedicatedVolumeCount のはずが %v でした", err)
	}
	if err := fixture.repo.Create(test.Context(), web, webSpec); err != nil {
		test.Fatal(err)
	}
	_, err = fixture.repo.Update(test.Context(), web.ID(), func(workload *model.Workload) error {
		return workload.Scale(model.Count(2), time.Now())
	})
	if !errors.Is(err, model.ErrDedicatedVolumeCount) {
		test.Errorf("台数を増やすのは ErrDedicatedVolumeCount のはずが %v でした", err)
	}
}

// TestWorkloadRepository_RollbackToDeletedVolume は、消した Volume を使う版に戻せず、同じ name で作り直すと戻せることを確かめる。
func TestWorkloadRepository_RollbackToDeletedVolume(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	volumes := NewVolumeRepository(fixture.db)
	data := buildVolume(test, tenant.ID(), "data", 1)
	if err := volumes.Create(test.Context(), data); err != nil {
		test.Fatal(err)
	}
	one := 1
	web, spec := fixture.buildMounting(test, tenant.ID(), "web", "long_running", &one)
	if err := fixture.repo.Create(test.Context(), web, spec); err != nil {
		test.Fatal(err)
	}
	// mounts の無い v2 に切り替えてから、Volume を消す
	if _, err := fixture.repo.Deploy(test.Context(), web.ID(), nil, fixture.deployPlan(test, "v2", nil)); err != nil {
		test.Fatal(err)
	}
	// 反映し終わった版が v1 の間は、古い Instance が書いているので、まだ使用中
	observed := func(version int) {
		if err := fixture.db.Exec("UPDATE workloads SET observed_spec_version = ? WHERE id = ?", version, web.ID().String()).Error; err != nil {
			test.Fatal(err)
		}
	}
	observed(1)
	if err := deleteVolume(test, volumes, data.Record().ID); !errors.Is(err, model.ErrVolumeInUse) {
		test.Fatalf("古い版が動く間は ErrVolumeInUse のはずが %v でした", err)
	}
	other, otherSpec := fixture.buildMounting(test, tenant.ID(), "other", "long_running", &one)
	if err := fixture.repo.Create(test.Context(), other, otherSpec); !errors.Is(err, model.ErrVolumeInUse) {
		test.Fatalf("古い版が動く間は、他はマウントできないはずが %v でした", err)
	}
	observed(2)
	if err := deleteVolume(test, volumes, data.Record().ID); err != nil {
		test.Fatal(err)
	}
	// 作成の送り直しは、mounts の確認より先に name の重複になる
	resent, resentSpec := fixture.buildMounting(test, tenant.ID(), "web", "long_running", &one)
	if err := fixture.repo.Create(test.Context(), resent, resentSpec); !errors.Is(err, model.ErrNameTaken) {
		test.Fatalf("ErrNameTaken のはずが %v でした", err)
	}
	rollback := func() error {
		_, err := fixture.repo.Rollback(test.Context(), web.ID(), 1, func(workload *model.Workload, target *model.SpecRecord) error {
			return workload.Rollback(1, target, time.Now())
		})
		return err
	}
	if err := rollback(); !errors.Is(err, model.ErrMountVolumeMissing) {
		test.Fatalf("削除中の Volume を使う版には ErrMountVolumeMissing のはずが %v でした", err)
	}
	if err := volumes.db.Exec("DELETE FROM volumes").Error; err != nil {
		test.Fatal(err)
	}
	if err := volumes.Create(test.Context(), buildVolume(test, tenant.ID(), "data", 1)); err != nil {
		test.Fatal(err)
	}
	if err := rollback(); err != nil {
		test.Errorf("作り直せば戻せるはずが %v でした", err)
	}
}

// TestWorkloadRepository_MountConcurrent は、同時に作っても、専有の Volume は1つの Workload だけが使うことを確かめる。
func TestWorkloadRepository_MountConcurrent(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	if err := NewVolumeRepository(fixture.db).Create(test.Context(), buildVolume(test, tenant.ID(), "data", 1)); err != nil {
		test.Fatal(err)
	}
	one := 1
	var group sync.WaitGroup
	results := make(chan error, 4)
	for _, name := range []string{"a", "b", "c", "d"} {
		workload, spec := fixture.buildMounting(test, tenant.ID(), name, "long_running", &one)
		group.Go(func() { results <- fixture.repo.Create(test.Context(), workload, spec) })
	}
	group.Wait()
	close(results)
	created := 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, model.ErrVolumeInUse):
			test.Errorf("ErrVolumeInUse のはずが %v でした", err)
		}
	}
	if created != 1 {
		test.Errorf("1つだけのはずが %d 個できました", created)
	}
}
