package service

import (
	"context"
	"errors"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// fakeJobStore は、JobStore と JobObserver の偽物。
type fakeJobStore struct {
	jobs         []model.Job
	observations map[sharedmodel.WorkloadID]model.JobObservation
	updated      []sharedmodel.WorkloadID
	deleted      []sharedmodel.WorkloadID
	err          error
}

// ListJobs は決めた一覧を返す。
func (fake *fakeJobStore) ListJobs(context.Context, ...sharedmodel.WorkloadID) ([]model.Job, error) {
	return fake.jobs, nil
}

// UpdateJobState は記録する。
func (fake *fakeJobStore) UpdateJobState(_ context.Context, id sharedmodel.WorkloadID, _ model.JobState, _ *model.WorkloadEvent) error {
	fake.updated = append(fake.updated, id)
	return nil
}

// Delete は記録する。
func (fake *fakeJobStore) Delete(_ context.Context, id sharedmodel.WorkloadID) error {
	fake.deleted = append(fake.deleted, id)
	return nil
}

// ObserveJob は決めた様子を返す。broken は失敗する。
func (fake *fakeJobStore) ObserveJob(_ context.Context, job model.Job) (model.JobObservation, error) {
	if job.ID == "broken" {
		return model.JobObservation{}, fake.err
	}
	return fake.observations[job.ID], nil
}

// TestJobStep_Run は、記録、行の削除(Job も Instance も無いときだけ)、読めないときに残すことを確かめる。
func TestJobStep_Run(test *testing.T) {
	fake := &fakeJobStore{
		err: errors.New("読めません"),
		jobs: []model.Job{
			{ID: "done"}, {ID: "waiting"}, {ID: "finished", Finished: true},
			{ID: "gone", DeleteRequested: true}, {ID: "job-left", DeleteRequested: true}, {ID: "instance-left", DeleteRequested: true},
			{ID: "broken", DeleteRequested: true},
		},
		observations: map[sharedmodel.WorkloadID]model.JobObservation{
			"done": {Found: true, Complete: true}, "job-left": {Found: true}, "instance-left": {Instances: []model.InstanceObservation{{}}},
		},
	}
	step := NewJobStep(fake, fake, func() time.Time { return time.Unix(0, 0) })
	if err := step.Run(test.Context()); !errors.Is(err, fake.err) {
		test.Errorf("読めない job の失敗が返るはずが %v でした", err)
	}
	if len(fake.updated) != 1 || fake.updated[0] != "done" || len(fake.deleted) != 1 || fake.deleted[0] != "gone" {
		test.Errorf("done を記録し、gone を消すはずが %v、%v でした", fake.updated, fake.deleted)
	}
	if step.Name() != "job" {
		test.Errorf("名前が違います: %s", step.Name())
	}
}
