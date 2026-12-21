//go:build dbtest

package repository

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// tenantID は、テストで使う Tenant の ID。
const tenantID = sharedmodel.TenantID("0190a1b2-0000-7000-8000-000000000001")

// openWithTenant は、使い捨ての DB に接続し、runner が書いたのと同じ形の Tenant の行を1つ入れる。
func openWithTenant(test *testing.T, deleteRequested bool) *gorm.DB {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	deleteRequestedAt := any(nil)
	if deleteRequested {
		deleteRequestedAt = time.Now()
	}
	err = db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, delete_requested_at, created_at, updated_at)
		VALUES (?, 'org-1', ?, 1, 2, 3, 4, 5, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`,
		tenantID.String(), tenantID.Namespace(), deleteRequestedAt).Error
	if err != nil {
		test.Fatal(err)
	}
	return db
}

// TestTenantRepository_List は、行を読めることを確かめる。
func TestTenantRepository_List(test *testing.T) {
	repo := NewTenantRepository(openWithTenant(test, true))
	tenants, err := repo.List(test.Context())
	if err != nil || len(tenants) != 1 {
		test.Fatalf("1 件のはずが %d 件、%v でした", len(tenants), err)
	}
	if tenants[0].ID != tenantID || !tenants[0].DeleteRequested || tenants[0].Status != nil {
		test.Errorf("読んだ値が違います: %+v", tenants[0])
	}
}

// TestTenantRepository_UpdateStatus は、状態と理由だけを書き、runner の列に触れないことを確かめる。
func TestTenantRepository_UpdateStatus(test *testing.T) {
	db := openWithTenant(test, false)
	repo := NewTenantRepository(db)
	reason := "待っています"
	if err := repo.UpdateStatus(test.Context(), tenantID, model.TenantState{Status: model.StatusCreating, Reason: &reason}); err != nil {
		test.Fatal(err)
	}
	var row struct {
		Status    string
		Reason    *string
		Name      string
		UpdatedAt time.Time
		Quota     int `gorm:"column:quota_cpu_millis"`
	}
	if err := db.Raw("SELECT status, reason, name, updated_at, quota_cpu_millis FROM tenants WHERE id = ?", tenantID.String()).Scan(&row).Error; err != nil {
		test.Fatal(err)
	}
	if row.Status != "creating" || row.Reason == nil || *row.Reason != reason {
		test.Errorf("状態と理由が書かれるはずが %+v でした", row)
	}
	if row.Name != "org-1" || row.Quota != 1 || !row.UpdatedAt.Equal(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) {
		test.Errorf("runner の列(name、上限、updated_at)は変わらないはずが %+v でした", row)
	}

	// 理由が無い状態(ready)を書くと、理由は NULL に戻る
	if err := repo.UpdateStatus(test.Context(), tenantID, model.TenantState{Status: model.StatusReady}); err != nil {
		test.Fatal(err)
	}
	tenants, err := repo.List(test.Context())
	if err != nil || *tenants[0].Status != "ready" || tenants[0].Reason != nil {
		test.Errorf("ready で理由が NULL のはずが %+v、%v でした", tenants[0], err)
	}
}

// TestTenantRepository_UpdateStatusConstraint は、決まっていない状態の値を DB が断ることを確かめる。
func TestTenantRepository_UpdateStatusConstraint(test *testing.T) {
	repo := NewTenantRepository(openWithTenant(test, false))
	if err := repo.UpdateStatus(test.Context(), tenantID, model.TenantState{Status: "deleting"}); err == nil {
		test.Error("deleting は status 列に書けないはずです(削除は delete_requested_at で表す)")
	}
}

// TestTenantRepository_Delete は、行を消せることを確かめる。
func TestTenantRepository_Delete(test *testing.T) {
	repo := NewTenantRepository(openWithTenant(test, true))
	if err := repo.Delete(test.Context(), tenantID); err != nil {
		test.Fatal(err)
	}
	if tenants, err := repo.List(test.Context()); err != nil || len(tenants) != 0 {
		test.Errorf("行が消えるはずが %d 件、%v でした", len(tenants), err)
	}
}
