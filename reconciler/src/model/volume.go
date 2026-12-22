package model

import sharedmodel "github.com/launchs-org/shared/model"

// Volume は、反映するべき Volume。
type Volume struct {
	ID              sharedmodel.VolumeID
	TenantID        sharedmodel.TenantID
	Name            string
	SizeGiB         int
	Shared          bool // 複数の Instance から読み書きする(ReadWriteMany)
	DeleteRequested bool
	TenantReady     bool
	TenantDeleting  bool
}

// Namespace は、Volume がある namespace 名を返す。
func (volume Volume) Namespace() string {
	return volume.TenantID.Namespace()
}

// Action は、この Volume にこの回に行うことを決める。Workload と同じ決まり
// (Tenant の削除中は何もしない。削除は Tenant が ready でなくても行う)。
func (volume Volume) Action() WorkloadAction {
	switch {
	case volume.TenantDeleting:
		return WorkloadSkip
	case volume.DeleteRequested:
		return WorkloadDelete
	case !volume.TenantReady:
		return WorkloadSkip
	default:
		return WorkloadApply
	}
}
