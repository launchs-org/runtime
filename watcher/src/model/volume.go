package model

import "github.com/launchs-org/shared/model"

// Volume の status の値は、runner と同じ意味で使う。
const (
	// VolumeCreating は、まだ使えない。
	VolumeCreating = "creating"
	// VolumeReady は、使える。
	VolumeReady = "ready"
	// VolumeResizing は、容量を増やしている。
	VolumeResizing = "resizing"
)

// claimLost は、PVC がもとのディスクを失ったときの reason。
const claimLost = "Volume のディスクが失われました"

// Volume は、DB の Volume のうち、watcher が判断するのに要るもの。
type Volume struct {
	ID              model.VolumeID
	TenantID        model.TenantID
	Name            string
	SizeGiB         int
	DeleteRequested bool
	TenantDeleting  bool
	Status          *string
	Reason          *string
	ObservedSizeGiB *int
}

// Namespace は、Volume がある namespace 名を返す。
func (volume Volume) Namespace() string {
	return volume.TenantID.Namespace()
}

// Action は、この Volume にこの回に行うことを決める。
func (volume Volume) Action() WorkloadAction {
	switch {
	case volume.TenantDeleting:
		return WorkloadSkip
	case volume.DeleteRequested:
		return WorkloadFinishDelete
	default:
		return WorkloadObserve
	}
}

// ClaimObservation は、Kubernetes にある Volume の PVC の様子。
type ClaimObservation struct {
	Found        bool
	Bound        bool
	Lost         bool
	RequestedGiB int    // PVC が要求している容量
	CapacityGiB  int    // 実際にある容量。まだ無ければ 0
	ResizeError  string // 容量を増やすのを断られた理由
}

// VolumeState は、判断した Volume の状態。
type VolumeState struct {
	Status          string
	Reason          *string
	ObservedSizeGiB int
}

// Judge は、Volume の状態を判断する。PVC がまだ無ければ、書くことが無いので false。
//
// Pending の PVC も使える(ready)とみなす。最初にマウントする Pod ができるまで、ディスクを作らないストレージがあるため。
// 容量は、Bound なら実際の容量、まだなら要求の大きさ。size_gib より小さい間は resizing。
func (observation ClaimObservation) Judge(volume Volume) (VolumeState, bool) {
	if !observation.Found {
		return VolumeState{}, false
	}
	state := VolumeState{Status: VolumeReady, ObservedSizeGiB: observation.RequestedGiB}
	if observation.Bound && observation.CapacityGiB > 0 {
		state.ObservedSizeGiB = observation.CapacityGiB
	}
	if state.ObservedSizeGiB < volume.SizeGiB {
		state.Status = VolumeResizing
		if observation.ResizeError != "" {
			state.Reason = &observation.ResizeError
		}
	}
	if observation.Lost {
		lost := claimLost
		state.Status, state.Reason = VolumeCreating, &lost
	}
	return state, true
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。
func (volume Volume) Matches(state VolumeState) bool {
	sameReason := (volume.Reason == nil) == (state.Reason == nil) && (volume.Reason == nil || *volume.Reason == *state.Reason)
	return volume.Status != nil && *volume.Status == state.Status && sameReason &&
		volume.ObservedSizeGiB != nil && *volume.ObservedSizeGiB == state.ObservedSizeGiB
}
