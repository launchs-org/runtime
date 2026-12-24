// Package service は、Volume の様子を DB に書き戻す手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/launchs-org/watcher/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/volume/model"
)

// VolumeStore は、Volume の読み書き(repository が満たす)。
type VolumeStore interface {
	List(ctx context.Context, only ...sharedmodel.VolumeID) ([]model.Volume, error)
	UpdateState(ctx context.Context, id sharedmodel.VolumeID, state model.VolumeState) error
	Delete(ctx context.Context, id sharedmodel.VolumeID) error
}

// VolumeObserver は、Kubernetes にある Volume の PVC を読む(cluster が満たす)。
type VolumeObserver interface {
	ObserveVolume(ctx context.Context, volume model.Volume) (model.VolumeObservation, error)
}

// VolumeStep は、Volume の状態を DB に書き戻す仕事(shared/service の Step)。
type VolumeStep struct {
	store    VolumeStore
	observer VolumeObserver
}

// NewVolumeStep は VolumeStep を作る。
func NewVolumeStep(store VolumeStore, observer VolumeObserver) *VolumeStep {
	return &VolumeStep{store: store, observer: observer}
}

// Name はログと区間に出す、仕事の名前。
func (step *VolumeStep) Name() string {
	return "volume"
}

// Run は、すべての Volume の状態を確かめて書き戻す。1つの失敗で、他を止めない。
func (step *VolumeStep) Run(ctx context.Context) error {
	return step.observeAll(ctx)
}

// RunFor は、変わった1つだけを確かめて書き戻す。
func (step *VolumeStep) RunFor(ctx context.Context, change sharedmodel.Change) error {
	if change.Kind != sharedmodel.ChangeVolume {
		return nil
	}
	return step.observeAll(ctx, sharedmodel.VolumeID(change.ID))
}

// observeAll は、only のもの(無ければ全部)を1つずつ確かめる。
func (step *VolumeStep) observeAll(ctx context.Context, only ...sharedmodel.VolumeID) error {
	volumes, err := step.store.List(ctx, only...)
	if err != nil {
		return fmt.Errorf("Volume の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, volume := range volumes {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.observe(ctx, volume) }); err != nil {
			failures = append(failures, fmt.Errorf("Volume %s の確認: %w", volume.ID, err))
		}
	}
	return errors.Join(failures...)
}

// observe は1つの Volume の様子を見て、必要なら DB に書く。削除を受け付けた行は、PVC が無くなってから消す。
func (step *VolumeStep) observe(ctx context.Context, volume model.Volume) error {
	action := volume.Action()
	if action == rule.ActionSkip {
		return nil
	}
	observation, err := step.observer.ObserveVolume(ctx, volume)
	if err != nil {
		return err
	}
	if action == rule.ActionFinishDelete {
		if observation.Found {
			return nil
		}
		if err := sharedmodel.RequireLive(ctx); err != nil {
			return err
		}
		slog.InfoContext(ctx, "消え終わった Volume の行を削除します", "volume_id", volume.ID.String(), "tenant_id", volume.TenantID.String())
		return step.store.Delete(ctx, volume.ID)
	}
	state, known := observation.Judge(volume)
	if !known || volume.Matches(state) {
		return nil
	}
	if err := sharedmodel.RequireLive(ctx); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Volume の状態を更新します", "volume_id", volume.ID.String(), "status", state.Status)
	return step.store.UpdateState(ctx, volume.ID, state)
}
