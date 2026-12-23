package model

import "github.com/launchs-org/runner/base/rule"

// TenantRoom は、Workload を作れるかの判断に要る、Tenant の様子。
type TenantRoom struct {
	Deleting     bool // 削除を受け付けた
	MaxWorkloads int  // 上限(quota.workloads)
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
