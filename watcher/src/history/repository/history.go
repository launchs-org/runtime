// Package repository は、履歴 について watcher が読み書きする DB の操作を持つ。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/watcher/history/model"
)

// HistoryRepository は、終わった Instance の記録を書き、古い履歴を消す。
type HistoryRepository struct {
	db *gorm.DB
}

// NewHistoryRepository は HistoryRepository を作る。
func NewHistoryRepository(db *gorm.DB) *HistoryRepository {
	return &HistoryRepository{db: db}
}

// RecordExit は、終わった Instance を1行足す。同じ終了がもうあるか、Workload の行がもう無ければ、何もしない。
//
// 終了コードの分からない終了は、終わった時刻が、気づいた台ごとにずれる。そこで、同じ Instance の同じ起動のものは1行にし、
// 終了コードの分かる方を残す。何台かが同時に書いても2行にならないよう、Instance ごとに順番にする。
func (repo *HistoryRepository) RecordExit(ctx context.Context, exit model.InstanceExit) error {
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "launchs.org/instance-exit/"+exit.Instance).Error; err != nil {
			return fmt.Errorf("instance_exits のロック: %w", err)
		}
		if exit.ExitCode != nil && exit.StartedAt != nil {
			if err := tx.Exec("DELETE FROM instance_exits WHERE workload_id = ? AND instance = ? AND started_at = ? AND exit_code IS NULL",
				exit.WorkloadID.String(), exit.Instance, exit.StartedAt.UTC()).Error; err != nil {
				return fmt.Errorf("instance_exits の置き換え: %w", err)
			}
		}
		err := tx.Exec(`INSERT INTO instance_exits (workload_id, instance, spec_version, started_at, finished_at, exit_code, reason)
			SELECT w.id, @instance, @version, @started, @finished, @code, @reason FROM workloads w WHERE w.id = @workload
			AND (CAST(@code AS integer) IS NOT NULL OR NOT EXISTS (
				SELECT 1 FROM instance_exits e WHERE e.workload_id = w.id AND e.instance = @instance AND e.started_at = @started))
			ON CONFLICT (workload_id, instance, finished_at) DO NOTHING`, map[string]any{
			"instance": exit.Instance, "version": exit.SpecVersion, "started": exit.StartedAt, "finished": exit.FinishedAt.UTC(),
			"code": exit.ExitCode, "reason": string(exit.Reason), "workload": exit.WorkloadID.String(),
		}).Error
		if err != nil {
			return fmt.Errorf("instance_exits の書き込み: %w", err)
		}
		return nil
	})
}

// Prune は、before より古い履歴と、Workload ごとに新しい方から keep 件に入らない履歴を消す。
// 件数でも切るのは、落ちて直るのを繰り返す Workload が、期間の中で際限なく行を増やさないようにするため。
func (repo *HistoryRepository) Prune(ctx context.Context, before time.Time, keep int) error {
	// 表と列の名前は、ここに書いた2組だけ(外からの文字列は入らない)
	for _, statement := range []string{
		`DELETE FROM workload_events WHERE time < @before OR id IN (SELECT id FROM (
			SELECT id, row_number() OVER (PARTITION BY workload_id ORDER BY time DESC, id DESC) AS position FROM workload_events) ranked WHERE position > @keep)`,
		`DELETE FROM instance_exits WHERE finished_at < @before OR id IN (SELECT id FROM (
			SELECT id, row_number() OVER (PARTITION BY workload_id ORDER BY finished_at DESC, id DESC) AS position FROM instance_exits) ranked WHERE position > @keep)`,
	} {
		if err := repo.db.WithContext(ctx).Exec(statement, map[string]any{"before": before.UTC(), "keep": keep}).Error; err != nil {
			return fmt.Errorf("古い履歴の削除: %w", err)
		}
	}
	return nil
}
