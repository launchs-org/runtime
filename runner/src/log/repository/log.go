// Package repository は、logger が書いた logs テーブルを読む。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/log/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// logView は、logs から読む行。logs を書くのは logger だけなので、TableName を持たせず、読むときに Table で指す。
type logView struct {
	ID          int64     `gorm:"column:id"`
	Time        time.Time `gorm:"column:time"`
	WorkloadID  string    `gorm:"column:workload_id"`
	Instance    string    `gorm:"column:instance"`
	SpecVersion int       `gorm:"column:spec_version"`
	Stream      string    `gorm:"column:stream"`
	Message     string    `gorm:"column:message"`
	Partial     bool      `gorm:"column:partial"`
	Fetched     int       `gorm:"column:fetched"` // 大きさで切る前の行の数。続きがあるかを知るため
}

// LogRepository は logs を読む。
type LogRepository struct {
	db *gorm.DB
}

// NewLogRepository は LogRepository を作る。
func NewLogRepository(db *gorm.DB) *LogRepository {
	return &LogRepository{db: db}
}

// WorkloadTenant は、Workload がどの Tenant のものかを返す。無ければ rule.ErrWorkloadNotFound。
func (repo *LogRepository) WorkloadTenant(ctx context.Context, id sharedmodel.WorkloadID) (sharedmodel.TenantID, error) {
	return table.WorkloadTenant(repo.db.WithContext(ctx), id)
}

// CheckTenant は、Tenant があるかを確かめる(削除中でもよい)。無ければ rule.ErrTenantNotFound。
func (repo *LogRepository) CheckTenant(ctx context.Context, id sharedmodel.TenantID) error {
	_, err := table.TenantDeleting(repo.db.WithContext(ctx), id)
	return err
}

// List は、条件に合う行を、読む向きの順に返す。
//
// 件数は1件多く読んで、続きがあるかを知る。message の合計の上限は DB の中で数えて切り、
// 上限を大きく超える量を runner に運ばない。1件目は、大きくても必ず返す(進めなくなるため)。
func (repo *LogRepository) List(ctx context.Context, query model.LogQuery) ([]model.LogEntry, bool, error) {
	direction, order := ">", "time, id"
	if query.Backward {
		direction, order = "<", "time DESC, id DESC"
	}

	page := repo.db.WithContext(ctx).Table("logs").
		Select("id, time, workload_id, instance, spec_version, stream, message, partial").
		Where("tenant_id = ?", query.TenantID.String())
	if query.WorkloadID != "" {
		page = page.Where("workload_id = ?", query.WorkloadID.String())
	}
	if query.Since != nil {
		page = page.Where("time >= ?", *query.Since)
	}
	if query.Until != nil {
		page = page.Where("time < ?", *query.Until)
	}
	if query.Instance != "" {
		page = page.Where("instance = ?", query.Instance)
	}
	if query.Stream != "" {
		page = page.Where("stream = ?", string(query.Stream))
	}
	if query.After != nil {
		// direction は上で決めた2つの文字列だけ。time だけの条件は、読むパーティションを絞るために足す
		page = page.Where("time "+direction+"= ?", query.After.Time).
			Where("(time, id) "+direction+" (?, ?)", query.After.Time, query.After.ID)
	}
	page = page.Order(order).Limit(query.Limit + 1)

	ranked := repo.db.Table("(?) AS page", page).Select("page.*, " +
		"sum(octet_length(message)) OVER (ORDER BY " + order + ") AS bytes, " +
		"row_number() OVER (ORDER BY " + order + ") AS position, " +
		"count(*) OVER () AS fetched")
	var views []logView
	err := repo.db.WithContext(ctx).Table("(?) AS ranked", ranked).
		Where("position = 1 OR bytes <= ?", model.MaxLogPageBytes).
		Order(order).Scan(&views).Error
	if err != nil {
		return nil, false, fmt.Errorf("logs の読み出し: %w", err)
	}

	more := len(views) > 0 && (views[0].Fetched > len(views) || views[0].Fetched > query.Limit)
	if len(views) > query.Limit {
		views = views[:query.Limit]
	}
	entries := make([]model.LogEntry, 0, len(views))
	for _, view := range views {
		entries = append(entries, model.LogEntry{
			ID: view.ID, Time: view.Time.UTC(), WorkloadID: sharedmodel.WorkloadID(view.WorkloadID),
			Instance: view.Instance, SpecVersion: view.SpecVersion, Stream: model.LogStream(view.Stream),
			Message: view.Message, Partial: view.Partial,
		})
	}
	return entries, more, nil
}
