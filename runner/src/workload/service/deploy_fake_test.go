package service

import (
	"context"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Deploy は、今の版と一番大きい版を plan に渡し、返された変更を保存する。nil なら何も書かず、writes も増やさない。
func (fake *fakeWorkloadStore) Deploy(_ context.Context, id sharedmodel.WorkloadID, _ []sharedmodel.MountRecord, plan func(state model.DeployState) (*model.DeployChange, error)) (model.Workload, error) {
	fake.calls = append(fake.calls, "deploy")
	if fake.failWith != nil {
		return model.Workload{}, fake.failWith
	}
	for index, workload := range fake.workloads {
		if workload.ID() != id {
			continue
		}
		state := model.DeployState{Workload: workload}
		for _, record := range fake.specs {
			if record.WorkloadID != id {
				continue
			}
			state.LatestVersion = max(state.LatestVersion, record.Version)
			if record.Version == workload.SpecVersion() {
				state.Current = record
			}
		}
		change, err := plan(state)
		if err != nil {
			return model.Workload{}, err
		}
		if change == nil {
			return workload, nil
		}
		fake.specs = append(fake.specs, change.Spec)
		fake.workloads[index] = change.Workload
		fake.writes++
		return change.Workload, nil
	}
	return model.Workload{}, rule.ErrWorkloadNotFound
}

// Rollback は、指定した版の Spec の行(無ければ nil)を change に渡す。Workload が変わったときだけ保存して、writes を増やす。
func (fake *fakeWorkloadStore) Rollback(_ context.Context, id sharedmodel.WorkloadID, version int,
	change func(workload *model.Workload, target *model.SpecRecord) error) (model.Workload, error) {
	fake.calls = append(fake.calls, "rollback")
	if fake.failWith != nil {
		return model.Workload{}, fake.failWith
	}
	for index, workload := range fake.workloads {
		if workload.ID() != id {
			continue
		}
		var target *model.SpecRecord
		for _, record := range fake.specs {
			if record.WorkloadID == id && record.Version == version {
				found := record
				target = &found
			}
		}
		changed := workload
		if err := change(&changed, target); err != nil {
			return model.Workload{}, err
		}
		if changed.SpecVersion() != workload.SpecVersion() {
			fake.workloads[index] = changed
			fake.writes++
		}
		return changed, nil
	}
	return model.Workload{}, rule.ErrWorkloadNotFound
}
