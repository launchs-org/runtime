//go:build dbtest

package repository

import (
	"testing"
	"time"

	"github.com/launchs-org/watcher/base/fixture"
	"github.com/launchs-org/watcher/usage/model"
)

// TestUsageRepository_Lifecycle は、二重に書かないこと、まとめ直しても同じになること、古いものだけを消すこと、Workload と一緒に消えることを確かめる。
func TestUsageRepository_Lifecycle(test *testing.T) {
	db := fixture.OpenWithWorkloads(test)
	repo := NewUsageRepository(db)
	at := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	traffic := uint64(7)
	sample := func(id string, seconds int, cpu uint64) model.Sample {
		return model.Sample{WorkloadID: fixture.WorkloadOne, Instance: id, Time: at.Add(time.Duration(seconds) * time.Second), CPUMicros: cpu, MemoryBytes: cpu * 2, ReceivedBytes: &traffic}
	}
	missing := sample("gone", 0, 1)
	missing.WorkloadID = "0190a1b2-0000-7000-8000-0000000000ff"
	for range 2 { // 2 回書いても増えない
		if err := repo.InsertSamples(test.Context(), []model.Sample{sample("a", 10, 100), sample("a", 30, 300), sample("b", 30, 50), sample("a", 70, 900), missing}); err != nil {
			test.Fatal(err)
		}
	}
	for range 2 {
		if err := repo.Compact(test.Context(), at, at.Add(time.Minute)); err != nil {
			test.Fatal(err)
		}
	}
	count := func(table string) (rows int64) {
		if err := db.Table(table).Count(&rows).Error; err != nil {
			test.Fatal(err)
		}
		return rows
	}
	if samples, minutes := count("usage_samples"), count("usage_minutes"); samples != 4 || minutes != 2 {
		test.Fatalf("そのままの値 4 行とまとめ 2 行のはずが %d 行と %d 行でした", samples, minutes)
	}
	var row struct {
		Average  int64
		Highest  int64
		Memory   int64
		Received int64
		Unknown  bool
	}
	err := db.Raw(`SELECT cpu_micros_avg AS average, cpu_micros_max AS highest, memory_bytes_max AS memory, received_bytes AS received, sent_bytes IS NULL AS unknown
		FROM usage_minutes WHERE instance = 'a' AND time = ?`, at).Scan(&row).Error
	if err != nil || row.Average != 200 || row.Highest != 300 || row.Memory != 600 || row.Received != 14 || !row.Unknown {
		test.Errorf("まとめた値が違います: %+v(%v)", row, err)
	}

	if err := repo.Prune(test.Context(), at.Add(30*time.Second), at); err != nil {
		test.Fatal(err)
	}
	if samples, minutes := count("usage_samples"), count("usage_minutes"); samples != 3 || minutes != 2 {
		test.Errorf("古い 1 行だけが消えるはずが、残りは %d 行と %d 行でした", samples, minutes)
	}
	if err := db.Exec("DELETE FROM workloads WHERE id = ?", fixture.WorkloadOne.String()).Error; err != nil {
		test.Fatal(err)
	}
	if left := count("usage_samples") + count("usage_minutes"); left != 0 {
		test.Errorf("Workload と一緒に消えるはずが %d 行残っています", left)
	}
}
