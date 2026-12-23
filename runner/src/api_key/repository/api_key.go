// Package repository は、鍵の確認に要る行を読む。
package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/api_key/model"
	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	sharedmodel "github.com/launchs-org/shared/model"
)

// apiKeyView は、鍵の確認に要る列。書くのは reconciler と watcher なので、読むだけ。
type apiKeyView struct {
	ID          string `gorm:"column:id"`
	TokenHash   []byte `gorm:"column:token_hash"`
	TenantID    string `gorm:"column:tenant_id"`
	Permissions []byte `gorm:"column:api_permissions"`
}

// APIKeyRepository は、Workload の鍵を読む。
type APIKeyRepository struct {
	db *gorm.DB
}

// NewAPIKeyRepository は APIKeyRepository を作る。
func NewAPIKeyRepository(db *gorm.DB) *APIKeyRepository {
	return &APIKeyRepository{db: db}
}

// Find は、使える鍵を ID で探す。権限は、その鍵の版の Spec のもの(ローリング更新の間、Instance は自分の版の権限で動くため)。
// 無い、使えなくした、Workload か Tenant が削除中、終わった job の鍵なら auth.ErrUnauthorized。
func (repo *APIKeyRepository) Find(ctx context.Context, id string) (model.APIKeyRecord, error) {
	var view apiKeyView
	err := repo.db.WithContext(ctx).Table("workload_api_keys AS k").
		Select("k.id, k.token_hash, w.tenant_id, s.api_permissions").
		Joins("JOIN workloads w ON w.id = k.workload_id").
		Joins("JOIN tenants t ON t.id = w.tenant_id").
		Joins("JOIN specs s ON s.workload_id = k.workload_id AND s.version = k.spec_version").
		Where("k.id = ? AND k.revoked_at IS NULL AND w.delete_requested_at IS NULL AND w.finished_at IS NULL AND t.delete_requested_at IS NULL", id).
		Take(&view).Error
	if err != nil {
		return model.APIKeyRecord{}, table.MissingAs(err, auth.ErrUnauthorized, "workload_api_keys の読み込み")
	}
	record := model.APIKeyRecord{ID: view.ID, TokenHash: view.TokenHash, TenantID: sharedmodel.TenantID(view.TenantID)}
	if len(view.Permissions) > 0 {
		if err := json.Unmarshal(view.Permissions, &record.Permissions); err != nil {
			return model.APIKeyRecord{}, fmt.Errorf("specs の api_permissions を読めません: %w", err)
		}
	}
	return record, nil
}

// Target は、Workload の Tenant と name を返す(権限の対象かを確かめるため)。無ければ rule.ErrWorkloadNotFound。
func (repo *APIKeyRepository) Target(ctx context.Context, id sharedmodel.WorkloadID) (sharedmodel.TenantID, string, error) {
	var view struct {
		TenantID string `gorm:"column:tenant_id"`
		Name     string `gorm:"column:name"`
	}
	err := repo.db.WithContext(ctx).Table("workloads").Select("tenant_id, name").Where("id = ?", id.String()).Take(&view).Error
	if err != nil {
		return "", "", table.MissingAs(err, rule.ErrWorkloadNotFound, "workloads の読み込み")
	}
	return sharedmodel.TenantID(view.TenantID), view.Name, nil
}
