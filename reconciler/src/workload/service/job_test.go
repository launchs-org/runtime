package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeJobs は、JobSource と JobCluster の偽物。
type fakeJobs struct {
	records []model.JobRecord
	applied []sharedmodel.WorkloadID
	started []bool
	marked  []sharedmodel.WorkloadID
	deleted []sharedmodel.WorkloadID
	gone    bool
	err     error
}

// ListJobs は決めた一覧を返す。
func (fake *fakeJobs) ListJobs(context.Context) ([]model.JobRecord, error) {
	return fake.records, nil
}

// MarkJobStarted は記録する。
func (fake *fakeJobs) MarkJobStarted(_ context.Context, id sharedmodel.WorkloadID, _ time.Time) (bool, error) {
	fake.marked = append(fake.marked, id)
	return true, nil
}

// JobWanted は続けてよいと答える。
func (fake *fakeJobs) JobWanted(context.Context, sharedmodel.WorkloadID) (bool, error) {
	return true, nil
}

// ApplyJob は記録して、始める記録を呼ぶ。本物と同じく、写しを読んだ判断では、始める前の書き込みで断られる。
func (fake *fakeJobs) ApplyJob(ctx context.Context, workload model.Workload, started bool, _ model.Opener, guards model.JobGuards) error {
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	fake.applied, fake.started = append(fake.applied, workload.ID), append(fake.started, started)
	if _, err := guards.Wanted(ctx); err != nil {
		return err
	}
	if _, err := guards.Start(ctx); err != nil {
		return err
	}
	return fake.err
}

// DeleteJob は記録する。
func (fake *fakeJobs) DeleteJob(_ context.Context, ref model.WorkloadRef) (bool, error) {
	fake.deleted = append(fake.deleted, ref.ID)
	return fake.gone, fake.err
}

// TestJobStep_Run は、実行と片付けの呼び分けと、片付いた job を問い合わせ直さないことを確かめる。
func TestJobStep_Run(test *testing.T) {
	finished := time.Unix(0, 0)
	spec := &model.SpecRecord{ImageDigest: "nginx@sha256:a", Retries: 1, TimeoutSeconds: 10}
	fake := &fakeJobs{gone: true, records: []model.JobRecord{
		{WorkloadRecord: model.WorkloadRecord{ID: "run", TenantID: "t", TenantReady: true, Spec: spec}},
		{WorkloadRecord: model.WorkloadRecord{ID: "done", TenantID: "t", TenantReady: true}, FinishedAt: &finished},
		{WorkloadRecord: model.WorkloadRecord{ID: "broken", TenantID: "t", TenantReady: true}},
	}}
	step := NewJobStep(fake, fake, SecretSource{}, rule.NewTenantResults(), func() time.Time { return time.Unix(100, 0) })
	for range 2 {
		if err := step.Run(test.Context()); !errors.Is(err, model.ErrSpecMissing) {
			test.Errorf("Spec の無い job だけが失敗のはずが %v でした", err)
		}
	}
	if len(fake.applied) != 2 || fake.applied[0] != "run" || fake.started[0] || len(fake.marked) != 2 {
		test.Errorf("run を2回実行するはずが %v、%v でした", fake.applied, fake.marked)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "done" {
		test.Errorf("片付いた job は1回だけ消すはずが %v でした", fake.deleted)
	}
	if step.Name() != "job" {
		test.Errorf("名前が違います: %s", step.Name())
	}
}

// TestJobStep_ForgetRemoved は、DB に行のある間だけ、片付いた job を覚えておくことを確かめる(動き続けても、記録が増え続けないように)。
func TestJobStep_ForgetRemoved(test *testing.T) {
	finished := time.Unix(0, 0)
	done := func(id sharedmodel.WorkloadID) model.JobRecord {
		return model.JobRecord{WorkloadRecord: model.WorkloadRecord{ID: id, TenantID: "t", TenantReady: true}, FinishedAt: &finished}
	}
	fake := &fakeJobs{gone: true, records: []model.JobRecord{done("kept"), done("removed")}}
	step := NewJobStep(fake, fake, SecretSource{}, rule.NewTenantResults(), func() time.Time { return time.Unix(100, 0) })
	for _, records := range [][]model.JobRecord{fake.records, {done("kept")}} {
		fake.records = records
		if err := step.Run(test.Context()); err != nil {
			test.Fatal(err)
		}
	}
	if len(step.cleaned) != 1 || !step.cleaned["kept"] || len(fake.deleted) != 2 {
		test.Errorf("行のある kept だけを覚え、消すのは1回ずつのはずが %v、%v でした", step.cleaned, fake.deleted)
	}
}
