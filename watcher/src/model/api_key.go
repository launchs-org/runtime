package model

import sharedmodel "github.com/launchs-org/shared/model"

// StaleKey は、使えるままになっている、今の版ではない版の Workload の鍵。
// その版の Instance が無くなっていれば、もう使う人がいないので、使えなくする。
type StaleKey struct {
	ID          string
	WorkloadID  sharedmodel.WorkloadID
	TenantID    sharedmodel.TenantID
	SpecVersion int
}
