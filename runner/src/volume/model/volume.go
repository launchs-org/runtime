// Package model は、Volume の決まり(検証、状態の変更、状態の決め方)を持つ。
package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

var (
	// ErrVolumeNotFound は、Volume が無い(消え終わった)ことを表す(API では 404)。
	ErrVolumeNotFound = errors.New("Volume が見つかりません")
	// ErrVolumeDeleting は、削除中の Volume を変えようとしたことを表す(API では 409 deleting)。
	ErrVolumeDeleting = errors.New("Volume は削除中です")
	// ErrVolumeNameTaken は、同じ name の Volume が Tenant の中にあることを表す(API では 409 name_taken)。
	ErrVolumeNameTaken = errors.New("同じ name の Volume があります")
	// ErrVolumeQuotaExceeded は、Volume の容量の合計が Tenant の上限を超えることを表す(API では 409 quota_exceeded)。
	ErrVolumeQuotaExceeded = errors.New("Tenant の Volume の容量の合計が上限を超えます")
	// ErrVolumeResizing は、容量を増やしている途中にもう一度増やそうとしたことを表す(API では 409 volume_resizing)。
	ErrVolumeResizing = errors.New("Volume は容量を増やしている途中です")
	// ErrVolumeInUse は、マウントしている Workload のある Volume を消そうとしたことを表す(API では 409 volume_in_use)。
	ErrVolumeInUse = errors.New("Volume は使われています")
)

// VolumeStatus は、API で返す Volume の状態。
type VolumeStatus string

// VolumeStatus の値。
const (
	VolumeCreating VolumeStatus = "creating"
	VolumeReady    VolumeStatus = "ready"
	VolumeResizing VolumeStatus = "resizing"
	VolumeDeleting VolumeStatus = "deleting"
)

// NewVolumeID は、新しい Volume の ID(UUID v7)を発行する。
func NewVolumeID() (sharedmodel.VolumeID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("UUID v7 の作成: %w", err)
	}
	return sharedmodel.VolumeID(id.String()), nil
}

// ParseVolumeID は、文字列を Volume の ID として読む。UUID でなければ、あり得ない ID なので ErrVolumeNotFound。
func ParseVolumeID(raw string) (sharedmodel.VolumeID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", ErrVolumeNotFound
	}
	return sharedmodel.VolumeID(id.String()), nil
}

// VolumeInput は、API で受け取った Volume の作成の要求。
type VolumeInput struct {
	Name    string
	SizeGiB *int
	Shared  bool
}

// VolumeRecord は、DB の1行と Volume を行き来するための値。watcher が書く列は、読むだけ。
type VolumeRecord struct {
	ID                sharedmodel.VolumeID
	TenantID          sharedmodel.TenantID
	Name              string
	SizeGiB           int
	Shared            bool
	DeleteRequestedAt *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time

	Status          *string
	Reason          *string
	ObservedSizeGiB *int // 実際に使える容量

	// Workspace は、パイプラインの workspace であること。PaaS は変えられない
	Workspace bool
	// Released は、workspace のパイプラインが終わったこと。reconciler が消すので、deleting と返す
	Released bool

	TenantDeleting bool     // Tenant が削除中か(Tenant の表から補う値)
	MountedBy      []string // 今の版でマウントしている Workload の ID(終わった job を除く)
}

// Volume は、Workload を消しても残る、データの入れ物。
type Volume struct {
	record VolumeRecord
}

// NewVolume は、作成の要求を確かめて、Volume を作る。誤りはまとめて返す。
func NewVolume(id sharedmodel.VolumeID, tenantID sharedmodel.TenantID, input VolumeInput, maxGiB int, now time.Time) (Volume, error) {
	list := &rule.Problems{}
	if message := rule.Name(input.Name); message != "" {
		list.Add("name", message)
	}
	size := volumeSize(list, input.SizeGiB, maxGiB)
	if err := list.Err(); err != nil {
		return Volume{}, err
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	return Volume{record: VolumeRecord{
		ID: id, TenantID: tenantID, Name: input.Name, SizeGiB: size, Shared: input.Shared, CreatedAt: stamp, UpdatedAt: stamp,
	}}, nil
}

// volumeSize は、容量を確かめる。
func volumeSize(list *rule.Problems, raw *int, maxGiB int) int {
	if raw == nil {
		list.Add("size_gib", "必須です")
		return 0
	}
	if message := rule.Range(*raw, 1, maxGiB); message != "" {
		list.Add("size_gib", message)
	}
	return *raw
}

// RestoreVolume は、DB から読んだ行を Volume に戻す。
func RestoreVolume(record VolumeRecord) Volume {
	return Volume{record: record}
}

// Record は、DB に書くための値を返す。
func (volume Volume) Record() VolumeRecord { return volume.record }

// Status は、API で返す状態を決める。削除の受け付けか Tenant の削除があれば deleting。
// watcher が ready と見ていても、実際の容量が要求より小さい間は resizing(増やした直後に ready と返すと、
// PaaS が増え終わったと取り違えるため)。
func (volume Volume) Status() VolumeStatus {
	record := volume.record
	switch {
	case record.DeleteRequestedAt != nil || record.TenantDeleting || record.Released:
		return VolumeDeleting
	case record.Status == nil || *record.Status == string(VolumeCreating):
		return VolumeCreating
	case record.ObservedSizeGiB != nil && *record.ObservedSizeGiB < record.SizeGiB:
		return VolumeResizing
	default:
		return VolumeStatus(*record.Status)
	}
}

// Reason は、状態の理由を返す。無ければ nil。
func (volume Volume) Reason() *string { return volume.record.Reason }

// Cursor は、この Volume を最後に返した一覧の続きの位置を返す。
func (volume Volume) Cursor() VolumeCursor {
	return VolumeCursor{CreatedAt: volume.record.CreatedAt, ID: volume.record.ID}
}

// VolumeBudget は、Tenant の Volume の容量の上限と、他の Volume が使っている分。
type VolumeBudget struct {
	QuotaGiB int
	OtherGiB int // この Volume を除いた合計(削除中も、消え終わるまで数える)
}

// Admit は、容量 sizeGiB の Volume を持てるかを確かめる。超えれば ErrVolumeQuotaExceeded。
func (budget VolumeBudget) Admit(sizeGiB int) error {
	if budget.OtherGiB+sizeGiB > budget.QuotaGiB {
		return ErrVolumeQuotaExceeded
	}
	return nil
}

// Resize は、容量を増やす。減らすのは 400。同じ値は何も変えない(PaaS の送り直しで失敗にしないため)。
// 削除中なら ErrVolumeDeleting か ErrTenantDeleting、増やしている途中なら ErrVolumeResizing、上限を超えれば ErrVolumeQuotaExceeded。
func (volume *Volume) Resize(raw *int, budget VolumeBudget, maxGiB int, now time.Time) error {
	list := &rule.Problems{}
	size := volumeSize(list, raw, maxGiB)
	if err := list.Err(); err != nil {
		return err
	}
	if volume.record.DeleteRequestedAt != nil {
		return ErrVolumeDeleting
	}
	if volume.record.TenantDeleting {
		return rule.ErrTenantDeleting
	}
	// workspace の大きさと寿命は、パイプラインが決める
	if volume.record.Workspace {
		return ErrVolumeInUse
	}
	switch {
	case size < volume.record.SizeGiB:
		return rule.NewInputError("size_gib", fmt.Sprintf("減らせません(今は %d)", volume.record.SizeGiB))
	case size == volume.record.SizeGiB:
		return nil
	case volume.Status() == VolumeResizing:
		return ErrVolumeResizing
	}
	if err := budget.Admit(size); err != nil {
		return err
	}
	volume.record.SizeGiB = size
	volume.record.UpdatedAt = now.UTC().Truncate(time.Microsecond)
	return nil
}

// RequestDelete は、削除を受け付けた印を付ける。削除中にもう一度呼ばれても、最初の時刻を残す。
// マウントしている Workload があれば ErrVolumeInUse(Tenant が削除中なら、中身はまとめて消えるので断らない)。
func (volume *Volume) RequestDelete(now time.Time) error {
	if volume.record.DeleteRequestedAt != nil {
		return nil
	}
	// 終わったパイプラインの workspace は、もう消える途中
	if volume.record.Released {
		return nil
	}
	if (len(volume.record.MountedBy) > 0 || volume.record.Workspace) && !volume.record.TenantDeleting {
		return ErrVolumeInUse
	}
	stamp := now.UTC().Truncate(time.Microsecond)
	volume.record.DeleteRequestedAt = &stamp
	volume.record.UpdatedAt = stamp
	return nil
}
