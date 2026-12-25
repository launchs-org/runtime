// Package repository は、使用量のテーブルへの書き込みを持つ。書くのは watcher だけ。
package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/usage/model"
)

// UsageRepository は、使用量を書き、まとめ、古いものを消す。
type UsageRepository struct {
	db *gorm.DB
}

// NewUsageRepository は UsageRepository を作る。
func NewUsageRepository(db *gorm.DB) *UsageRepository {
	return &UsageRepository{db: db}
}

// sampleRecord は、DB に渡す 1 行。
type sampleRecord struct {
	WorkloadID    string    `json:"workload_id"`
	Instance      string    `json:"instance"`
	Time          time.Time `json:"time"`
	CPUMicros     uint64    `json:"cpu_micros"`
	MemoryBytes   uint64    `json:"memory_bytes"`
	ReceivedBytes *uint64   `json:"received_bytes"`
	SentBytes     *uint64   `json:"sent_bytes"`
}

// InsertSamples は、使用量をまとめて書く。もうあるものと、Workload の行がもう無いものは、何もしない。
// 行の数によらず同じ文にするため、1 つの JSON で渡す。
// Workload の行を先にロックするのは、書いている間に 1 つが消されると、外部キーの違反で、全部の分が書けなくなるため。
func (repo *UsageRepository) InsertSamples(ctx context.Context, samples []model.Sample) error {
	records := make([]sampleRecord, 0, len(samples))
	for _, sample := range samples {
		records = append(records, sampleRecord{
			WorkloadID: sample.WorkloadID.String(), Instance: sample.Instance, Time: sample.Time.UTC(), CPUMicros: sample.CPUMicros,
			MemoryBytes: sample.MemoryBytes, ReceivedBytes: sample.ReceivedBytes, SentBytes: sample.SentBytes,
		})
	}
	encoded, err := json.Marshal(records)
	if err != nil {
		return fmt.Errorf("使用量の JSON への変換: %w", err)
	}
	err = repo.db.WithContext(ctx).Exec(`INSERT INTO usage_samples (workload_id, instance, time, cpu_micros, memory_bytes, received_bytes, sent_bytes)
		SELECT w.id, s.instance, s.time, s.cpu_micros, s.memory_bytes, s.received_bytes, s.sent_bytes
		FROM jsonb_to_recordset(CAST(? AS jsonb)) AS s(workload_id uuid, instance text, time timestamptz, cpu_micros bigint,
			memory_bytes bigint, received_bytes bigint, sent_bytes bigint)
		JOIN workloads w ON w.id = s.workload_id
		ORDER BY w.id FOR KEY SHARE OF w
		ON CONFLICT DO NOTHING`, string(encoded)).Error
	if err != nil {
		return fmt.Errorf("usage_samples への書き込み: %w", err)
	}
	return nil
}

// Compact は、from 以上 until 未満のそのままの値を、1 分ごとにまとめる。まとめ直したものは置き換えるので、二重に足されない。
func (repo *UsageRepository) Compact(ctx context.Context, from, until time.Time) error {
	err := repo.db.WithContext(ctx).Exec(`INSERT INTO usage_minutes (workload_id, instance, time, cpu_micros_avg, cpu_micros_max,
			memory_bytes_avg, memory_bytes_max, received_bytes, sent_bytes)
		SELECT workload_id, instance, date_trunc('minute', time), round(avg(cpu_micros)), max(cpu_micros),
			round(avg(memory_bytes)), max(memory_bytes), sum(received_bytes), sum(sent_bytes)
		FROM usage_samples WHERE time >= ? AND time < ?
		GROUP BY 1, 2, 3
		ON CONFLICT (workload_id, time, instance) DO UPDATE SET
			cpu_micros_avg = excluded.cpu_micros_avg, cpu_micros_max = excluded.cpu_micros_max,
			memory_bytes_avg = excluded.memory_bytes_avg, memory_bytes_max = excluded.memory_bytes_max,
			received_bytes = excluded.received_bytes, sent_bytes = excluded.sent_bytes`, from.UTC(), until.UTC()).Error
	if err != nil {
		return fmt.Errorf("usage_minutes へのまとめ: %w", err)
	}
	return nil
}

// Prune は、samplesBefore より古いそのままの値と、minutesBefore より古いまとめを消す。
func (repo *UsageRepository) Prune(ctx context.Context, samplesBefore, minutesBefore time.Time) error {
	if err := repo.db.WithContext(ctx).Exec("DELETE FROM usage_samples WHERE time < ?", samplesBefore.UTC()).Error; err != nil {
		return fmt.Errorf("古い usage_samples の削除: %w", err)
	}
	if err := repo.db.WithContext(ctx).Exec("DELETE FROM usage_minutes WHERE time < ?", minutesBefore.UTC()).Error; err != nil {
		return fmt.Errorf("古い usage_minutes の削除: %w", err)
	}
	return nil
}
