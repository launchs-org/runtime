// Package service は、Volume の作成、取得、一覧、容量の変更、削除の手順を組み立てる。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/volume/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// VolumeStore は、service が必要とする Volume の保存の操作(repository が満たす)。
type VolumeStore interface {
	// Create は、Tenant をロックし、容量の合計の上限を確かめて保存する。
	Create(ctx context.Context, volume model.Volume) error
	// Get は Volume を読む。無ければ model.ErrVolumeNotFound。
	Get(ctx context.Context, id sharedmodel.VolumeID) (model.Volume, error)
	// List は、Tenant の中の Volume を作った順に、cursor の続きから最大 limit 件返す。
	List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.VolumeCursor, limit int) ([]model.Volume, error)
	// Update は、Tenant と Volume をロックして読み、change を適用して保存する。
	Update(ctx context.Context, id sharedmodel.VolumeID, change func(volume *model.Volume, budget model.VolumeBudget) error) (model.Volume, error)
}

// VolumeService は Volume の作成、取得、一覧、容量の変更、削除の手順を組み立てる。
type VolumeService struct {
	store  VolumeStore
	newID  func() (sharedmodel.VolumeID, error)
	now    func() time.Time
	maxGiB int
}

// NewVolumeService は VolumeService を作る。
func NewVolumeService(store VolumeStore, newID func() (sharedmodel.VolumeID, error), now func() time.Time, maxGiB int) *VolumeService {
	return &VolumeService{store: store, newID: newID, now: now, maxGiB: maxGiB}
}

// Create は、Tenant の中に Volume を作る。クラスタへの反映は reconciler が後で行う。
func (svc *VolumeService) Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.VolumeInput) (model.Volume, error) {
	id, err := svc.newID()
	if err != nil {
		return model.Volume{}, fmt.Errorf("Volume の ID の発行: %w", err)
	}
	volume, err := model.NewVolume(id, tenantID, input, svc.maxGiB, svc.now())
	if err != nil {
		return model.Volume{}, err
	}
	if err := svc.store.Create(ctx, volume); err != nil {
		return model.Volume{}, fmt.Errorf("Volume の保存: %w", err)
	}
	return volume, nil
}

// Get は Volume を返す。
func (svc *VolumeService) Get(ctx context.Context, id sharedmodel.VolumeID) (model.Volume, error) {
	volume, err := svc.store.Get(ctx, id)
	if err != nil {
		return model.Volume{}, fmt.Errorf("Volume の取得: %w", err)
	}
	return volume, nil
}

// List は、Tenant の中の Volume を1ページ分返す。1件多く読んで、続きがあるかを知る。
func (svc *VolumeService) List(ctx context.Context, tenantID sharedmodel.TenantID, limit int, cursor string) (model.VolumePage, error) {
	if limit < 1 {
		return model.VolumePage{}, rule.NewInputError("limit", "1 以上にしてください")
	}
	var after *model.VolumeCursor
	if cursor != "" {
		decoded, err := model.DecodeVolumeCursor(cursor)
		if err != nil {
			return model.VolumePage{}, err
		}
		after = &decoded
	}
	volumes, err := svc.store.List(ctx, tenantID, after, limit+1)
	if err != nil {
		return model.VolumePage{}, fmt.Errorf("Volume の一覧の取得: %w", err)
	}
	page := model.VolumePage{Items: volumes}
	if len(volumes) > limit {
		page.Items = volumes[:limit]
		page.NextCursor = page.Items[limit-1].Cursor().Encode()
	}
	return page, nil
}

// Resize は容量を増やす。
func (svc *VolumeService) Resize(ctx context.Context, id sharedmodel.VolumeID, size *int) (model.Volume, error) {
	volume, err := svc.store.Update(ctx, id, func(volume *model.Volume, budget model.VolumeBudget) error {
		return volume.Resize(size, budget, svc.maxGiB, svc.now())
	})
	if err != nil {
		return model.Volume{}, fmt.Errorf("Volume の容量の変更: %w", err)
	}
	return volume, nil
}

// Delete は Volume の削除を受け付ける。削除中にもう一度呼んでも成功する。
func (svc *VolumeService) Delete(ctx context.Context, id sharedmodel.VolumeID) (model.Volume, error) {
	volume, err := svc.store.Update(ctx, id, func(volume *model.Volume, _ model.VolumeBudget) error {
		return volume.RequestDelete(svc.now())
	})
	if err != nil {
		return model.Volume{}, fmt.Errorf("Volume の削除の受け付け: %w", err)
	}
	return volume, nil
}
