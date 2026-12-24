// Package rule は、watcher のどの機能でも同じ意味で使う、小さな決まりを持つ。
package rule

// Action は、DB の1つの行(Workload、Volume、Route など)に対して、この回に行うこと。
type Action int

const (
	// ActionSkip は、何もしない。
	ActionSkip Action = iota
	// ActionObserve は、Kubernetes を見て、状態を DB に書く。
	ActionObserve
	// ActionFinishDelete は、削除を受け付けたものが消え終わったかを見て、消えていれば行を消す。
	ActionFinishDelete
)
