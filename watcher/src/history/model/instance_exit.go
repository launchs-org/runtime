// Package model は、履歴 の値と、状態の判断を持つ。
package model

import (
	"time"

	"github.com/launchs-org/shared/model"
)

// ExitReason は、Instance のコンテナが終わった理由。
type ExitReason string

// ExitReason の値(runner/docs/openapi.yaml の InstanceExit)。
const (
	// ExitStopped は、外から止められた(台数の変更、入れ替え、削除、人が Pod を消したなど)。どれかは区別できない。
	ExitStopped ExitReason = "stopped"
	// ExitCompleted は、終了コード 0 で自分から終わった。
	ExitCompleted ExitReason = "completed"
	// ExitFailed は、0 以外の終了コードで終わった(liveness の失敗で止められたものも含む)。
	ExitFailed ExitReason = "failed"
	// ExitOOMKilled は、メモリの上限を超えて止められた。
	ExitOOMKilled ExitReason = "oom_killed"
	// ExitEvicted は、ノードから追い出された(一時的なディスクの超過、ノードの停止など)。
	ExitEvicted ExitReason = "evicted"
	// ExitUnknown は、終わり方を確かめられないまま Instance が無くなった。
	ExitUnknown ExitReason = "unknown"
)

// InstanceExit は、Instance のコンテナが1回終わった記録(instance_exits の1行)。
type InstanceExit struct {
	WorkloadID  model.WorkloadID
	Instance    string // Pod 名。ログの instance と同じ
	SpecVersion int
	StartedAt   *time.Time // 分からなければ nil
	FinishedAt  time.Time
	ExitCode    *int // 分からなければ nil
	Reason      ExitReason
}

// InstanceExitKey は、同じ終了かを見分ける値。
type InstanceExitKey struct {
	WorkloadID model.WorkloadID
	Instance   string
	FinishedAt int64 // UNIX 時刻のマイクロ秒(DB の精度)
}

// Key は、同じ終了かを見分ける値を返す。同じ Instance のコンテナが、同じ時刻に2回終わることは無い。
func (exit InstanceExit) Key() InstanceExitKey {
	return InstanceExitKey{WorkloadID: exit.WorkloadID, Instance: exit.Instance, FinishedAt: exit.FinishedAt.UnixMicro()}
}
