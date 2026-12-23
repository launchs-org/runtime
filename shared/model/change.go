package model

// ChangeKind は、変わったものの種類(実行基盤の用語。Kubernetes の種類ではない)。
type ChangeKind string

// 変わったものの種類。
const (
	ChangeTenant   ChangeKind = "tenant"
	ChangeWorkload ChangeKind = "workload"
	ChangeVolume   ChangeKind = "volume"
	ChangeRoute    ChangeKind = "route"
)

// Change は、「これを見直して」という印。何が起きたかは持たない。
// 出来事を持つと、受け取り損ねたときに今の状態とずれたままになる。見直す相手だけなら、いつ、何度見直しても、同じ結果になる。
type Change struct {
	Kind ChangeKind
	ID   string // DB の行の ID
}
