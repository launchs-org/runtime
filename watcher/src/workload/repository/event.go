package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/workload/model"
)

// workloadEventsTable は、状態の履歴のテーブルの名前。
const workloadEventsTable = "workload_events"

// workloadEventRow は、workload_events に足す1行。id は DB が振る。watcher のほかの表と同じく、書くときに Table で指す。
type workloadEventRow struct {
	WorkloadID         string    `gorm:"column:workload_id"`
	Time               time.Time `gorm:"column:time"`
	PreviousStatus     *string   `gorm:"column:previous_status"`
	PreviousReadyCount *int      `gorm:"column:previous_ready_count"`
	Status             string    `gorm:"column:status"`
	ReadyCount         int       `gorm:"column:ready_count"`
	Count              *int      `gorm:"column:count"`
	SpecVersion        int       `gorm:"column:spec_version"`
	RestartGeneration  *int      `gorm:"column:restart_generation"`
	Reasons            string    `gorm:"column:reasons;type:jsonb"`
}

// updateWithEvent は、Workload の状態の列を書き、event があれば、同じトランザクションで履歴に足す。
// 別々に書くと、状態だけが変わって、いつ変わったかが残らないことがあるため。
//
// event があるときは、判断に使った前の状態が、今の行と同じときだけ書く。リーダーが重なって、もう1台が先に書いていれば、
// 書かずに、次の回に読み直して判断し直す。前の状態が同じでも、もう1台が同じ変化を残していることがあるので、直前の1件と同じなら足さない。
func (repo *WorkloadRepository) updateWithEvent(ctx context.Context, id sharedmodel.WorkloadID, event *model.WorkloadEvent,
	condition func(tx *gorm.DB) *gorm.DB, columns map[string]any) error {
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		update := condition(tx.Table(workloadsTable).Where("id = ?", id.String()))
		if event != nil {
			update = update.Where("status IS NOT DISTINCT FROM ? AND ready_count IS NOT DISTINCT FROM ?", event.PreviousStatus, event.PreviousReadyCount)
		}
		result := update.Updates(columns)
		if result.Error != nil {
			return fmt.Errorf("workloads の状態の書き込み: %w", result.Error)
		}
		if event == nil || result.RowsAffected == 0 {
			return nil
		}
		reasons, err := json.Marshal(append([]model.Reason{}, event.Reasons...))
		if err != nil {
			return fmt.Errorf("reasons の変換: %w", err)
		}
		row := workloadEventRow{
			WorkloadID: id.String(), Time: event.At.UTC(), PreviousStatus: event.PreviousStatus, PreviousReadyCount: event.PreviousReadyCount,
			Status: event.Status, ReadyCount: event.ReadyCount, Count: event.Count, SpecVersion: event.SpecVersion,
			RestartGeneration: event.RestartGeneration, Reasons: string(reasons),
		}
		return row.append(tx)
	})
}

// append は、直前の1件と中身が違うときだけ、履歴に足す。同じ Workload の行を更新した後に呼ぶ
// (行のロックで、重なったリーダーが順番に通るため)。
func (row workloadEventRow) append(tx *gorm.DB) error {
	last := tx.Table(workloadEventsTable).Where("workload_id = ?", row.WorkloadID).Order("time DESC, id DESC").Limit(1)
	var same int64
	err := tx.Table("(?) AS last", last).
		Where("status = ? AND ready_count = ? AND spec_version = ? AND reasons = ?::jsonb", row.Status, row.ReadyCount, row.SpecVersion, row.Reasons).
		Where("count IS NOT DISTINCT FROM ? AND restart_generation IS NOT DISTINCT FROM ?", row.Count, row.RestartGeneration).
		Count(&same).Error
	if err != nil {
		return fmt.Errorf("workload_events の読み込み: %w", err)
	}
	if same > 0 {
		return nil
	}
	if err := tx.Table(workloadEventsTable).Create(&row).Error; err != nil {
		return fmt.Errorf("workload_events の書き込み: %w", err)
	}
	return nil
}
