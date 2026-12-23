package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Rollback は、動かす版を、これまでの版のどれかに向け直す。新しい版は作らない。
// 今の版を指したときは、何も書かずに今の Workload を返す。版が無ければ model.ErrSpecNotFound。
// 戻した先の中身は確かめ直さない(Volume と、Route が使うポートだけは、store がロックの中で確かめる)。
func (svc *WorkloadService) Rollback(ctx context.Context, id sharedmodel.WorkloadID, version model.SpecVersion) (model.Workload, error) {
	workload, err := svc.store.Rollback(ctx, id, version.Int(), func(workload *model.Workload, target *model.SpecRecord) error {
		return workload.Rollback(version.Int(), target, svc.now())
	})
	if err != nil {
		return model.Workload{}, fmt.Errorf("巻き戻しの保存: %w", err)
	}
	return workload, nil
}
