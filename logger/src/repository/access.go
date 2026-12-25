package repository

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/logger/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// accessLogsTable は、アクセスログを書くテーブルの名前。
const accessLogsTable = "access_logs"

// AccessRepository は、アクセスログの書き込みと、Route の持ち主の読み込みを持つ。
type AccessRepository struct {
	*PartitionedTable
}

// NewAccessRepository は AccessRepository を作る。lockTimeout は、子の表を作る、捨てるときのロックを待つ上限。
func NewAccessRepository(db *gorm.DB, lockTimeout time.Duration) *AccessRepository {
	return &AccessRepository{PartitionedTable: NewPartitionedTable(db, accessLogsTable, lockTimeout)}
}

// accessColumns は、logger が書く access_logs の列を、列ごとの配列(文字列表現)にしたもの(id は DB が決める)。
type accessColumns struct {
	Time, TenantID, RouteID, WorkloadID, Method, Host, Path, Status, DurationMicros, SentBytes, ClientIP []string
}

// TableName は、書くテーブルの名前を返す(列を書くサービスの確認が、この型を logger の書く表として読む)。
func (accessColumns) TableName() string {
	return "access_logs"
}

// add は、1行を各列に足す。
func (columns *accessColumns) add(access model.Access) {
	columns.Time = append(columns.Time, access.Time.UTC().Format(time.RFC3339Nano))
	columns.TenantID = append(columns.TenantID, access.Owner.TenantID.String())
	columns.RouteID = append(columns.RouteID, access.RouteID.String())
	columns.WorkloadID = append(columns.WorkloadID, access.Owner.WorkloadID.String())
	columns.Method = append(columns.Method, access.Method)
	columns.Host = append(columns.Host, access.Host)
	columns.Path = append(columns.Path, access.Path)
	columns.Status = append(columns.Status, strconv.Itoa(access.Status))
	columns.DurationMicros = append(columns.DurationMicros, strconv.FormatInt(access.Duration.Microseconds(), 10))
	columns.SentBytes = append(columns.SentBytes, strconv.FormatInt(access.SentBytes, 10))
	columns.ClientIP = append(columns.ClientIP, access.ClientIP)
}

// insertAccessStatement は、列ごとの配列を行にして書く文。空の client_ip は NULL にする。
const insertAccessStatement = `INSERT INTO access_logs (time, tenant_id, route_id, workload_id, method, host, path, status, duration_micros, sent_bytes, client_ip)
	SELECT time, tenant_id, route_id, workload_id, method, host, path, status, duration_micros, sent_bytes, nullif(client_ip, '')
	FROM unnest(?::timestamptz[], ?::uuid[], ?::uuid[], ?::uuid[], ?::text[], ?::text[], ?::text[], ?::int[], ?::bigint[], ?::bigint[], ?::text[])
		AS item(time, tenant_id, route_id, workload_id, method, host, path, status, duration_micros, sent_bytes, client_ip)`

// InsertAccesses は、まとめて書く。全部入るか、全部入らないか。日のパーティションが無ければ model.ErrPartitionMissing を返す。
func (repo *AccessRepository) InsertAccesses(ctx context.Context, accesses []model.Access) error {
	var columns accessColumns
	for _, access := range accesses {
		columns.add(access)
	}
	err := repo.db.WithContext(ctx).Exec(insertAccessStatement,
		literal(columns.Time), literal(columns.TenantID), literal(columns.RouteID), literal(columns.WorkloadID), literal(columns.Method),
		literal(columns.Host), literal(columns.Path), literal(columns.Status), literal(columns.DurationMicros), literal(columns.SentBytes),
		literal(columns.ClientIP)).Error
	if err != nil {
		if repo.isMissingPartition(err) {
			return model.ErrPartitionMissing
		}
		return fmt.Errorf("access_logs への書き込み: %w", err)
	}
	return nil
}

// routeOwnerView は、routes から読む、Route の持ち主。
type routeOwnerView struct {
	ID         string `gorm:"column:id"`
	TenantID   string `gorm:"column:tenant_id"`
	WorkloadID string `gorm:"column:workload_id"`
}

// RouteOwners は、ids のうち、ある Route の持ち主を返す。無いものは、結果に入らない。
func (repo *AccessRepository) RouteOwners(ctx context.Context, ids []sharedmodel.RouteID) (map[sharedmodel.RouteID]model.RouteOwner, error) {
	texts := make([]string, 0, len(ids))
	for _, id := range ids {
		texts = append(texts, id.String())
	}
	var views []routeOwnerView
	err := repo.db.WithContext(ctx).Raw("SELECT id, tenant_id, workload_id FROM routes WHERE id = ANY(?::uuid[])", literal(texts)).Scan(&views).Error
	if err != nil {
		return nil, fmt.Errorf("routes の読み込み: %w", err)
	}
	owners := make(map[sharedmodel.RouteID]model.RouteOwner, len(views))
	for _, view := range views {
		owners[sharedmodel.RouteID(view.ID)] = model.RouteOwner{TenantID: sharedmodel.TenantID(view.TenantID), WorkloadID: sharedmodel.WorkloadID(view.WorkloadID)}
	}
	return owners, nil
}
