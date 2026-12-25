package model

import (
	"testing"
	"time"
)

// TestReading_Since は、2 回の累計の差から使用量を出し、比べられないときは出さないことを確かめる。
func TestReading_Since(test *testing.T) {
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	before := Reading{WorkloadID: "w", Instance: "web-1", At: at, CPUNanos: 5e9, MemoryBytes: 10, Network: &Counters{ReceivedBytes: 100, SentBytes: 200}}
	cases := []struct {
		name     string
		after    Reading
		want     bool
		cpu      uint64
		received uint64 // 0 なら、通信量は分からないはず
	}{
		{name: "10 秒で CPU を 5 秒使えば 0.5 コア", after: Reading{At: at.Add(10 * time.Second), CPUNanos: 10e9, Network: &Counters{ReceivedBytes: 150, SentBytes: 200}}, want: true, cpu: 500_000, received: 50},
		{name: "使っていなければ 0", after: Reading{At: at.Add(10 * time.Second), CPUNanos: 5e9}, want: true},
		{name: "通信量だけ減っていれば、通信量だけ出さない", after: Reading{At: at.Add(time.Second), CPUNanos: 6e9, Network: &Counters{ReceivedBytes: 1, SentBytes: 1}}, want: true, cpu: 1_000_000},
		{name: "累計が減っていれば(作り直し)出さない", after: Reading{At: at.Add(10 * time.Second), CPUNanos: 1e9}},
		{name: "同じ時刻なら出さない", after: Reading{At: at, CPUNanos: 6e9}},
		{name: "時刻が戻っていれば出さない", after: Reading{At: at.Add(-time.Second), CPUNanos: 6e9}},
		{name: "間が空きすぎていれば出さない", after: Reading{At: at.Add(maxGap + time.Second), CPUNanos: 6e9}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			testCase.after.WorkloadID, testCase.after.Instance, testCase.after.MemoryBytes = "w", "web-1", 20
			sample, ok := testCase.after.Since(before)
			if ok != testCase.want {
				test.Fatalf("%v のはずが %v でした", testCase.want, ok)
			}
			if !ok {
				return
			}
			if sample.WorkloadID != "w" || sample.Instance != "web-1" || !sample.Time.Equal(testCase.after.At) || sample.CPUMicros != testCase.cpu || sample.MemoryBytes != 20 {
				test.Errorf("使用量が違います: %+v", sample)
			}
			if known := sample.ReceivedBytes != nil; known != (testCase.received > 0) || (known && *sample.ReceivedBytes != testCase.received) {
				test.Errorf("受信は %d のはずが %v でした", testCase.received, sample.ReceivedBytes)
			}
		})
	}
}
