package model

import (
	"time"

	"github.com/launchs-org/shared/model"
)

// Workload の status の値は、runner と同じ意味で使うので、shared/model にある。
const (
	// WorkloadProgressing は、台数がそろうのを待っている。
	WorkloadProgressing = model.WorkloadStatusProgressing
	// WorkloadRunning は、全台が今の版で使える状態。
	WorkloadRunning = model.WorkloadStatusRunning
	// WorkloadDegraded は、失敗している(時間切れ、待っても直らない理由、反映の後に足りない状態が続いた)。
	WorkloadDegraded = model.WorkloadStatusDegraded
	// WorkloadStopped は、count が 0 で、Pod が残っていない。
	WorkloadStopped = model.WorkloadStatusStopped
)

// WorkloadAction は、1つの Workload に対して、この回に行うこと。
type WorkloadAction int

const (
	// WorkloadSkip は、何もしない。
	WorkloadSkip WorkloadAction = iota
	// WorkloadObserve は、Kubernetes を見て、状態を DB に書く。
	WorkloadObserve
	// WorkloadFinishDelete は、削除を受け付けた Workload が消え終わったかを見て、消えていれば行を消す。
	WorkloadFinishDelete
)

// Reason は、状態の理由(workloads.reasons の1項目)。message は code から決まる決まった日本語で、Kubernetes の自由文は入れない。
type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ReadinessCheck は、実際に使う readiness の、起動の遅れを判断するための項目。確かめない Workload は nil。
type ReadinessCheck struct {
	InitialDelaySeconds int
	PeriodSeconds       int
	FailureThreshold    int
}

// Workload は、DB に書かれた Workload のうち、watcher が状態を判断するのに要るもの。
type Workload struct {
	ID                  model.WorkloadID
	TenantID            model.TenantID
	Name                string
	Count               int   // あるべき台数
	SpecVersion         int   // 今動かすべき版
	RestartGeneration   int   // 再起動を指示した回数。Pod の注釈と同じなら、入れ替わった Pod
	Generation          int64 // あるべき状態を変えた回数。判断に使った行のものを、observed_generation に書く
	DeleteRequested     bool
	TenantDeleting      bool
	TenantReady         bool            // Tenant が ready。ready になるまでは、時間を測り始めない
	DeployTimeoutSecs   int             // 今の版の deploy_timeout_seconds(下限より短ければ、判断のときに下限とみなす)
	Readiness           *ReadinessCheck // 今の版で実際に使う readiness。確かめないときは nil
	Status              *string         // 今 DB にある状態。NULL はまだ一度も見ていない
	Reasons             []Reason        // 今 DB にある理由
	ObservedSpecVersion *int
	ObservedGeneration  *int64
	SettledGeneration   *int64     // 全台そろって running か stopped にしたときの generation。generation と違えば反映の途中
	UnreadySince        *time.Time // 今のあるべき状態になっていない時間の始まり
	ReadyCount          *int
}

// Namespace は Workload がある namespace 名を返す。
func (workload Workload) Namespace() string {
	return workload.TenantID.Namespace()
}

// Action は、この Workload にこの回に行うことを決める。
// Tenant が削除中なら何もしない。namespace ごと消え、行も Tenant の行と一緒に CASCADE で消えるため。
func (workload Workload) Action() WorkloadAction {
	switch {
	case workload.TenantDeleting:
		return WorkloadSkip
	case workload.DeleteRequested:
		return WorkloadFinishDelete
	default:
		return WorkloadObserve
	}
}

// settled は、反映が終わった後(settled_generation が generation と同じ)かを返す。
// 違えば反映の途中。degraded の行でも、どちらかが DB の列だけで決まり、watcher が再起動しても同じ判断になる。
func (workload Workload) settled() bool {
	return workload.SettledGeneration != nil && *workload.SettledGeneration == workload.Generation
}

// sameGeneration は、DB にある状態が、今の generation を見て判断したものかを返す。
func (workload Workload) sameGeneration() bool {
	return workload.ObservedGeneration != nil && *workload.ObservedGeneration == workload.Generation
}
