package service

import (
	"log/slog"
	"sync"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/history/model"
)

// maxPendingExits は、DB に書けない間に溜めておく終了の数の上限。超えた分は捨てる(メモリを使い切らないため)。
const maxPendingExits = 10000

// ChangeSink は、見直すものを受け取る相手(shared/service の Queue)。
type ChangeSink interface {
	Add(change sharedmodel.Change)
}

// ExitQueue は、終わった Instance を、DB に書けるまで持つ。
// 入れるのは、基盤の変化を実行基盤の言葉に直す所(Kubernetes なら cluster)。基盤を替えても、ここから先は変わらない。
type ExitQueue struct {
	sink    ChangeSink // 終了が集まったことを知らせる相手
	mutex   sync.Mutex
	pending map[model.InstanceExitKey]model.InstanceExit
}

// NewExitQueue は ExitQueue を作る。終了を足すたびに、sink に知らせる。
func NewExitQueue(sink ChangeSink) *ExitQueue {
	return &ExitQueue{sink: sink, pending: map[model.InstanceExitKey]model.InstanceExit{}}
}

// Add は、終了を1つ足す。同じ終了は1つにまとめる。
func (queue *ExitQueue) Add(exit model.InstanceExit) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	if len(queue.pending) >= maxPendingExits {
		slog.Warn("終わった Instance の記録が溜まりすぎたので捨てます", "workload_id", exit.WorkloadID.String(), "instance", exit.Instance)
		return
	}
	queue.pending[exit.Key()] = exit
	queue.sink.Add(sharedmodel.Change{Kind: sharedmodel.ChangeWorkload, ID: exit.WorkloadID.String()})
}

// Pending は、まだ DB に書いていない終了を、limit 件まで返す。書けたものは Done で除く。
func (queue *ExitQueue) Pending(limit int) []model.InstanceExit {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	exits := make([]model.InstanceExit, 0, min(limit, len(queue.pending)))
	for _, exit := range queue.pending {
		if len(exits) == limit {
			break
		}
		exits = append(exits, exit)
	}
	return exits
}

// Done は、DB に書けた終了を除く。
func (queue *ExitQueue) Done(exit model.InstanceExit) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	delete(queue.pending, exit.Key())
}
