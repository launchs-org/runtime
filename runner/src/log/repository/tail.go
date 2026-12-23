package repository

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/log/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// 追尾の1回の読み込みの上限。
const (
	tailRows  = 1000
	tailBytes = 1 << 20
)

// tailView は、追尾の読み込みの1行。行が1つも無いときは、ログの列が NULL の1行になる。
type tailView struct {
	Horizon     string     `gorm:"column:horizon"`
	Alive       bool       `gorm:"column:alive"`
	Fetched     int        `gorm:"column:fetched"`
	ID          *int64     `gorm:"column:id"`
	Time        *time.Time `gorm:"column:time"`
	Xid         *string    `gorm:"column:xid_text"`
	Instance    *string    `gorm:"column:instance"`
	SpecVersion *int       `gorm:"column:spec_version"`
	Stream      *string    `gorm:"column:stream"`
	Message     *string    `gorm:"column:message"`
	Partial     *bool      `gorm:"column:partial"`
}

// LogTailRepository は、追尾のために logs を読む。
// 毎秒の読み込みをトレースの区間にせず、接続の数を追尾の全体で抑えるため、専用の接続を受け取る。
type LogTailRepository struct {
	db *gorm.DB
}

// NewLogTailRepository は LogTailRepository を作る。
func NewLogTailRepository(db *gorm.DB) *LogTailRepository {
	return &LogTailRepository{db: db}
}

// Horizon は、この番号より前のトランザクションがすべて終わっている、という番号を返す。
func (repo *LogTailRepository) Horizon(ctx context.Context) (uint64, error) {
	var raw string
	if err := repo.db.WithContext(ctx).Raw("SELECT pg_snapshot_xmin(pg_current_snapshot())::text").Scan(&raw).Error; err != nil {
		return 0, fmt.Errorf("トランザクションの番号の取得: %w", err)
	}
	horizon, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("トランザクションの番号の読み取り: %w", err)
	}
	return horizon, nil
}

// ReadAfter は、after より後の行を (xid、id) の順に返す。
//
// 「動いているどのトランザクションよりも前のもの」だけを返すので、後から前の位置に行が現れない。
// その境の番号と行は、必ず同じ1つの SQL 文で読む(別の文だと、間にコミットされた行が抜ける)。
func (repo *LogTailRepository) ReadAfter(ctx context.Context, query model.LogQuery, after model.LogPosition) (model.LogBatch, error) {
	// 足すのは下の決まった文字列だけで、値はすべて引数で渡す
	where := "tenant_id = ? AND workload_id = ? AND xid < snap.horizon AND (xid, id) > (?::xid8, ?)"
	arguments := []any{query.WorkloadID.String(), query.TenantID.String(), query.WorkloadID.String(), strconv.FormatUint(after.Xid, 10), after.ID}
	if query.Since != nil {
		where, arguments = where+" AND time >= ?", append(arguments, *query.Since)
	}
	if query.Instance != "" {
		where, arguments = where+" AND instance = ?", append(arguments, query.Instance)
	}
	if query.Stream != "" {
		where, arguments = where+" AND stream = ?", append(arguments, string(query.Stream))
	}
	arguments = append(arguments, tailRows, tailBytes)

	statement := `WITH snap AS (SELECT pg_snapshot_xmin(pg_current_snapshot()) AS horizon)
SELECT snap.horizon::text AS horizon,
       EXISTS (SELECT 1 FROM workloads WHERE id = ?) AS alive,
       rows.*
FROM snap LEFT JOIN LATERAL (
    SELECT page.*, page.xid::text AS xid_text,
           sum(octet_length(page.message)) OVER (ORDER BY page.xid, page.id) AS bytes,
           row_number() OVER (ORDER BY page.xid, page.id) AS position,
           count(*) OVER () AS fetched
    FROM (
        SELECT id, time, xid, instance, spec_version, stream, message, partial
        FROM logs WHERE ` + where + `
        ORDER BY xid, id LIMIT ?
    ) AS page
) AS rows ON rows.position = 1 OR rows.bytes <= ?
ORDER BY rows.xid, rows.id`
	var views []tailView
	if err := repo.db.WithContext(ctx).Raw(statement, arguments...).Scan(&views).Error; err != nil {
		return model.LogBatch{}, fmt.Errorf("logs の読み出し: %w", err)
	}
	return newLogBatch(views, query.WorkloadID)
}

// newLogBatch は、読んだ行を model の値にする。
func newLogBatch(views []tailView, workloadID sharedmodel.WorkloadID) (model.LogBatch, error) {
	if len(views) == 0 {
		return model.LogBatch{}, fmt.Errorf("logs の読み出し: 結果がありません")
	}
	horizon, err := strconv.ParseUint(views[0].Horizon, 10, 64)
	if err != nil {
		return model.LogBatch{}, fmt.Errorf("トランザクションの番号の読み取り: %w", err)
	}
	batch := model.LogBatch{Horizon: horizon, Alive: views[0].Alive}
	for _, view := range views {
		if view.ID == nil {
			continue
		}
		xid, err := strconv.ParseUint(*view.Xid, 10, 64)
		if err != nil {
			return model.LogBatch{}, fmt.Errorf("トランザクションの番号の読み取り: %w", err)
		}
		batch.Entries = append(batch.Entries, model.LogEntry{
			ID: *view.ID, Xid: xid, Time: view.Time.UTC(), WorkloadID: workloadID, Instance: *view.Instance,
			SpecVersion: *view.SpecVersion, Stream: model.LogStream(*view.Stream), Message: *view.Message, Partial: *view.Partial,
		})
	}
	// 件数の上限まで読んだか、大きさで切ったら、残りがある
	batch.Full = len(batch.Entries) > 0 && (views[0].Fetched == tailRows || views[0].Fetched > len(batch.Entries))
	return batch, nil
}
