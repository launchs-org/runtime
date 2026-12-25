// Package repository は、watcher が書いた使用量のテーブルを読む。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/usage/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// UsageRepository は、使用量を読む。
type UsageRepository struct {
	db *gorm.DB
}

// NewUsageRepository は UsageRepository を作る。
func NewUsageRepository(db *gorm.DB) *UsageRepository {
	return &UsageRepository{db: db}
}

// resourcesView は、今の版の割り当ての行。
type resourcesView struct {
	CPUMillis int `gorm:"column:cpu_millis"`
	MemoryMiB int `gorm:"column:memory_mib"`
}

// pointView は、間隔ごとにまとめた行。
type pointView struct {
	Bucket        time.Time `gorm:"column:bucket"`
	Instances     int       `gorm:"column:instances"`
	CPUMicrosAvg  int64     `gorm:"column:cpu_avg"`
	CPUMicrosMax  int64     `gorm:"column:cpu_max"`
	MemoryAvg     int64     `gorm:"column:memory_avg"`
	MemoryMax     int64     `gorm:"column:memory_max"`
	ReceivedBytes *int64    `gorm:"column:received"`
	SentBytes     *int64    `gorm:"column:sent"`
}

// Resources は、今の版の割り当てを返す。Workload が無ければ rule.ErrWorkloadNotFound。
func (repo *UsageRepository) Resources(ctx context.Context, id sharedmodel.WorkloadID) (model.Resources, error) {
	var view resourcesView
	err := repo.db.WithContext(ctx).Table("workloads").Select("specs.cpu_millis, specs.memory_mib").
		Joins("JOIN specs ON specs.workload_id = workloads.id AND specs.version = workloads.spec_version").
		Where("workloads.id = ?", id.String()).Take(&view).Error
	if err != nil {
		return model.Resources{}, table.MissingAs(err, rule.ErrWorkloadNotFound, "割り当ての読み込み")
	}
	return model.Resources{CPUMillis: view.CPUMillis, MemoryMiB: view.MemoryMiB}, nil
}

// samplesSource と minutesSource は、読む表ごとの、列の名前をそろえる問い合わせ。
const (
	samplesSource = `SELECT workload_id, instance, time, cpu_micros AS cpu_avg, cpu_micros AS cpu_max,
		memory_bytes AS memory_avg, memory_bytes AS memory_max, received_bytes, sent_bytes FROM usage_samples`
	minutesSource = `SELECT workload_id, instance, time, cpu_micros_avg AS cpu_avg, cpu_micros_max AS cpu_max,
		memory_bytes_avg AS memory_avg, memory_bytes_max AS memory_max, received_bytes, sent_bytes FROM usage_minutes`
)

// Points は、間隔ごとの使用量を古い順に返す。
//
// 短い枠ごとに、動いていた Instance の値を足してから、点の間隔でまとめる。先に長い間隔でまとめてから足すと、
// 間に入れ替わった、同時には動いていなかった Instance まで足され、実際の何倍にも見えるため。
func (repo *UsageRepository) Points(ctx context.Context, query model.Query) ([]model.Point, error) {
	source := samplesSource
	if query.Minutes {
		source = minutesSource
	}
	var views []pointView
	// source は、上の 2 つの定数のどちらか(外からの文字列は入らない)
	err := repo.db.WithContext(ctx).Raw(`WITH per_instance AS (
			SELECT floor(extract(epoch FROM time) / @slot) * @slot AS slot, instance,
				avg(cpu_avg) AS cpu_avg, max(cpu_max) AS cpu_max, avg(memory_avg) AS memory_avg, max(memory_max) AS memory_max,
				sum(received_bytes) AS received, sum(sent_bytes) AS sent
			FROM (`+source+`) source WHERE workload_id = @workload AND time >= @since AND time < @until
			GROUP BY 1, 2),
		per_slot AS (
			SELECT slot, count(*) AS instances, sum(cpu_avg) AS cpu_avg, sum(cpu_max) AS cpu_max,
				sum(memory_avg) AS memory_avg, sum(memory_max) AS memory_max, sum(received) AS received, sum(sent) AS sent
			FROM per_instance GROUP BY slot)
		SELECT to_timestamp(floor(slot / @step) * @step) AS bucket, max(instances) AS instances,
			round(avg(cpu_avg))::bigint AS cpu_avg, max(cpu_max)::bigint AS cpu_max,
			round(avg(memory_avg))::bigint AS memory_avg, max(memory_max)::bigint AS memory_max,
			sum(received)::bigint AS received, sum(sent)::bigint AS sent
		FROM per_slot GROUP BY 1 ORDER BY 1`, map[string]any{
		"slot": int(query.Slot / time.Second), "step": int(query.Step / time.Second),
		"workload": query.WorkloadID.String(), "since": query.Since.UTC(), "until": query.Until.UTC(),
	}).Scan(&views).Error
	if err != nil {
		return nil, fmt.Errorf("使用量の読み込み: %w", err)
	}
	points := make([]model.Point, 0, len(views))
	for _, view := range views {
		points = append(points, model.Point{
			Time: view.Bucket.UTC(), Instances: view.Instances, CPUMicrosAvg: view.CPUMicrosAvg, CPUMicrosMax: view.CPUMicrosMax,
			MemoryAvg: view.MemoryAvg, MemoryMax: view.MemoryMax, ReceivedBytes: view.ReceivedBytes, SentBytes: view.SentBytes,
		})
	}
	return points, nil
}
