package service

import (
	"sync"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TenantResults は、同じ回の中で、Tenant の反映が失敗した Tenant を覚える。
// TenantStep が書き、WorkloadStep が読む。Tenant の反映(namespace、上限、通信の制限)が終わっていない Tenant の中に、
// Workload を作ると、通信の制限が無いまま Pod が動いてしまうので、その回は Workload を反映しない。
// shared/service の Loop は Step の間で値を渡さないので、Step どうしの受け渡しは、この部品を両方に渡して行う。
type TenantResults struct {
	mutex  sync.Mutex
	failed map[sharedmodel.TenantID]bool
	all    bool // Tenant の一覧を読めなかった(どの Tenant が失敗かも分からない)
}

// NewTenantResults は、空の TenantResults を作る。
func NewTenantResults() *TenantResults {
	return &TenantResults{failed: map[sharedmodel.TenantID]bool{}}
}

// Reset は、前の回の結果を捨てる。TenantStep が、回の最初に呼ぶ。
func (results *TenantResults) Reset() {
	results.mutex.Lock()
	defer results.mutex.Unlock()
	results.failed = map[sharedmodel.TenantID]bool{}
	results.all = false
}

// Fail は、Tenant の反映が失敗したことを覚える。
func (results *TenantResults) Fail(id sharedmodel.TenantID) {
	results.mutex.Lock()
	defer results.mutex.Unlock()
	results.failed[id] = true
}

// FailAll は、Tenant の一覧を読めなかったことを覚える。この回は、どの Tenant も反映済みとみなせない。
func (results *TenantResults) FailAll() {
	results.mutex.Lock()
	defer results.mutex.Unlock()
	results.all = true
}

// Failed は、この回に、Tenant の反映が済んでいないかを返す。
func (results *TenantResults) Failed(id sharedmodel.TenantID) bool {
	results.mutex.Lock()
	defer results.mutex.Unlock()
	return results.all || results.failed[id]
}
