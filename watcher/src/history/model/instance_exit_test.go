package model

import (
	"testing"
	"time"
)

// TestInstanceExit_Key は、DB に入る精度(マイクロ秒)で同じ終了を同じとみなし、別の終了は分けることを確かめる。
func TestInstanceExit_Key(test *testing.T) {
	finished := time.Date(2026, 12, 23, 6, 0, 0, 1000, time.UTC)
	exit := InstanceExit{WorkloadID: "w-1", Instance: "web-1", FinishedAt: finished, Reason: ExitFailed}
	cases := []struct {
		name   string
		change func(other *InstanceExit)
		same   bool
	}{
		{"理由だけが違う", func(other *InstanceExit) { other.Reason = ExitUnknown }, true},
		{"時間帯の表し方だけが違う", func(other *InstanceExit) { other.FinishedAt = finished.In(time.FixedZone("JST", 9*60*60)) }, true},
		{"マイクロ秒より細かい違い", func(other *InstanceExit) { other.FinishedAt = finished.Add(time.Nanosecond) }, true},
		{"時刻が違う", func(other *InstanceExit) { other.FinishedAt = finished.Add(time.Microsecond) }, false},
		{"Instance が違う", func(other *InstanceExit) { other.Instance = "web-2" }, false},
		{"Workload が違う", func(other *InstanceExit) { other.WorkloadID = "w-2" }, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			other := exit
			testCase.change(&other)
			if got := exit.Key() == other.Key(); got != testCase.same {
				test.Errorf("同じかは %v のはずが %v でした", testCase.same, got)
			}
		})
	}
}
