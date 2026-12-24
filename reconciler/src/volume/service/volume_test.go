package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeVolumeStepParts は、VolumeSource と VolumeCluster の偽物。
type fakeVolumeStepParts struct {
	volumes []model.Volume
	applied []sharedmodel.VolumeID
	deleted []sharedmodel.VolumeID
	err     error
}

// List は決めた一覧を返す。
func (fake *fakeVolumeStepParts) List(context.Context) ([]model.Volume, error) {
	return fake.volumes, nil
}

// Wanted は続けてよいと答える。
func (fake *fakeVolumeStepParts) Wanted(context.Context, sharedmodel.VolumeID) (bool, error) {
	return true, nil
}

// ApplyVolume は記録する。
func (fake *fakeVolumeStepParts) ApplyVolume(ctx context.Context, volume model.Volume, stillWanted rule.CreateGuard) error {
	fake.applied = append(fake.applied, volume.ID)
	if _, err := stillWanted(ctx); err != nil {
		return err
	}
	return fake.err
}

// DeleteVolume は記録する。
func (fake *fakeVolumeStepParts) DeleteVolume(_ context.Context, volume model.Volume) error {
	fake.deleted = append(fake.deleted, volume.ID)
	return nil
}

// TestVolumeStep_Run は、状態ごとの呼び分けと、1つの失敗で他を止めないことを確かめる。
func TestVolumeStep_Run(test *testing.T) {
	fake := &fakeVolumeStepParts{err: errors.New("失敗"), volumes: []model.Volume{
		{ID: "a", TenantReady: true}, {ID: "waiting"}, {ID: "gone", DeleteRequested: true},
		{ID: "tenant", TenantDeleting: true, DeleteRequested: true}, {ID: "b", TenantReady: true},
	}}
	step := NewVolumeStep(fake, fake, rule.NewTenantResults())
	if err := step.Run(test.Context()); !errors.Is(err, fake.err) {
		test.Errorf("失敗が返るはずが %v でした", err)
	}
	if len(fake.applied) != 2 || len(fake.deleted) != 1 || fake.deleted[0] != "gone" || step.Name() != "volume" {
		test.Errorf("a と b を反映し、gone を消すはずが %v、%v でした", fake.applied, fake.deleted)
	}
}
