// Package repository は logger が使う DB の操作を持つ。logger が書くのは logs と access_logs だけ。
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/logger/model"
)

// LogRepository は、ログの書き込みを持つ。
type LogRepository struct {
	*PartitionedTable
}

// NewLogRepository は LogRepository を作る。lockTimeout は、子の表を作る、捨てるときのロックを待つ上限。
func NewLogRepository(db *gorm.DB, lockTimeout time.Duration) *LogRepository {
	return &LogRepository{PartitionedTable: NewPartitionedTable(db, logsTable, lockTimeout)}
}

// insertStatement は、列ごとの配列を行にして書く文。行の数によらず同じ文になるので、
// DB に準備済みの文が溜まり続けず、トレースにも巨大な文が載らない。
const insertStatement = `INSERT INTO logs (time, tenant_id, workload_id, instance, spec_version, stream, message, partial)
	SELECT * FROM unnest(?::timestamptz[], ?::uuid[], ?::uuid[], ?::text[], ?::int[], ?::text[], ?::text[], ?::boolean[])`

// Insert は、まとめて書く。1回の呼び出しは1つの文(1つのトランザクション)で、全部入るか、全部入らないか。
// 日のパーティションが無ければ model.ErrPartitionMissing を返す(何も入らない)。
func (repo *LogRepository) Insert(ctx context.Context, entries []model.Entry) error {
	columns := newLogColumns(len(entries))
	for _, entry := range entries {
		columns.add(entry)
	}
	err := repo.db.WithContext(ctx).Exec(insertStatement,
		literal(columns.Time), literal(columns.TenantID), literal(columns.WorkloadID), literal(columns.Instance),
		literal(columns.SpecVersion), literal(columns.Stream), literal(columns.Message), literal(columns.Partial)).Error
	if err != nil {
		if repo.isMissingPartition(err) {
			return model.ErrPartitionMissing
		}
		return fmt.Errorf("logs への書き込み: %w", err)
	}
	return nil
}
