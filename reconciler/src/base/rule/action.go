// Package rule は、reconciler のどの機能でも同じ意味で使う、小さな決まりを持つ。
package rule

import "context"

// Action は、DB の1つの行(Workload、Volume、Route)に対して、この回に行うこと。
type Action int

const (
	// ActionSkip は、何もしない。
	ActionSkip Action = iota
	// ActionApply は、Kubernetes にあるべき姿を作る(違えば置き換える)。
	ActionApply
	// ActionDelete は、Kubernetes から消す。
	ActionDelete
)

// CreateGuard は、Kubernetes に新しく作る直前と、Deployment を置き換える直前に、まだ続けてよいかを確かめる関数。
// 行が消えていないか、削除中でないか、あるべき状態(generation)が、判断に使った行のままかを見る。
// 一覧を読んだ後に行が消えても、持ち主の無い Deployment を作らず、巻き戻された後に、捨てた版へ置き換えないようにするため。
type CreateGuard func(ctx context.Context) (bool, error)
