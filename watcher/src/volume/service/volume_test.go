package service

import (
	"context"
	"errors"
	"testing"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/volume/model"
)

// fakeVolumeStore は、VolumeStore と VolumeObserver の偽物。
type fakeVolumeStore struct {
	volumes []model.Volume
	found   map[sharedmodel.VolumeID]bool
	updated []sharedmodel.VolumeID
	deleted []sharedmodel.VolumeID
	err     error
}

// List は決めた一覧を返す。
func (fake *fakeVolumeStore) List(context.Context, ...sharedmodel.VolumeID) ([]model.Volume, error) {
	return fake.volumes, nil
}

// UpdateState は記録する。
func (fake *fakeVolumeStore) UpdateState(_ context.Context, id sharedmodel.VolumeID, _ model.VolumeState) error {
	fake.updated = append(fake.updated, id)
	return nil
}

// Delete は記録する。
func (fake *fakeVolumeStore) Delete(_ context.Context, id sharedmodel.VolumeID) error {
	fake.deleted = append(fake.deleted, id)
	return nil
}

// ObserveVolume は決めた様子を返す。broken は失敗する。
func (fake *fakeVolumeStore) ObserveVolume(_ context.Context, volume model.Volume) (model.VolumeObservation, error) {
	if volume.ID == "broken" {
		return model.VolumeObservation{}, fake.err
	}
	return model.VolumeObservation{Found: fake.found[volume.ID]}, nil
}

// TestVolumeStep_Run は、記録と、PVC が無くなってから行を消すこと、読めなければ残すことを確かめる。
func TestVolumeStep_Run(test *testing.T) {
	fake := &fakeVolumeStore{
		err: errors.New("読めません"),
		volumes: []model.Volume{
			{ID: "new"}, {ID: "no-claim"}, {ID: "gone", DeleteRequested: true}, {ID: "left", DeleteRequested: true},
			{ID: "broken", DeleteRequested: true}, {ID: "tenant", TenantDeleting: true},
		},
		found: map[sharedmodel.VolumeID]bool{"new": true, "left": true, "tenant": true},
	}
	step := NewVolumeStep(fake, fake)
	if err := step.Run(test.Context()); !errors.Is(err, fake.err) {
		test.Errorf("読めない失敗が返るはずが %v でした", err)
	}
	if len(fake.updated) != 1 || fake.updated[0] != "new" || len(fake.deleted) != 1 || fake.deleted[0] != "gone" || step.Name() != "volume" {
		test.Errorf("new を記録し、gone を消すはずが %v、%v でした", fake.updated, fake.deleted)
	}
}
