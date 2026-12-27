package model

import "github.com/launchs-org/runner/base/rule"

// TenantRoom は、Workload を作れるかの判断に要る、Tenant の様子。
type TenantRoom struct {
	Deleting     bool // 削除を受け付けた
	MaxWorkloads int  // 上限(quota.workloads)
	MaxVolumeGiB int  // 上限(quota.volume_gib)。workspace を作るときに使う
}

// Admit は、この Tenant の中に Workload をもう1つ作ってよいかを決める。
// existing は、今ある Workload の数(削除中も、消え終わるまで数える。Kubernetes ではまだ動いているため)。
// 削除中の Tenant には作れず(ErrTenantDeleting)、上限に達していれば ErrQuotaExceeded。
func (room TenantRoom) Admit(existing int) error {
	if room.Deleting {
		return rule.ErrTenantDeleting
	}
	if existing >= room.MaxWorkloads {
		return ErrQuotaExceeded
	}
	return nil
}

// AdmitSteps は、この Tenant の中に、パイプラインの step を adding 個まとめて作ってよいかを決める。existing の数え方は Admit と同じ。
func (room TenantRoom) AdmitSteps(existing, adding int) error {
	// 最後の1つが入るなら、全部入る
	return room.Admit(existing + adding - 1)
}

// AdmitWorkspace は、sizeGiB の workspace を作ってよいかを決める。used は、今ある Volume の容量の合計。
func (room TenantRoom) AdmitWorkspace(used, sizeGiB int) error {
	if used+sizeGiB > room.MaxVolumeGiB {
		return ErrWorkspaceQuotaExceeded
	}
	return nil
}
