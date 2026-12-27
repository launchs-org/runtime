package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Scale は台数を変える。Spec は作らない。
// 反映は reconciler が行うので、台数がそろうまで status は progressing のまま(watcher が決める)。
// 削除中の Workload と、削除中の Tenant の中の Workload は 409(deleting)。
func (svc *WorkloadService) Scale(ctx context.Context, id sharedmodel.WorkloadID, rawCount *int) (model.Workload, error) {
	count, err := model.NewCount(rawCount, svc.limits)
	if err != nil {
		return model.Workload{}, err
	}
	workload, err := svc.store.Update(ctx, id, func(workload *model.Workload) error {
		return workload.Scale(count, svc.now())
	})
	if err != nil {
		return model.Workload{}, fmt.Errorf("Workload の台数の変更: %w", err)
	}
	return workload, nil
}

// Delete は Workload の削除を受け付ける。削除中にもう一度呼んでも、そのまま成功する(時刻は変わらない)。
// 実際に消すのは reconciler(Deployment などの削除)と watcher(消え終わった後の行の削除)。
// Tenant が削除中でも受け付ける。
func (svc *WorkloadService) Delete(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	workload, err := svc.store.Update(ctx, id, func(workload *model.Workload) error {
		if err := workload.CheckDeletable(); err != nil {
			return err
		}
		workload.RequestDelete(svc.now())
		return nil
	})
	if err != nil {
		return model.Workload{}, fmt.Errorf("Workload の削除の受け付け: %w", err)
	}
	return workload, nil
}

// Restart は、中身を変えずに入れ替える(再起動)ことを受け付ける。Spec は作らない。
// 入れ替えは reconciler が行い(Pod のひな形の注釈を変える)、終わったかは watcher が見る。
// 削除中の Workload と、削除中の Tenant の中の Workload は 409(deleting)。
func (svc *WorkloadService) Restart(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	workload, err := svc.store.Update(ctx, id, func(workload *model.Workload) error {
		return workload.Restart(svc.now())
	})
	if err != nil {
		return model.Workload{}, fmt.Errorf("Workload の再起動の受け付け: %w", err)
	}
	return workload, nil
}
