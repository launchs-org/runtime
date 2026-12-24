package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// apiKeyRow は、workload_api_keys の行のうち、reconciler が書く列(dev-docs/database.md)。revoked_at は watcher が書く。
type apiKeyRow struct {
	ID          string    `gorm:"column:id;primaryKey"`
	WorkloadID  string    `gorm:"column:workload_id"`
	SpecVersion int       `gorm:"column:spec_version"`
	TokenHash   []byte    `gorm:"column:token_hash"`
	CreatedAt   time.Time `gorm:"column:created_at"`
}

// TableName は GORM に、この構造体が workload_api_keys テーブルの行であることを伝える。
func (apiKeyRow) TableName() string { return "workload_api_keys" }

// APIKeyRepository は、Workload の鍵の行を読み書きする。
type APIKeyRepository struct {
	db *gorm.DB
}

// NewAPIKeyRepository は APIKeyRepository を作る。
func NewAPIKeyRepository(db *gorm.DB) *APIKeyRepository {
	return &APIKeyRepository{db: db}
}

// Active は、その版の使える鍵を返す。無ければ false。
func (repo *APIKeyRepository) Active(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.APIKeyRecord, bool, error) {
	var rows []apiKeyRow
	err := repo.db.WithContext(ctx).Where("workload_id = ? AND spec_version = ? AND revoked_at IS NULL", id.String(), version).Limit(1).Find(&rows).Error
	if err != nil {
		return model.APIKeyRecord{}, false, fmt.Errorf("workload_api_keys の読み込み: %w", err)
	}
	if len(rows) == 0 {
		return model.APIKeyRecord{}, false, nil
	}
	return model.APIKeyRecord{ID: rows[0].ID, TokenHash: rows[0].TokenHash}, true, nil
}

// Create は、鍵の行を作る。その版の使える鍵がもうあれば(リーダーが重なったとき)、何もしない。
func (repo *APIKeyRepository) Create(ctx context.Context, id sharedmodel.WorkloadID, version int, key model.APIKeyRecord, now time.Time) error {
	row := apiKeyRow{ID: key.ID, WorkloadID: id.String(), SpecVersion: version, TokenHash: key.TokenHash, CreatedAt: now.UTC()}
	if err := repo.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return fmt.Errorf("workload_api_keys の作成: %w", err)
	}
	return nil
}
