// Package repository は、logger が書いた access_logs テーブルを読む。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/access/model"
	"github.com/launchs-org/runner/base/table"
	sharedmodel "github.com/launchs-org/shared/model"
)

// accessView は、access_logs から読む行。書くのは logger だけなので、TableName を持たせず、読むときに Table で指す。
type accessView struct {
	ID             int64     `gorm:"column:id"`
	Time           time.Time `gorm:"column:time"`
	WorkloadID     string    `gorm:"column:workload_id"`
	Method         string    `gorm:"column:method"`
	Host           string    `gorm:"column:host"`
	Path           string    `gorm:"column:path"`
	Status         int       `gorm:"column:status"`
	DurationMicros int64     `gorm:"column:duration_micros"`
	SentBytes      int64     `gorm:"column:sent_bytes"`
	ClientIP       *string   `gorm:"column:client_ip"`
}

// AccessRepository は access_logs を読む。
type AccessRepository struct {
	db *gorm.DB
}

// NewAccessRepository は AccessRepository を作る。
func NewAccessRepository(db *gorm.DB) *AccessRepository {
	return &AccessRepository{db: db}
}

// CheckRoute は、Route があるかを確かめる(削除中でもよい)。無ければ model.ErrRouteNotFound。
func (repo *AccessRepository) CheckRoute(ctx context.Context, id sharedmodel.RouteID) error {
	var found struct{ ID string }
	err := repo.db.WithContext(ctx).Table("routes").Select("id").Where("id = ?", id.String()).Take(&found).Error
	if err != nil {
		return table.MissingAs(err, model.ErrRouteNotFound, "routes の読み込み")
	}
	return nil
}

// List は、条件に合うものを、新しい順に、続きがあるかを知るため query.Limit より1件多く返す。
func (repo *AccessRepository) List(ctx context.Context, query model.Query) ([]model.Entry, error) {
	rows := repo.db.WithContext(ctx).Table("access_logs").Where("route_id = ?", query.RouteID.String())
	if query.Since != nil {
		rows = rows.Where("time >= ?", *query.Since)
	}
	if query.Until != nil {
		rows = rows.Where("time < ?", *query.Until)
	}
	if query.StatusFrom > 0 {
		rows = rows.Where("status BETWEEN ? AND ?", query.StatusFrom, query.StatusTo)
	}
	if query.PathPrefix != "" {
		// LIKE だと、パスの中の % と _ が、何にでも当たる文字になる
		rows = rows.Where("starts_with(path, ?)", query.PathPrefix)
	}
	if query.After != nil {
		// time だけの条件は、読むパーティションを絞るために足す
		rows = rows.Where("time <= ?", query.After.Time).Where("(time, id) < (?, ?)", query.After.Time, query.After.ID)
	}
	var views []accessView
	err := rows.Select("id, time, workload_id, method, host, path, status, duration_micros, sent_bytes, client_ip").
		Order("time DESC, id DESC").Limit(query.Limit + 1).Scan(&views).Error
	if err != nil {
		return nil, fmt.Errorf("access_logs の読み出し: %w", err)
	}
	entries := make([]model.Entry, 0, len(views))
	for _, view := range views {
		entries = append(entries, model.Entry{
			ID: view.ID, Time: view.Time.UTC(), WorkloadID: sharedmodel.WorkloadID(view.WorkloadID), Method: view.Method, Host: view.Host, Path: view.Path,
			Status: view.Status, Duration: time.Duration(view.DurationMicros) * time.Microsecond, SentBytes: view.SentBytes, ClientIP: view.ClientIP,
		})
	}
	return entries, nil
}
