package model

// WorkloadID は Workload の ID(UUID v7 の文字列)。runner が発行する。
type WorkloadID string

// String は ID の文字列を返す。
func (id WorkloadID) String() string {
	return string(id)
}

// WorkloadType は Workload の種類。
type WorkloadType string

const (
	// WorkloadTypeLongRunning は、動かし続ける Workload(Deployment で動かす)。
	WorkloadTypeLongRunning WorkloadType = "long_running"
	// WorkloadTypeJob は、1回実行して終わる Workload(Job で動かす。段階 4 で作る)。
	WorkloadTypeJob WorkloadType = "job"
)

// Workload の status 列に書く値(watcher が書く)。削除中(deleting)は、status ではなく delete_requested_at で表す。
const (
	// WorkloadStatusProgressing は、台数がそろうのを待っている。
	WorkloadStatusProgressing = "progressing"
	// WorkloadStatusRunning は、全台が今の版で使える状態。
	WorkloadStatusRunning = "running"
	// WorkloadStatusDegraded は、失敗している(段階 3 で判断する)。
	WorkloadStatusDegraded = "degraded"
	// WorkloadStatusStopped は、count が 0 で、Pod が残っていない。
	WorkloadStatusStopped = "stopped"
)

// OwnedBy は、Kubernetes のものの印(ラベル)が、実行基盤が作った、この Workload のものを示すかを返す。
// 自分のものとは、managed-by と workload-id の両方が合うもの。同じ名前でも、合わないものは、
// 他の誰かのものなので、触らず、消えたものとして扱わない。reconciler、watcher、runner が同じ判定を使う。
func (id WorkloadID) OwnedBy(labels map[string]string) bool {
	return labels[LabelManagedBy] == ManagedByValue && labels[LabelWorkloadID] == id.String()
}
