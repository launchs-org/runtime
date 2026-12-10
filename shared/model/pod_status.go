package model

import "time"

// Pod の起動状態。DB の pod_state カラムに保存する値。
const (
	PodStateUnknown  = "unknown"  // まだ watcher が確認していない
	PodStateStarting = "starting" // 準備できた Pod が指定数に足りない(起動中)
	PodStateRunning  = "running"  // 指定数の Pod が準備できている
	PodStateStopping = "stopping" // 0 にしたが、まだ Pod が残っている
	PodStateStopped  = "stopped"  // 0 にして、Pod が無くなった
	PodStateFailed   = "failed"   // 起動に失敗している Pod がある(理由は Reason)
	PodStateMissing  = "missing"  // クラスタに対応する Deployment が無い
)

// PodStatus は watcher が確認した Pod の起動状態。
// Deployment に埋め込み、DB では pod_ で始まるカラムに保存する。
// watcher は起動時に全件を書き、その後は変わったときだけ書く。数秒遅れることがある。
type PodStatus struct {
	Ready     int32      `json:"ready" gorm:"not null;default:0"`             // 準備できた(通信を受けられる)Pod の数
	State     string     `json:"state" gorm:"not null;default:'unknown'"`     // PodState で始まる定数のどれか
	Reason    string     `json:"reason,omitempty" gorm:"not null;default:''"` // failed や missing の理由(例: ImagePullBackOff)
	CheckedAt *time.Time `json:"checkedAt,omitempty"`                         // watcher が記録した日時(未確認なら無し)
}

// SameAs は Pod の起動状態が同じかを返す。記録した日時は比べない。
// watcher はこれで変わったかを判断し、変わっていなければ DB に書かない。
func (status PodStatus) SameAs(other PodStatus) bool {
	return status.Ready == other.Ready && status.State == other.State && status.Reason == other.Reason
}

// PodObservation は watcher がクラスタで見た生の情報。状態の判定は ObservePods が行う。
type PodObservation struct {
	Found         bool   // 対応する Deployment があったか
	Ready         int32  // 準備できた Pod の数
	Total         int32  // Pod の数(終了中も含む)
	FailureReason string // 起動に失敗している Pod があればその理由(無ければ空)
}

// ObservePods はクラスタで見た情報から Pod の起動状態を決めて、自分に記録する。
// 判定には自分の Replicas(指定したレプリカ数)を使う。
func (deployment *Deployment) ObservePods(observation PodObservation, checkedAt time.Time) {
	status := PodStatus{Ready: observation.Ready, CheckedAt: &checkedAt}

	switch {
	case !observation.Found:
		// 作成直後のずれや、クラスタ側で手で消された場合に起きる
		status.Ready = 0
		status.State = PodStateMissing
		status.Reason = "DeploymentNotFound"
	case observation.FailureReason != "":
		// 一部の Pod が動いていても、失敗があれば気づけるように failed を優先する
		status.State = PodStateFailed
		status.Reason = observation.FailureReason
	case deployment.Replicas == 0 && observation.Total > 0:
		status.State = PodStateStopping
	case deployment.Replicas == 0:
		status.State = PodStateStopped
	case observation.Ready >= deployment.Replicas:
		// 減らした直後は指定数より多いことがあるので、以上で判定する
		status.State = PodStateRunning
	default:
		status.State = PodStateStarting
	}

	deployment.Pods = status
}
