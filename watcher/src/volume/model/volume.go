// Package model は、Volume の値と、状態の判断を持つ。
package model

import (
	"github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/base/rule"
)

// Volume の status の値は、runner と同じ意味で使う。
const (
	// VolumeCreating は、まだ使えない。
	VolumeCreating = "creating"
	// VolumeReady は、使える。
	VolumeReady = "ready"
	// VolumeResizing は、容量を増やしている。
	VolumeResizing = "resizing"
)

// PVC が使えないときの reason。
const (
	claimLost        = "Volume のディスクが失われました"
	claimTerminating = "Volume のディスクを消している途中です"
	claimForeign     = "同じ名前の別の PVC があるので使えません"
)

// Volume は、DB の Volume のうち、watcher が判断するのに要るもの。
type Volume struct {
	ID              model.VolumeID
	TenantID        model.TenantID
	Name            string
	SizeGiB         int
	DeleteRequested bool
	Released        bool // 終わったパイプラインの workspace。reconciler が消すので、消え終わったら行も消す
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
func (volume Volume) Action() rule.Action {
	switch {
	case volume.TenantDeleting:
		return rule.ActionSkip
	case volume.DeleteRequested, volume.Released:
		return rule.ActionFinishDelete
	default:
		return rule.ActionObserve
	}
}

// VolumeObservation は、Kubernetes にある Volume の PVC の様子。
type VolumeObservation struct {
	Found        bool // この Volume の PVC がある
	Foreign      bool // 同じ名前の、この Volume のものではない PVC がある
	Terminating  bool // 消している途中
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

// Judge は、Volume の状態を判断する。PVC がまだ一度も無ければ、書くことが無いので false。
//
// Pending の PVC も使える(ready)とみなす。最初にマウントする Pod ができるまで、ディスクを作らないストレージがあるため。
// このときは、ディスクがまだ無いので、容量は size_gib のとおりになるとみなす(できた後で小さければ resizing)。
// Bound なら実際の容量が size_gib より小さい間は resizing。
func (observation VolumeObservation) Judge(volume Volume) (VolumeState, bool) {
	switch {
	case observation.Foreign:
		return unusable(claimForeign, volume.SizeGiB), true
	case !observation.Found && volume.Status == nil:
		return VolumeState{}, false
	case !observation.Found:
		// 前は使えたのに無くなった。reconciler が作り直すまで使えない
		return VolumeState{Status: VolumeCreating, ObservedSizeGiB: volume.SizeGiB}, true
	case observation.Lost:
		return unusable(claimLost, observation.RequestedGiB), true
	case observation.Terminating:
		return unusable(claimTerminating, observation.RequestedGiB), true
	}
	state := VolumeState{Status: VolumeReady, ObservedSizeGiB: volume.SizeGiB}
	if observation.Bound && observation.CapacityGiB > 0 && observation.CapacityGiB < volume.SizeGiB {
		state.Status, state.ObservedSizeGiB = VolumeResizing, observation.CapacityGiB
		if observation.ResizeError != "" {
			state.Reason = &observation.ResizeError
		}
	}
	return state, true
}

// unusable は、理由のある、使えない状態を返す。
func unusable(reason string, size int) VolumeState {
	return VolumeState{Status: VolumeCreating, Reason: &reason, ObservedSizeGiB: size}
}

// Matches は、DB にある状態が、判断した状態と同じかを返す。
func (volume Volume) Matches(state VolumeState) bool {
	sameReason := (volume.Reason == nil) == (state.Reason == nil) && (volume.Reason == nil || *volume.Reason == *state.Reason)
	return volume.Status != nil && *volume.Status == state.Status && sameReason &&
		volume.ObservedSizeGiB != nil && *volume.ObservedSizeGiB == state.ObservedSizeGiB
}
