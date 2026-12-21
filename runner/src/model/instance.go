package model

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrClusterUnavailable は、Kubernetes に問い合わせられないことを表す(API では 503 cluster_unavailable)。
var ErrClusterUnavailable = errors.New("Kubernetes に接続できません")

// InstanceState は、Instance(動いている1つ)の状態。
type InstanceState string

const (
	// InstanceStarting は、起動の途中(まだ準備ができていない)。
	InstanceStarting InstanceState = "starting"
	// InstanceRunning は、動いていて、準備ができている。
	InstanceRunning InstanceState = "running"
	// InstanceFailed は、起動に失敗しているか、落ちている。
	InstanceFailed InstanceState = "failed"
	// InstanceTerminated は、終わったか、消えている途中。
	InstanceTerminated InstanceState = "terminated"
)

// isFailedWaitingReason は、コンテナの待ちの理由が、失敗とみなすものかを返す。
// 待っても直らないものと、やり直し続けているものを含む(ImagePullBackOff は一時的なこともあるが、利用者には失敗に見える)。
func isFailedWaitingReason(reason string) bool {
	switch reason {
	case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "InvalidImageName",
		"CreateContainerConfigError", "CreateContainerError", "RunContainerError":
		return true
	}
	return false
}

// Termination は、コンテナが前に終わったときの記録。
type Termination struct {
	Reason   string
	ExitCode int
}

// InstancePhase は、Instance の段階。Kubernetes の Pod の phase を、cluster が翻訳したもの。
// 文字列のまま持ち回ると、Kubernetes の言葉が model に入り込むため、専用の型にする。
type InstancePhase string

const (
	// PhasePending は、まだ起動していない。
	PhasePending InstancePhase = "pending"
	// PhaseRunning は、動いている(準備ができているとは限らない)。
	PhaseRunning InstancePhase = "running"
	// PhaseSucceeded は、正常に終わった。
	PhaseSucceeded InstancePhase = "succeeded"
	// PhaseFailed は、異常で終わった。
	PhaseFailed InstancePhase = "failed"
	// PhaseUnknown は、分からない。
	PhaseUnknown InstancePhase = "unknown"
)

// InstanceObservation は、Kubernetes の Pod から読み取った Instance の事実。
// cluster が Kubernetes の型から作り、状態の判断は model が行う(Kubernetes の型を model に持ち込まないため)。
type InstanceObservation struct {
	Name             string
	SpecVersion      int
	Deleting         bool // 消えている途中(deletionTimestamp がある)
	Phase            InstancePhase
	ContainerRunning bool
	Ready            bool
	WaitingReason    string       // コンテナの待ちの理由。無ければ空
	Termination      *Termination // 一番新しい終了の記録(今終わっていればそれ、無ければ前回のもの)。無ければ nil
	Restarts         int
	StartedAt        *time.Time
}

// Instance は、実際に動いている1つ。DB には持たず、Kubernetes から読む。
type Instance struct {
	ID          string
	SpecVersion int
	State       InstanceState
	Restarts    int
	StartedAt   *time.Time
	LastError   *string
}

// NewInstance は、Pod の事実(InstanceObservation)から Instance を作る。
func NewInstance(pod InstanceObservation) Instance {
	return Instance{
		ID: pod.Name, SpecVersion: pod.SpecVersion, State: judgeState(pod),
		Restarts: pod.Restarts, StartedAt: pod.StartedAt, LastError: describeLastError(pod),
	}
}

// judgeState は、Pod の事実から Instance の状態を決める。消えている途中と終わったものを先に見る。
func judgeState(pod InstanceObservation) InstanceState {
	switch {
	case pod.Deleting || pod.Phase == PhaseSucceeded:
		return InstanceTerminated
	case pod.Phase == PhaseFailed || isFailedWaitingReason(pod.WaitingReason):
		return InstanceFailed
	case pod.ContainerRunning && pod.Ready:
		return InstanceRunning
	default:
		return InstanceStarting
	}
}

// describeLastError は、失敗とみなす待ちの理由と、一番新しい終了の理由と終了コードを、1つの文にする。無ければ nil。
// ContainerCreating のような正常な待ちは入れない(エラーではないため)。
// Kubernetes が返す自由文(message)は、環境の情報(ノード名やアドレス)が混ざることがあるので入れない。
func describeLastError(pod InstanceObservation) *string {
	var parts []string
	if isFailedWaitingReason(pod.WaitingReason) {
		parts = append(parts, pod.WaitingReason)
	}
	if last := pod.Termination; last != nil {
		reason := last.Reason
		if reason == "" {
			reason = "終了"
		}
		parts = append(parts, fmt.Sprintf("直近の終了: %s(終了コード %d)", reason, last.ExitCode))
	}
	if len(parts) == 0 {
		return nil
	}
	text := strings.Join(parts, "、")
	return &text
}
