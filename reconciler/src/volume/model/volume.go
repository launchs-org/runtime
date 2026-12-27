// Package model は、Volume の、反映するべき値と決まりを持つ。
package model

import (
	"github.com/launchs-org/reconciler/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Volume は、反映するべき Volume。
type Volume struct {
	ID              sharedmodel.VolumeID
	TenantID        sharedmodel.TenantID
	Name            string
	SizeGiB         int
	Shared          bool // 複数の Instance から読み書きする(ReadWriteMany)
	DeleteRequested bool
	Released        bool // 終わったパイプラインの workspace。削除の受け付けが無くても消す
	TenantReady     bool
	TenantDeleting  bool
}

// Namespace は、Volume がある namespace 名を返す。
func (volume Volume) Namespace() string {
	return volume.TenantID.Namespace()
}

// Action は、この Volume にこの回に行うことを決める。Workload と同じ決まり
// (Tenant の削除中は何もしない。削除は Tenant が ready でなくても行う)。
func (volume Volume) Action() rule.Action {
	switch {
	case volume.TenantDeleting:
		return rule.ActionSkip
	case volume.DeleteRequested, volume.Released:
		return rule.ActionDelete
	case !volume.TenantReady:
		return rule.ActionSkip
	default:
		return rule.ActionApply
	}
}
