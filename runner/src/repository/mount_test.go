//go:build dbtest

package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/launchs-org/runner/model"
	volumemodel "github.com/launchs-org/runner/volume/model"
	volumerepository "github.com/launchs-org/runner/volume/repository"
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

// buildVolume は、決めた容量の Volume を作る。
func buildVolume(test *testing.T, tenantID sharedmodel.TenantID, name string, size int) volumemodel.Volume {
	test.Helper()
	id, err := volumemodel.NewVolumeID()
	if err != nil {
		test.Fatal(err)
	}
	volume, err := volumemodel.NewVolume(id, tenantID, volumemodel.VolumeInput{Name: name, SizeGiB: &size}, 1000, time.Now())
	if err != nil {
		test.Fatal(err)
	}
	return volume
}

// deleteVolume は、Volume の削除を受け付ける。
func deleteVolume(test *testing.T, repo *volumerepository.VolumeRepository, id sharedmodel.VolumeID) error {
	test.Helper()
	_, err := repo.Update(test.Context(), id, func(volume *volumemodel.Volume, _ volumemodel.VolumeBudget) error {
		return volume.RequestDelete(time.Now())
	})
	return err
}

// TestWorkloadRepository_Mounts は、保存と読み出し、専有の決まり、使っている間の削除、終わった job を数えないことを確かめる。
func TestWorkloadRepository_Mounts(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	volumes := volumerepository.NewVolumeRepository(fixture.db)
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
	if err := deleteVolume(test, volumes, data.Record().ID); !errors.Is(err, volumemodel.ErrVolumeInUse) {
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
	volumes := volumerepository.NewVolumeRepository(fixture.db)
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
	// v2 への反映が終わるまでは、v1 の Instance が書いているので、まだ使用中
	settle(test, fixture, web.ID(), 1, 1)
	if err := deleteVolume(test, volumes, data.Record().ID); !errors.Is(err, volumemodel.ErrVolumeInUse) {
		test.Fatalf("古い版が動く間は ErrVolumeInUse のはずが %v でした", err)
	}
	other, otherSpec := fixture.buildMounting(test, tenant.ID(), "other", "long_running", &one)
	if err := fixture.repo.Create(test.Context(), other, otherSpec); !errors.Is(err, model.ErrVolumeInUse) {
		test.Fatalf("古い版が動く間は、他はマウントできないはずが %v でした", err)
	}
	settle(test, fixture, web.ID(), 2, 2)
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
	if err := fixture.db.Exec("DELETE FROM volumes").Error; err != nil {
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
	if err := volumerepository.NewVolumeRepository(fixture.db).Create(test.Context(), buildVolume(test, tenant.ID(), "data", 1)); err != nil {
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

// settle は、watcher が、generation のときに version の反映が終わったと書いた状態にする。
func settle(test *testing.T, fixture *workloadFixture, id sharedmodel.WorkloadID, version int, generation int64) {
	test.Helper()
	err := fixture.db.Exec("UPDATE workloads SET observed_spec_version = ?, settled_generation = ? WHERE id = ?", version, generation, id.String()).Error
	if err != nil {
		test.Fatal(err)
	}
}

// TestWorkloadRepository_UnsettledMounts は、反映が終わらないまま切り替えられた途中の版の Volume も、
// 今の版への反映が終わるまで、使用中とみなすことを確かめる。
func TestWorkloadRepository_UnsettledMounts(test *testing.T) {
	mounts := []sharedmodel.MountRecord{{Volume: "data", Path: "/data"}}
	for name, leave := range map[string]func(fixture *workloadFixture, id sharedmodel.WorkloadID) error{
		"次の版へ": func(fixture *workloadFixture, id sharedmodel.WorkloadID) error {
			_, err := fixture.repo.Deploy(test.Context(), id, nil, fixture.deployPlan(test, "v3", nil))
			return err
		},
		"前の版への巻き戻し": func(fixture *workloadFixture, id sharedmodel.WorkloadID) error {
			_, err := fixture.repo.Rollback(test.Context(), id, 1, func(workload *model.Workload, target *model.SpecRecord) error {
				return workload.Rollback(1, target, time.Now())
			})
			return err
		},
	} {
		test.Run(name, func(test *testing.T) {
			fixture := newWorkloadFixture(test)
			tenant := fixture.createTenant(test, 10)
			volumes := volumerepository.NewVolumeRepository(fixture.db)
			data := buildVolume(test, tenant.ID(), "data", 1)
			if err := volumes.Create(test.Context(), data); err != nil {
				test.Fatal(err)
			}
			web, spec := fixture.build(test, tenant.ID(), "web", time.Now())
			if err := fixture.repo.Create(test.Context(), web, spec); err != nil {
				test.Fatal(err)
			}
			if err := fixture.db.Exec("UPDATE workloads SET count = 1").Error; err != nil {
				test.Fatal(err)
			}
			settle(test, fixture, web.ID(), 1, 1)
			// data を使う v2 は、反映が終わらないまま、使わない版に切り替えられる
			if _, err := fixture.repo.Deploy(test.Context(), web.ID(), mounts, func(state model.DeployState) (*model.DeployChange, error) {
				change, err := fixture.deployPlan(test, "v2", nil)(state)
				if change != nil {
					change.Spec.Mounts = mounts
				}
				return change, err
			}); err != nil {
				test.Fatal(err)
			}
			if err := leave(fixture, web.ID()); err != nil {
				test.Fatal(err)
			}
			one := 1
			other, otherSpec := fixture.buildMounting(test, tenant.ID(), "other", "long_running", &one)
			if err := fixture.repo.Create(test.Context(), other, otherSpec); !errors.Is(err, model.ErrVolumeInUse) {
				test.Errorf("途中の版が動いている間は ErrVolumeInUse のはずが %v でした", err)
			}
			if err := deleteVolume(test, volumes, data.Record().ID); !errors.Is(err, volumemodel.ErrVolumeInUse) {
				test.Errorf("途中の版が動いている間は、消せないはずが %v でした", err)
			}
			current, err := fixture.repo.Get(test.Context(), web.ID())
			if err != nil {
				test.Fatal(err)
			}
			settle(test, fixture, web.ID(), current.SpecVersion(), current.Record().Generation)
			if err := fixture.repo.Create(test.Context(), other, otherSpec); err != nil {
				test.Errorf("反映が終われば使えるはずが %v でした", err)
			}
			// とっくに手放した Volume は、再起動して反映の途中に戻っても、使用中に戻らない
			if _, err := fixture.repo.Update(test.Context(), web.ID(), func(workload *model.Workload) error { return workload.Restart(time.Now()) }); err != nil {
				test.Fatal(err)
			}
			if _, err := fixture.repo.Deploy(test.Context(), other.ID(), mounts, func(state model.DeployState) (*model.DeployChange, error) {
				change, err := fixture.deployPlan(test, "next", nil)(state)
				if change != nil {
					change.Spec.Mounts = mounts
				}
				return change, err
			}); err != nil {
				test.Errorf("今の持ち主はデプロイできるはずが %v でした", err)
			}
		})
	}
}
