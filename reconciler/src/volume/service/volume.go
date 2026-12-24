// Package service は、Volume を Kubernetes に反映する手順を持つ。
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// VolumeSource は、反映するべき Volume を読む(repository が満たす)。
type VolumeSource interface {
	List(ctx context.Context) ([]model.Volume, error)
	// Wanted は、行がまだあり、削除中でないかを返す。
	Wanted(ctx context.Context, id sharedmodel.VolumeID) (bool, error)
}

// VolumeCluster は、Volume を Kubernetes に反映する操作(cluster が満たす)。
type VolumeCluster interface {
	ApplyVolume(ctx context.Context, volume model.Volume, stillWanted rule.CreateGuard) error
	DeleteVolume(ctx context.Context, volume model.Volume) error
}

// VolumeStep は、Volume を反映する仕事(shared/service の Step)。
// TenantStep の後、WorkloadStep の前に動かす(Workload がマウントする PVC を先に作るため)。
type VolumeStep struct {
	source  VolumeSource
	cluster VolumeCluster
	results *rule.TenantResults
}

// NewVolumeStep は VolumeStep を作る。
func NewVolumeStep(source VolumeSource, cluster VolumeCluster, results *rule.TenantResults) *VolumeStep {
	return &VolumeStep{source: source, cluster: cluster, results: results}
}

// Name はログと区間に出す、仕事の名前。
func (step *VolumeStep) Name() string {
	return "volume"
}

// Run は、すべての Volume を反映する。1つの失敗で、他を止めない。
func (step *VolumeStep) Run(ctx context.Context) error {
	volumes, err := step.source.List(ctx)
	if err != nil {
		return fmt.Errorf("Volume の一覧の読み込み: %w", err)
	}
	var failures []error
	for _, volume := range volumes {
		if err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error { return step.reconcile(ctx, volume) }); err != nil {
			failures = append(failures, fmt.Errorf("Volume %s の反映: %w", volume.ID, err))
		}
	}
	return errors.Join(failures...)
}

// reconcile は1つの Volume を反映する。
func (step *VolumeStep) reconcile(ctx context.Context, volume model.Volume) error {
	switch volume.Action() {
	case rule.ActionDelete:
		return step.cluster.DeleteVolume(ctx, volume)
	case rule.ActionApply:
		// 同じ回に Tenant の反映が失敗していれば、作らない(上限が古いままのことがあるため)。削除は行う
		if step.results.Failed(volume.TenantID) {
			return nil
		}
		return step.cluster.ApplyVolume(ctx, volume, func(ctx context.Context) (bool, error) {
			return step.source.Wanted(ctx, volume.ID)
		})
	default:
		return nil
	}
}
