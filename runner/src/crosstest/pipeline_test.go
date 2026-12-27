//go:build dbtest

package crosstest

import (
	"errors"
	"sync"
	"testing"
	"time"

	volumemodel "github.com/launchs-org/runner/volume/model"
	volumerepository "github.com/launchs-org/runner/volume/repository"
	"github.com/launchs-org/runner/workload/model"
	"github.com/launchs-org/runner/workload/repository"
	sharedmodel "github.com/launchs-org/shared/model"
)

// buildPipeline は、workspace を持つ(size が 0 なら持たない)パイプラインと、step の Spec を作る。
// 全部の step は、extra の Volume もマウントする。
func (fixture *workloadFixture) buildPipeline(test *testing.T, tenantID sharedmodel.TenantID, name string, size, steps int, extra ...string) (model.Pipeline, []model.SpecRecord) {
	test.Helper()
	input := model.PipelineInput{Name: name}
	if size > 0 {
		input.Workspace = &model.WorkspaceInput{SizeGiB: &size, Path: "/work"}
	}
	for index := range steps {
		step := model.PipelineStepInput{Name: []string{"a", "b", "c"}[index], Spec: model.SpecInput{Image: "nginx:1.27"}}
		for _, volume := range extra {
			step.Spec.Mounts = append(step.Spec.Mounts, model.MountInput{Volume: volume, Path: "/" + volume})
		}
		input.Steps = append(input.Steps, step)
	}
	id, err := model.NewPipelineID()
	if err != nil {
		test.Fatal(err)
	}
	limits := testLimits()
	limits.MaxVolumeGiB = 100
	request, err := model.NewPipelineRequest(id, input, limits)
	if err != nil {
		test.Fatal(err)
	}
	ids := make([]sharedmodel.WorkloadID, steps)
	specs := make([]model.SpecRecord, steps)
	for index, step := range request.Steps() {
		if ids[index], err = model.NewWorkloadID(); err != nil {
			test.Fatal(err)
		}
		if specs[index], err = step.Spec().Publish(1, "docker.io/library/nginx@sha256:aaa", time.Now()).Record(ids[index], fixture.cipher.Seal); err != nil {
			test.Fatal(err)
		}
	}
	return model.NewPipeline(tenantID, request, ids, time.Now()), specs
}

// countRows は、表の行の数を返す。
func (fixture *workloadFixture) countRows(test *testing.T, table string) int64 {
	test.Helper()
	var count int64
	if err := fixture.db.Table(table).Count(&count).Error; err != nil {
		test.Fatal(err)
	}
	return count
}

// TestPipeline_Create は、全部の step と workspace を作り、専有の Volume を同じパイプラインの step だけが共に使え、
// workspace はほかから指せず、消せないことを確かめる。削除の受け付けは、step と workspace にも書く。
func TestPipeline_Create(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenantID := fixture.createTenant(test)
	pipelines := repository.NewPipelineRepository(fixture.db)
	volumes := volumerepository.NewVolumeRepository(fixture.db)
	data := buildVolume(test, tenantID, "data", 1)
	if err := volumes.Create(test.Context(), data); err != nil {
		test.Fatal(err)
	}
	pipeline, specs := fixture.buildPipeline(test, tenantID, "ci", 2, 3, "data")
	if err := pipelines.Create(test.Context(), pipeline, specs); err != nil {
		test.Fatal(err)
	}
	got, err := pipelines.Get(test.Context(), pipeline.Record().ID)
	if err != nil || len(got.Steps()) != 3 || got.StepName(got.Steps()[0]) != "a" || got.Steps()[2].Status() != model.WorkloadPending {
		test.Fatalf("順に 3 step のはずが %+v、%v でした", got, err)
	}
	listed, err := pipelines.List(test.Context(), tenantID, nil, 10)
	if err != nil || len(listed) != 1 || len(listed[0].Steps()) != 3 {
		test.Fatalf("一覧に 1 つのはずが %v、%v でした", listed, err)
	}

	// step は単独で削除できない
	_, err = fixture.repo.Update(test.Context(), got.Steps()[0].ID(), func(workload *model.Workload) error { return workload.CheckDeletable() })
	if !errors.Is(err, model.ErrPipelineStep) {
		test.Errorf("ErrPipelineStep のはずが %v でした", err)
	}
	// パイプラインの外の Workload は、workspace も、step が使っている専有の Volume も使えない
	workspace := model.WorkspaceVolumeName(pipeline.Record().ID)
	for _, volume := range []string{workspace, "data"} {
		other, otherSpec := fixture.build(test, tenantID, model.WorkloadInput{Name: "other", Type: "job", Spec: model.SpecInput{Mounts: []model.MountInput{{Volume: volume, Path: "/x"}}}})
		if err := fixture.repo.Create(test.Context(), other, otherSpec); !errors.Is(err, model.ErrVolumeInUse) {
			test.Errorf("%s は ErrVolumeInUse のはずが %v でした", volume, err)
		}
	}
	// step が終わった後でも、workspace は指せない
	if err := fixture.db.Exec("UPDATE workloads SET finished_at = now()").Error; err != nil {
		test.Fatal(err)
	}
	late, lateSpec := fixture.build(test, tenantID, model.WorkloadInput{Name: "late", Type: "job", Spec: model.SpecInput{Mounts: []model.MountInput{{Volume: workspace, Path: "/x"}}}})
	if err := fixture.repo.Create(test.Context(), late, lateSpec); !errors.Is(err, model.ErrVolumeInUse) {
		test.Errorf("終わった後も ErrVolumeInUse のはずが %v でした", err)
	}
	var workspaceID string
	if err := fixture.db.Table("volumes").Select("id").Where("pipeline_id IS NOT NULL").Take(&workspaceID).Error; err != nil {
		test.Fatal(err)
	}
	if err := deleteVolume(test, volumes, sharedmodel.VolumeID(workspaceID)); !errors.Is(err, volumemodel.ErrVolumeInUse) {
		test.Errorf("workspace の削除は ErrVolumeInUse のはずが %v でした", err)
	}

	for range 2 {
		deleted, err := pipelines.Delete(test.Context(), pipeline.Record().ID, func(current *model.Pipeline) { current.RequestDelete(time.Now()) })
		if err != nil || deleted.Status() != model.PipelineDeleting || deleted.Steps()[0].Status() != model.WorkloadDeleting {
			test.Fatalf("deleting のはずが %+v、%v でした", deleted, err)
		}
	}
	var remaining int64
	if err := fixture.db.Raw(`SELECT count(*) FROM (SELECT delete_requested_at FROM workloads WHERE pipeline_id IS NOT NULL
		UNION ALL SELECT delete_requested_at FROM volumes WHERE pipeline_id IS NOT NULL) rows WHERE delete_requested_at IS NULL`).Scan(&remaining).Error; err != nil || remaining != 0 {
		test.Errorf("step と workspace の全部に削除の受け付けがあるはずが、%d 件残りました(%v)", remaining, err)
	}
	// Tenant を消すと、まとめて消える
	if err := fixture.db.Exec("DELETE FROM tenants").Error; err != nil {
		test.Fatalf("Tenant ごと消せるはずが %v でした", err)
	}
	if fixture.countRows(test, "pipelines") != 0 || fixture.countRows(test, "workloads") != 0 || fixture.countRows(test, "volumes") != 0 {
		test.Error("中身も消えるはずです")
	}
}

// TestPipeline_CreateNothing は、1つでも通らなければ、何も作らないことを確かめる。
func TestPipeline_CreateNothing(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenantID := fixture.createTenant(test)
	pipelines := repository.NewPipelineRepository(fixture.db)
	cases := []struct {
		name  string
		setup string
		size  int
		extra []string
		want  error
	}{
		{"Workload の数の上限", "UPDATE tenants SET quota_workloads = 2", 1, nil, model.ErrQuotaExceeded},
		{"容量の上限", "UPDATE tenants SET quota_workloads = 20", 51, nil, model.ErrWorkspaceQuotaExceeded},
		{"無い Volume", "", 1, []string{"missing"}, model.ErrMountVolumeMissing},
	}
	for _, testCase := range cases {
		if testCase.setup != "" {
			if err := fixture.db.Exec(testCase.setup).Error; err != nil {
				test.Fatal(err)
			}
		}
		pipeline, specs := fixture.buildPipeline(test, tenantID, "ci", testCase.size, 3, testCase.extra...)
		if err := pipelines.Create(test.Context(), pipeline, specs); !errors.Is(err, testCase.want) {
			test.Errorf("%s: %v のはずが %v でした", testCase.name, testCase.want, err)
		}
		for _, table := range []string{"pipelines", "workloads", "specs", "volumes"} {
			if count := fixture.countRows(test, table); count != 0 {
				test.Errorf("%s: %s に %d 件残りました", testCase.name, table, count)
			}
		}
	}
	// step の name が、既にある Workload と重なる
	existing, existingSpec := fixture.build(test, tenantID, model.WorkloadInput{Name: "ci-b", Type: "job"})
	if err := fixture.repo.Create(test.Context(), existing, existingSpec); err != nil {
		test.Fatal(err)
	}
	pipeline, specs := fixture.buildPipeline(test, tenantID, "ci", 1, 3)
	if err := pipelines.Create(test.Context(), pipeline, specs); !errors.Is(err, model.ErrNameTaken) {
		test.Errorf("ErrNameTaken のはずが %v でした", err)
	}
	if fixture.countRows(test, "pipelines") != 0 {
		test.Error("何も作らないはずです")
	}
}

// TestPipeline_Concurrent は、同じ name の同時の作成は1つだけ、上限の同時の作成は上限までになることを確かめる。
func TestPipeline_Concurrent(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenantID := fixture.createTenant(test)
	pipelines := repository.NewPipelineRepository(fixture.db)
	create := func(names []string) (created int, failures []error) {
		var group sync.WaitGroup
		results := make(chan error, len(names))
		for _, name := range names {
			pipeline, specs := fixture.buildPipeline(test, tenantID, name, 1, 2)
			group.Go(func() { results <- pipelines.Create(test.Context(), pipeline, specs) })
		}
		group.Wait()
		close(results)
		for err := range results {
			if err == nil {
				created++
				continue
			}
			failures = append(failures, err)
		}
		return created, failures
	}
	created, failures := create([]string{"same", "same", "same", "same"})
	if created != 1 || !errors.Is(failures[0], model.ErrPipelineNameTaken) {
		test.Errorf("1 つだけのはずが %d、%v でした", created, failures)
	}
	// 上限 6 で、残りは 4。2 step のパイプラインは 2 つまで
	if err := fixture.db.Exec("UPDATE tenants SET quota_workloads = 6").Error; err != nil {
		test.Fatal(err)
	}
	created, failures = create([]string{"q1", "q2", "q3", "q4"})
	if created != 2 || !errors.Is(failures[0], model.ErrQuotaExceeded) {
		test.Errorf("2 つだけのはずが %d、%v でした", created, failures)
	}
}
