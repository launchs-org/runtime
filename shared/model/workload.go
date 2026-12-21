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

// DefaultStopGraceSeconds は、止めるときに待つ秒数の既定値(Spec の stop_grace_seconds を省いたとき)。
const DefaultStopGraceSeconds = 30
