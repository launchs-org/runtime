// Package repository は logger が使う DB の操作を持つ。logger が書くのは logs テーブルだけ。
package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/launchs-org/logger/model"
)

// partitionLockKey は、子の表を作る間に取る advisory lock の鍵。
// 2台の logger が同じ日の子の表を同時に作って、互いに失敗しないよう、順番に作らせる。
const partitionLockKey = 7410_2026_1222

// sqlstate は、PostgreSQL のエラーの番号(SQLSTATE)のうち、見分けるもの。
const (
	sqlstateCheckViolation = "23514" // パーティションの無い行の挿入もこの番号で返る
	sqlstateLockNotAvail   = "55P03" // lock_timeout で、ロックを取れなかった
)

// LogRepository は、ログの書き込みと、パーティションと古い行の片付けを持つ。
type LogRepository struct {
	db          *gorm.DB
	lockTimeout time.Duration // ロックを待つ上限。受け取りと取得を長く止めないための上限
}

// NewLogRepository は LogRepository を作る。lockTimeout は、子の表を作る、捨てるときのロックを待つ上限。
func NewLogRepository(db *gorm.DB, lockTimeout time.Duration) *LogRepository {
	return &LogRepository{db: db, lockTimeout: lockTimeout}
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
		if isMissingPartition(err) {
			return model.ErrPartitionMissing
		}
		return fmt.Errorf("logs への書き込み: %w", err)
	}
	return nil
}

// isMissingPartition は、エラーが「行の日のパーティションが無い」ことかを返す。
// stream の CHECK も同じ番号(23514)で返るので、番号だけでは見分けられない。
// 文言は言語の設定で変わるので使わず、言語で変わらない項目で見分ける。パーティションの無い行の挿入は、
// 制約の名前(ConstraintName)が空で、表の名前(TableName)が親の表(logs)になる。stream の CHECK は制約の名前が付く。
func isMissingPartition(err error) bool {
	var pgError *pgconn.PgError
	return errors.As(err, &pgError) && pgError.Code == sqlstateCheckViolation && pgError.ConstraintName == "" && pgError.TableName == logsTable
}

// EnsurePartitions は、日ごとの子の表を、無いものだけ作る。何度呼んでも、2台が同時に呼んでも壊れない。
func (repo *LogRepository) EnsurePartitions(ctx context.Context, days []model.Day) error {
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 待つ上限を先に決める。advisory lock の待ちにも効かせ、他の台が長く持っていても受け取りを止めないため
		if err := repo.limitLockWait(tx); err != nil {
			return err
		}
		// 同時に作る相手を、このトランザクションが終わるまで待たせる(IF NOT EXISTS だけでは、同時だと片方が失敗する)
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", partitionLockKey).Error; err != nil {
			return fmt.Errorf("パーティションを作る順番のロック: %w", err)
		}
		for _, day := range days {
			from, to := day.RangeSQL()
			// 識別子は引数で渡せない。名前と範囲は、日付(model.Day)だけから作った文字なので、外の値は入らない
			statement := fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')", day.Name(), logsTable, from, to)
			if err := tx.Exec(statement).Error; err != nil {
				return fmt.Errorf("パーティション %s の作成: %w", day.Name(), err)
			}
		}
		return nil
	})
}

// limitLockWait は、このトランザクションの、ロックを待つ上限を決める。
// 親の表のロックを長く待つと、その間の受け取りと取得が止まるので、取れなければ諦める。
func (repo *LogRepository) limitLockWait(tx *gorm.DB) error {
	if err := tx.Exec("SELECT set_config('lock_timeout', ?, true)", fmt.Sprintf("%dms", repo.lockTimeout.Milliseconds())).Error; err != nil {
		return fmt.Errorf("ロックの待ち時間の設定: %w", err)
	}
	return nil
}

// ListPartitions は、logs の子の表のうち、名前が日の形(logs_YYYYMMDD)のものの日を返す。
// 手で作った別の名前の子の表は、期限切れとして捨てないよう、含めない。
func (repo *LogRepository) ListPartitions(ctx context.Context) ([]model.Day, error) {
	var names []string
	err := repo.db.WithContext(ctx).Raw(`SELECT child.relname FROM pg_inherits
		JOIN pg_class child ON child.oid = pg_inherits.inhrelid
		WHERE pg_inherits.inhparent = to_regclass(?)
		ORDER BY child.relname`, logsTable).Scan(&names).Error
	if err != nil {
		return nil, fmt.Errorf("パーティションの一覧の読み込み: %w", err)
	}
	days := make([]model.Day, 0, len(names))
	for _, name := range names {
		if day, ok := model.ParsePartitionName(name); ok {
			days = append(days, day)
		}
	}
	return days, nil
}

// DropPartition は、日の子の表を丸ごと捨てる。ロックを待つ上限までに取れなければ、捨てずに false を返す
// (受け取りと取得を止めないため。次の回にやり直す)。
func (repo *LogRepository) DropPartition(ctx context.Context, day model.Day) (dropped bool, err error) {
	err = repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := repo.limitLockWait(tx); err != nil {
			return err
		}
		// 識別子は引数で渡せない。名前は日付(model.Day)だけから作った文字なので、外の値は入らない
		return tx.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s", day.Name())).Error
	})
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) && pgError.Code == sqlstateLockNotAvail {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("パーティション %s の削除: %w", day.Name(), err)
	}
	return true, nil
}

// OrphanedTenants は、logs にあって tenants に無い Tenant の ID を返す。
// logs の全体を読まないよう、索引(tenant_id が先頭)を飛ばし読みして、Tenant の ID を1つずつ集める(再帰の CTE)。
func (repo *LogRepository) OrphanedTenants(ctx context.Context) ([]string, error) {
	var tenants []string
	err := repo.db.WithContext(ctx).Raw(`WITH RECURSIVE tenant_ids AS (
			(SELECT tenant_id FROM logs ORDER BY tenant_id LIMIT 1)
			UNION ALL
			SELECT (SELECT tenant_id FROM logs WHERE tenant_id > tenant_ids.tenant_id ORDER BY tenant_id LIMIT 1)
			FROM tenant_ids WHERE tenant_ids.tenant_id IS NOT NULL
		)
		SELECT tenant_id::text FROM tenant_ids
		WHERE tenant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM tenants WHERE tenants.id = tenant_ids.tenant_id)`).Scan(&tenants).Error
	if err != nil {
		return nil, fmt.Errorf("消した Tenant の一覧の読み込み: %w", err)
	}
	return tenants, nil
}

// DeleteTenantLogs は、Tenant のログを limit 行まで消し、消した行の数を返す。
// 一度に大きく消すと、長いトランザクションと大きなロックで他を止めるので、小さく分けて呼ぶ。
// 行は主キー(time, id)で指す。パーティションをまたぐ表では ctid が行を一意に指さないため。
func (repo *LogRepository) DeleteTenantLogs(ctx context.Context, tenantID string, limit int) (int64, error) {
	result := repo.db.WithContext(ctx).Exec(`DELETE FROM logs WHERE (time, id) IN (
		SELECT time, id FROM logs WHERE tenant_id = ?::uuid LIMIT ?)`, tenantID, limit)
	if result.Error != nil {
		return 0, fmt.Errorf("Tenant のログの削除: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// DatabaseTime は、DB の今の時刻を返す。
func (repo *LogRepository) DatabaseTime(ctx context.Context) (time.Time, error) {
	var now time.Time
	if err := repo.db.WithContext(ctx).Raw("SELECT now()").Scan(&now).Error; err != nil {
		return time.Time{}, fmt.Errorf("DB の時刻の読み込み: %w", err)
	}
	return now, nil
}
