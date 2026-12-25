// Package model は、使用量の読み取りの値と、2 回の読み取りから使用量を出す計算を持つ。
package model

import (
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// maxGap は、2 回の読み取りの間がこれより空いたら、使用量を出さない長さ。
// 長く読めなかった間の平均を、1 つの点として見せないため。
const maxGap = 5 * time.Minute

// Counters は、始まってからの累計の通信量。
type Counters struct {
	ReceivedBytes uint64
	SentBytes     uint64
}

// Reading は、ある Instance を 1 回読んだ値。どの実行環境でも取れるものだけにする(Kubernetes の言葉を入れない)。
type Reading struct {
	WorkloadID  sharedmodel.WorkloadID
	Instance    string
	At          time.Time // 実行環境が測った時刻。読んだ時刻ではない
	CPUNanos    uint64    // CPU を使った時間の累計(ナノ秒)
	MemoryBytes uint64    // 今のメモリ。上限と比べられ、超えると落とされる値
	Network     *Counters // 測れなければ nil
}

// Key は、同じ Instance の読み取りを見分ける値。
type Key struct {
	WorkloadID sharedmodel.WorkloadID
	Instance   string
}

// Key は、どの Instance の読み取りかを返す。
func (reading Reading) Key() Key {
	return Key{WorkloadID: reading.WorkloadID, Instance: reading.Instance}
}

// Sample は、2 回の読み取りの間の使用量。
type Sample struct {
	WorkloadID    sharedmodel.WorkloadID
	Instance      string
	Time          time.Time
	CPUMicros     uint64 // 間の平均。1 コアの 100 万分の 1 が 1
	MemoryBytes   uint64
	ReceivedBytes *uint64 // 間の通信量。測れなければ nil
	SentBytes     *uint64
}

// Since は、前の読み取り before からの使用量を返す。出せないときは false。
//
// 瞬間の値ではなく累計の差から出すのは、読む間にあった短い山を、平均に必ず入れるため。
// 累計が減っていれば、間にコンテナが作り直されているので出さない。
func (reading Reading) Since(before Reading) (Sample, bool) {
	elapsed := reading.At.Sub(before.At)
	if elapsed <= 0 || elapsed > maxGap || reading.CPUNanos < before.CPUNanos {
		return Sample{}, false
	}
	sample := Sample{
		WorkloadID: reading.WorkloadID, Instance: reading.Instance, Time: reading.At, MemoryBytes: reading.MemoryBytes,
		CPUMicros: uint64(float64(reading.CPUNanos-before.CPUNanos) / elapsed.Seconds() / 1000),
	}
	if now, past := reading.Network, before.Network; now != nil && past != nil && now.ReceivedBytes >= past.ReceivedBytes && now.SentBytes >= past.SentBytes {
		received, sent := now.ReceivedBytes-past.ReceivedBytes, now.SentBytes-past.SentBytes
		sample.ReceivedBytes, sample.SentBytes = &received, &sent
	}
	return sample, true
}

// Stale は、この読み取りが古く、次の読み取りと比べる意味が無くなったかを返す。
func (reading Reading) Stale(now time.Time) bool {
	return now.Sub(reading.At) > maxGap
}
