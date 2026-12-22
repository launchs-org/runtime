package model

import "github.com/launchs-org/shared/model"

// Workload の status の値は、runner と同じ意味で使うので、shared/model にある。
const (
	// WorkloadProgressing は、台数がそろうのを待っている。
	WorkloadProgressing = model.WorkloadStatusProgressing
	// WorkloadRunning は、全台が今の版で使える状態。
	WorkloadRunning = model.WorkloadStatusRunning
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

// Workload は、DB に書かれた Workload のうち、watcher が状態を判断するのに要るもの。
type Workload struct {
	ID                  model.WorkloadID
	TenantID            model.TenantID
	Name                string
	Count               int   // あるべき台数
	SpecVersion         int   // 今動かすべき版
	Generation          int64 // あるべき状態を変えた回数。判断に使った行のものを、observed_generation に書く
	DeleteRequested     bool
	TenantDeleting      bool
	Status              *string // 今 DB にある状態。NULL はまだ一度も見ていない
	ReasonsEmpty        bool    // 今 DB にある reasons が空の配列
	ObservedSpecVersion *int
	ObservedGeneration  *int64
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

// WorkloadState は、Kubernetes を見て判断した Workload の状態。DB の状態の列に、まとめて書く。
type WorkloadState struct {
	Status              string
	ReadyCount          int
	ObservedSpecVersion *int  // 全台への反映が終わった版。終わっていなければ、今 DB にある値のまま
	ObservedGeneration  int64 // 判断に使った行を読んだときの generation
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。同じなら書かない(同じ値を書き続けて、DB に無駄な負荷をかけないため)。
func (workload Workload) Matches(state WorkloadState) bool {
	if workload.Status == nil || *workload.Status != state.Status || !workload.ReasonsEmpty {
		return false
	}
	if workload.ReadyCount == nil || *workload.ReadyCount != state.ReadyCount {
		return false
	}
	if workload.ObservedGeneration == nil || *workload.ObservedGeneration != state.ObservedGeneration {
		return false
	}
	if (workload.ObservedSpecVersion == nil) != (state.ObservedSpecVersion == nil) {
		return false
	}
	return state.ObservedSpecVersion == nil || *workload.ObservedSpecVersion == *state.ObservedSpecVersion
}

// WorkloadObservation は、Kubernetes にある Workload のものの様子(Deployment と Instance から読んだ数)。
type WorkloadObservation struct {
	DeploymentFound     bool // この Workload の Deployment がある(持ち主の違うものは、読む側が失敗にする)
	Generation          int64
	ObservedGeneration  int64 // Deployment の controller が見た世代。Generation に追いつくまでは、status の数が古い
	SpecReplicas        int
	TemplateSpecVersion int // Pod のひな形の版。読めなければ 0
	Replicas            int // status の、全体の数
	UpdatedReplicas     int
	AvailableReplicas   int
	InstanceCount       int // Instance の数。消えている途中のものを含み、終わったもの(失敗、成功)は含まない
	ReadyInstanceCount  int // 準備ができている Instance の数。消えている途中のものは含まない
}

// Judge は、様子から Workload の状態を判断する(段階 2。degraded と理由は段階 3)。
//
//   - stopped: count が 0 で、消えている途中のものも含めて Instance が1つも残っていない。
//     Deployment があれば replicas も 0 で、Deployment の controller がその世代を見ていて、Pod のひな形が今の版のとき。
//     まだ replicas が残っていたり、controller が古い世代を見ていたりすると、Pod がこれから作られるため
//   - running: Deployment の controller が最新の世代を見ていて、Pod のひな形が今の版で、replicas が count で、
//     更新済み、使える、全体の数がすべて count
//   - それ以外: progressing(作っている途中、台数がそろうのを待っている、更新中)
//
// 全台への反映が終わった(running か stopped の)ときだけ、observed_spec_version を今の版にする。
func (observation WorkloadObservation) Judge(workload Workload) WorkloadState {
	state := WorkloadState{
		Status: WorkloadProgressing, ReadyCount: observation.ReadyInstanceCount,
		ObservedSpecVersion: workload.ObservedSpecVersion, ObservedGeneration: workload.Generation,
	}
	switch {
	case observation.stopped(workload):
		state.Status = WorkloadStopped
	case observation.running(workload):
		state.Status = WorkloadRunning
	default:
		return state
	}
	version := workload.SpecVersion
	state.ObservedSpecVersion = &version
	return state
}

// stopped は、止まり終わっているかを返す。
func (observation WorkloadObservation) stopped(workload Workload) bool {
	if workload.Count != 0 || observation.InstanceCount != 0 {
		return false
	}
	if !observation.DeploymentFound {
		return true
	}
	// Pod のひな形が今の版になるまでは止まり終わりとしない(0 台に変えると同時に版も変えたとき、古い版のひな形のまま
	// stopped と見て、反映済みの版を今の版にしてしまわないため)
	return observation.SpecReplicas == 0 && observation.ObservedGeneration >= observation.Generation &&
		observation.TemplateSpecVersion == workload.SpecVersion
}

// running は、全台が今の版で使える状態かを返す。
func (observation WorkloadObservation) running(workload Workload) bool {
	if !observation.DeploymentFound || workload.Count == 0 || observation.ObservedGeneration < observation.Generation {
		return false
	}
	return observation.TemplateSpecVersion == workload.SpecVersion && observation.SpecReplicas == workload.Count &&
		observation.UpdatedReplicas == workload.Count && observation.AvailableReplicas == workload.Count && observation.Replicas == workload.Count
}
