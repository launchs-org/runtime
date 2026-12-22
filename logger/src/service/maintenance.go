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

// orphanMaxBatches は、1回の仕事で消す回数の上限。溜まっていても、1回の仕事が長く続かないようにし、続きは次の回に回す。
const orphanMaxBatches = 100

// PartitionManager は、パーティションの作成と一覧と削除、消した Tenant のログの削除を持つ(repository.LogRepository)。
type PartitionManager interface {
	// EnsurePartitions は日ごとの子の表を、無いものだけ作る。
	EnsurePartitions(ctx context.Context, days []model.Day) error
	// ListPartitions は、子の表の日を返す。
	ListPartitions(ctx context.Context) ([]model.Day, error)
	// DropPartition は、日の子の表を捨てる。ロックを取れなければ、捨てずに false を返す。
	DropPartition(ctx context.Context, day model.Day) (bool, error)
	// DeleteOrphanedTenantLogs は、無い Tenant のログを limit 行まで消し、消した数を返す。
	DeleteOrphanedTenantLogs(ctx context.Context, limit int) (int64, error)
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
	for _, day := range days {
		if !step.retention.Expired(day, now) {
			continue
		}
		dropped, err := step.store.DropPartition(ctx, day)
		if err != nil {
			return err
		}
		if !dropped {
			slog.WarnContext(ctx, "ロックを取れなかったので、古いパーティションを次の回に回します", "partition", day.Name())
			continue
		}
		slog.InfoContext(ctx, "保存期間を過ぎたパーティションを捨てました", "partition", day.Name())
	}
	return nil
}

// OrphanStep は、消えた Tenant のログを、小さく分けて消す(リーダーだけが行う)。
type OrphanStep struct {
	store PartitionManager
}

// NewOrphanStep は OrphanStep を作る。
func NewOrphanStep(store PartitionManager) *OrphanStep {
	return &OrphanStep{store: store}
}

// Name は仕事の名前を返す。
func (step *OrphanStep) Name() string { return "orphans" }

// Run は、tenants に無い Tenant のログを消す。1回の仕事で消す量には上限があり、残りは次の回に消す。
func (step *OrphanStep) Run(ctx context.Context) error {
	var total int64
	for batch := 0; batch < orphanMaxBatches; batch++ {
		deleted, err := step.store.DeleteOrphanedTenantLogs(ctx, orphanBatchSize)
		if err != nil {
			return err
		}
		total += deleted
		if deleted < orphanBatchSize {
			break
		}
	}
	if total > 0 {
		slog.InfoContext(ctx, "消した Tenant のログを消しました", "rows", total)
	}
	return nil
}
