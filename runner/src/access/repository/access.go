// Package repository は、logger が書いた access_logs テーブルを読む。
package repository

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/launchs-org/runner/access/model"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	sharedmodel "github.com/launchs-org/shared/model"
)

// sqlstateQueryCanceled は、statement_timeout で止められたときの、PostgreSQL のエラーの番号。
const sqlstateQueryCanceled = "57014"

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
	db      *gorm.DB
	timeout time.Duration // 一覧の読み出しの時間の上限
}

// NewAccessRepository は AccessRepository を作る。timeout は、一覧の読み出しの時間の上限。
func NewAccessRepository(db *gorm.DB, timeout time.Duration) *AccessRepository {
	return &AccessRepository{db: db, timeout: timeout}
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
// 時間内に探せなければ、期間を狭めるよう伝える rule.InputError。
func (repo *AccessRepository) List(ctx context.Context, query model.Query) ([]model.Entry, error) {
	var views []accessView
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 当たるものの少ない絞り込みは、期間の全部を読む。長く続けて DB の接続をふさがないよう、時間で止める
		if err := tx.Exec("SELECT set_config('statement_timeout', ?, true)", strconv.FormatInt(repo.timeout.Milliseconds(), 10)).Error; err != nil {
			return fmt.Errorf("時間の上限の設定: %w", err)
		}
		return filtered(tx, query).Scan(&views).Error
	})
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) && pgError.Code == sqlstateQueryCanceled && ctx.Err() == nil {
		return nil, rule.NewInputError("since", "期間が広すぎて、時間内に探せません。since と until で狭めてください")
	}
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

// filtered は、条件に合うものを新しい順に読む問い合わせを作る。
func filtered(tx *gorm.DB, query model.Query) *gorm.DB {
	rows := tx.Table("access_logs").Where("route_id = ?", query.RouteID.String())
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
	return rows.Select("id, time, workload_id, method, host, path, status, duration_micros, sent_bytes, client_ip").
		Order("time DESC, id DESC").Limit(query.Limit + 1)
}
