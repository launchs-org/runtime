// Package model は、Workload の鍵 の値と、状態の判断を持つ。
package model

import (
	"strconv"

	sharedmodel "github.com/launchs-org/shared/model"
)

// StaleKey は、使えるままになっている、今の版ではない版の Workload の鍵。
// その版の Instance が無くなっていれば、もう使う人がいないので、使えなくする。
type StaleKey struct {
	ID          string
	WorkloadID  sharedmodel.WorkloadID
	TenantID    sharedmodel.TenantID
	SpecVersion int
}

// MadeFor は、ラベルの付いた Instance が、この鍵の版のものかを返す(その Instance は、この鍵を使っている)。
// どの Workload のものかは見ない。読むときに、その Workload のものだけに絞ってあること。
func (key StaleKey) MadeFor(labels map[string]string) bool {
	return labels[sharedmodel.LabelSpecVersion] == strconv.Itoa(key.SpecVersion)
}
