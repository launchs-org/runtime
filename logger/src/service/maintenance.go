package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/launchs-org/logger/model"
)

// aheadDays は、先の日のパーティションを、今日から何日先まで作っておくか。
// 日付が変わる瞬間や、logger が止まっている間にも、行が入れるようにするため。
const aheadDays = 2

// orphanBatchSize は、消した Tenant のログを、1回の DELETE で消す行の数。大きなロックと長いトランザクションを避けるため、小さくする。
const orphanBatchSize = 1000

// maxClockSkew は、logger の時計と DB の時計の違いの上限。これを超えたら、古いパーティションを捨てない。
// logger の時計が進んでいると、まだ要るログを捨ててしまうため(捨てたものは戻せない)。
const maxClockSkew = 5 * time.Minute

// PartitionManager は、パーティションの作成と一覧と削除、消した Tenant のログの削除を持つ(repository.LogRepository)。
type PartitionManager interface {
	// TableName は、片付ける表の名前を返す(ログ用)。
	TableName() string
	// EnsurePartitions は日ごとの子の表を、無いものだけ作る。
	EnsurePartitions(ctx context.Context, days []model.Day) error
	// ListPartitions は、子の表の日を返す。
	ListPartitions(ctx context.Context) ([]model.Day, error)
	// DropPartition は、日の子の表を捨てる。ロックを取れなければ、捨てずに false を返す。
	DropPartition(ctx context.Context, day model.Day) (bool, error)
	// OrphanedTenants は、表にあって tenants に無い Tenant の ID を返す(索引の飛ばし読みで集め、ログの全体は読まない)。
	OrphanedTenants(ctx context.Context) ([]string, error)
	// DeleteTenantLogs は、Tenant のログを limit 行まで消し、消した数を返す。
	DeleteTenantLogs(ctx context.Context, tenantID string, limit int) (int64, error)
	// DatabaseTime は、DB の今の時刻を返す。
	DatabaseTime(ctx context.Context) (time.Time, error)
}

// PartitionStep は、先の日のパーティションを作る(リーダーだけが行う)。
type PartitionStep struct {
	store PartitionManager
	now   func() time.Time
}

// NewPartitionStep は PartitionStep を作る。
func NewPartitionStep(store PartitionManager, now func() time.Time) *PartitionStep {
	return &PartitionStep{store: store, now: now}
}

// Name は仕事の名前を返す。
func (step *PartitionStep) Name() string { return "partitions" }

// Run は、今日から aheadDays 日先までのパーティションを、無ければ作る。
func (step *PartitionStep) Run(ctx context.Context) error {
	today := model.NewDay(step.now())
	days := make([]model.Day, 0, aheadDays+1)
	for offset := 0; offset <= aheadDays; offset++ {
		days = append(days, today.AddDays(offset))
	}
	return step.store.EnsurePartitions(ctx, days)
}

// ExpireStep は、保存期間を過ぎた日のパーティションを丸ごと捨てる(リーダーだけが行う)。
type ExpireStep struct {
	store     PartitionManager
	retention model.Retention
	now       func() time.Time
}

// NewExpireStep は ExpireStep を作る。
func NewExpireStep(store PartitionManager, retention model.Retention, now func() time.Time) *ExpireStep {
	return &ExpireStep{store: store, retention: retention, now: now}
}

// Name は仕事の名前を返す。
func (step *ExpireStep) Name() string { return "expire" }

// Run は、日の全部が保存期間より古いパーティションだけを捨てる。
// ロックを取れず捨てられなかった日は、次の回に回す(エラーにはしない)。
func (step *ExpireStep) Run(ctx context.Context) error {
	days, err := step.store.ListPartitions(ctx)
	if err != nil {
		return err
	}
	now := step.now()
	// 捨てる前に、DB の時計と比べる。logger の時計だけが進んでいると、まだ要るログを捨ててしまうため
	databaseNow, err := step.store.DatabaseTime(ctx)
	if err != nil {
		return err
	}
	if skew := now.Sub(databaseNow).Abs(); skew > maxClockSkew {
		slog.WarnContext(ctx, "logger の時計と DB の時計が大きく違うので、古いパーティションを捨てません", "table", step.store.TableName(), "skew_seconds", int(skew.Seconds()))
		return nil
	}
	for _, day := range days {
		if !step.retention.Expired(day, now) {
			continue
		}
		dropped, err := step.store.DropPartition(ctx, day)
		if err != nil {
			return err
		}
		if !dropped {
			slog.WarnContext(ctx, "ロックを取れなかったので、古いパーティションを次の回に回します", "partition", day.PartitionName(step.store.TableName()))
			continue
		}
		slog.InfoContext(ctx, "保存期間を過ぎたパーティションを捨てました", "partition", day.PartitionName(step.store.TableName()))
	}
	return nil
}

// OrphanStep は、消えた Tenant のログを、Tenant ごとに小さく分けて消す(リーダーだけが行う)。
type OrphanStep struct {
	stores []PartitionManager
	budget time.Duration // 1回の仕事の時間の上限(次の回までの間隔より短くする)
}

// NewOrphanStep は OrphanStep を作る。budget は、1回の仕事で消し続ける時間の上限で、stores の全部で分け合う
// (表ごとに分けると、消すものが無い表の分の時間が余るため)。先に渡したものから消す。
func NewOrphanStep(budget time.Duration, stores ...PartitionManager) *OrphanStep {
	return &OrphanStep{stores: stores, budget: budget}
}

// Name は仕事の名前を返す。
func (step *OrphanStep) Name() string { return "orphans" }

// Run は、tenants に無い Tenant のログを、消し終わるか、時間の上限になるまで消す。
// 1 時間以内に消し終える決まりを守るため、残っている間は次の回を待たずに続ける。時間の上限に達したら、残りは次の回に回す。
func (step *OrphanStep) Run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, step.budget)
	defer cancel()
	for index, store := range step.stores {
		if err := cleanOrphans(ctx, store); err != nil {
			// 前の表で時間を使い切っていたら、残りは次の回に回す
			if index > 0 && ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
	return nil
}

// cleanOrphans は、1つの表から、消えた Tenant のログを消す。消す Tenant は、索引の飛ばし読みで集める。
func cleanOrphans(ctx context.Context, store PartitionManager) error {
	tenants, err := store.OrphanedTenants(ctx)
	if err != nil {
		return err
	}
	var total int64
	defer func() {
		if total > 0 {
			slog.InfoContext(context.WithoutCancel(ctx), "消した Tenant のログを消しました", "table", store.TableName(), "rows", total)
		}
	}()
	for _, tenantID := range tenants {
		for {
			deleted, err := store.DeleteTenantLogs(ctx, tenantID, orphanBatchSize)
			if err != nil {
				if ctx.Err() != nil {
					return nil // 時間の上限か停止。残りは次の回に回す
				}
				return err
			}
			total += deleted
			if deleted < orphanBatchSize {
				break
			}
		}
	}
	return nil
}
