package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// staleKeyCondition は、使えなくしてよい鍵の条件(k が鍵、w が Workload)。
// 今の版への反映が終わるまでは、古いひな形の Pod がまた作られることがあるので、使えるままにする。
const staleKeyCondition = "k.revoked_at IS NULL AND k.spec_version <> w.spec_version AND w.settled_generation = w.generation AND w.delete_requested_at IS NULL"

// staleKeyView は、使えなくする候補の鍵の行。書き込みには使わない。
type staleKeyView struct {
	ID          string `gorm:"column:id"`
	WorkloadID  string `gorm:"column:workload_id"`
	TenantID    string `gorm:"column:tenant_id"`
	SpecVersion int    `gorm:"column:spec_version"`
}

// APIKeyRepository は、Workload の鍵を使えなくする。
type APIKeyRepository struct {
	db *gorm.DB
}

// NewAPIKeyRepository は APIKeyRepository を作る。
func NewAPIKeyRepository(db *gorm.DB) *APIKeyRepository {
	return &APIKeyRepository{db: db}
}

// ListStale は、使えるままになっている、今の版ではない版の鍵を返す。
func (repo *APIKeyRepository) ListStale(ctx context.Context) ([]model.StaleKey, error) {
	var views []staleKeyView
	err := repo.db.WithContext(ctx).Table("workload_api_keys AS k").Select("k.id, k.workload_id, k.spec_version, w.tenant_id").
		Joins("JOIN workloads w ON w.id = k.workload_id").Where(staleKeyCondition).Order("k.created_at, k.id").Find(&views).Error
	if err != nil {
		return nil, fmt.Errorf("workload_api_keys の読み込み: %w", err)
	}
	keys := make([]model.StaleKey, 0, len(views))
	for _, view := range views {
		keys = append(keys, model.StaleKey{
			ID: view.ID, WorkloadID: sharedmodel.WorkloadID(view.WorkloadID), TenantID: sharedmodel.TenantID(view.TenantID), SpecVersion: view.SpecVersion,
		})
	}
	return keys, nil
}

// Revoke は、鍵を使えなくする。使えなくしたら true。
// Pod を読んでいる間に巻き戻されて、その版がまた今の版になっていることがあるので、条件を同じ文でもう一度確かめる。
func (repo *APIKeyRepository) Revoke(ctx context.Context, id string, now time.Time) (bool, error) {
	result := repo.db.WithContext(ctx).Exec("UPDATE workload_api_keys k SET revoked_at = ? FROM workloads w WHERE k.id = ? AND w.id = k.workload_id AND "+staleKeyCondition, now.UTC(), id)
	if result.Error != nil {
		return false, fmt.Errorf("workload_api_keys の更新: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}
