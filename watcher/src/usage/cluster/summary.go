package cluster

import (
	"time"

	"github.com/launchs-org/watcher/usage/model"
)

// summary は、kubelet の /stats/summary の応答のうち、使う所だけ。
// https://github.com/kubernetes/kubelet/blob/master/pkg/apis/stats/v1alpha1/types.go
type summary struct {
	Pods []podStats `json:"pods"`
}

// podStats は、Pod 1 つ分の値。
type podStats struct {
	PodRef struct {
		UID string `json:"uid"`
	} `json:"podRef"`
	Containers []containerStats `json:"containers"`
	Network    *networkStats    `json:"network"`
}

// containerStats は、コンテナ 1 つ分の値。起動の直後は、項目が無いことがある。
type containerStats struct {
	CPU *struct {
		Time  time.Time `json:"time"`
		Total *uint64   `json:"usageCoreNanoSeconds"`
	} `json:"cpu"`
	Memory *struct {
		WorkingSet *uint64 `json:"workingSetBytes"`
	} `json:"memory"`
}

// networkStats は、Pod の既定のネットワークの累計。
type networkStats struct {
	Received *uint64 `json:"rxBytes"`
	Sent     *uint64 `json:"txBytes"`
}

// reading は、Pod の値を、実行基盤の言葉に直す。まだ測られていなければ false。
// Workload のコンテナは 1 つだが、増えても合計になるようにする。
func (stats podStats) reading() (model.Reading, bool) {
	var reading model.Reading
	for _, container := range stats.Containers {
		if container.CPU == nil || container.CPU.Total == nil || container.Memory == nil || container.Memory.WorkingSet == nil {
			return model.Reading{}, false
		}
		reading.CPUNanos += *container.CPU.Total
		reading.MemoryBytes += *container.Memory.WorkingSet
		if container.CPU.Time.After(reading.At) {
			reading.At = container.CPU.Time
		}
	}
	if network := stats.Network; network != nil && network.Received != nil && network.Sent != nil {
		reading.Network = &model.Counters{ReceivedBytes: *network.Received, SentBytes: *network.Sent}
	}
	return reading, !reading.At.IsZero()
}
