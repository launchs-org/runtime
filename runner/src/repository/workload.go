package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// workloadNameConstraint は、Tenant の中で name を一意にする制約の名前(migrate/migration/00003_workloads.sql)。
// 一意制約の違反のうち、name の重複だけを model.ErrNameTaken に変えるために、名前まで見る。
const workloadNameConstraint = "workloads_tenant_name_unique"

// WorkloadRepository は、runner が使う workloads と specs テーブルの操作。
type WorkloadRepository struct {
	db *gorm.DB
}

// NewWorkloadRepository は WorkloadRepository を作る。
func NewWorkloadRepository(db *gorm.DB) *WorkloadRepository {
	return &WorkloadRepository{db: db}
}

// lockTenant は、Tenant の行をロックして読む。無ければ model.ErrTenantNotFound。
// strength はロックの強さ(clause.LockingStrengthUpdate か clause.LockingStrengthShare)。
// Workload の変更は、いつも Tenant を先にロックする(Tenant → Workload の順番。dev-docs/database.md の「同時の要求の扱い」)。
func lockTenant(tx *gorm.DB, id sharedmodel.TenantID, strength string) (model.Tenant, error) {
	var view tenantView
	err := tx.Table(tenantsTable).Clauses(clause.Locking{Strength: strength}).Where("id = ?", id.String()).Take(&view).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Tenant{}, model.ErrTenantNotFound
	}
	if err != nil {
		return model.Tenant{}, fmt.Errorf("tenants のロック: %w", err)
	}
	return model.RestoreTenant(view.record()), nil
}

// Create は、1つのトランザクションの中で、Tenant をロックし、Workload の数を数えて上限を確かめ、Workload と Spec(v1)を保存する。
// Tenant を FOR UPDATE でロックするので、同じ Tenant への同時の作成は順番に処理され、上限を超えない。
// workloads と specs は互いに外部キーを持つので、specs への外部キーはコミットのときに確かめられる。
// status などの watcher の列は書かず、NULL のままにする。
func (repo *WorkloadRepository) Create(ctx context.Context, workload model.Workload, spec model.SpecRecord) error {
	specRow, err := newSpecRow(spec)
	if err != nil {
		return err
	}
	row := newWorkloadRow(workload)
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenant, err := lockTenant(tx, workload.TenantID(), clause.LockingStrengthUpdate)
		if err != nil {
			return err
		}
		// 削除中の行も、消え終わるまで数える(Kubernetes ではまだ動いているため)
		var existing int64
		if err := tx.Table("workloads").Where("tenant_id = ?", row.TenantID).Count(&existing).Error; err != nil {
			return fmt.Errorf("workloads の数の取得: %w", err)
		}
		if err := tenant.AdmitWorkload(int(existing)); err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return translateInsertError(err)
		}
		if err := tx.Create(&specRow).Error; err != nil {
			return fmt.Errorf("specs の挿入: %w", err)
		}
		return nil
	})
}

// translateInsertError は、workloads への挿入の失敗を変える。
// name の一意制約の違反だけを ErrNameTaken にし、他の一意制約(ID の重複など)は、そのままエラーにする。
func translateInsertError(err error) error {
	var pgErr *pgconn.PgError
	if errors.Is(err, gorm.ErrDuplicatedKey) && errors.As(err, &pgErr) && pgErr.ConstraintName == workloadNameConstraint {
		return model.ErrNameTaken
	}
	return fmt.Errorf("workloads の挿入: %w", err)
}

// workloadQuery は、Workload を読む問い合わせ。Tenant と、今の版の Spec を結合して、状態の導出に要る値も読む。
func workloadQuery(db *gorm.DB) *gorm.DB {
	return db.Table(workloadsTable).Select(workloadColumns).
		Joins("JOIN tenants AS t ON t.id = w.tenant_id").
		Joins("LEFT JOIN specs AS s ON s.workload_id = w.id AND s.version = w.spec_version")
}

// Get は Workload を読む。無ければ model.ErrWorkloadNotFound。
func (repo *WorkloadRepository) Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	var view workloadView
	err := workloadQuery(repo.db.WithContext(ctx)).Where("w.id = ?", id.String()).Take(&view).Error
	return restoreWorkload(view, err)
}

// restoreWorkload は、読んだ行と、読んだときのエラーから、Workload か適切なエラーを返す。
func restoreWorkload(view workloadView, err error) (model.Workload, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Workload{}, model.ErrWorkloadNotFound
	}
	if err != nil {
		return model.Workload{}, fmt.Errorf("workloads の読み込み: %w", err)
	}
	record, err := view.record()
	if err != nil {
		return model.Workload{}, err
	}
	return model.RestoreWorkload(record), nil
}

// List は、Tenant の中の Workload を、作った順(created_at、id)に、cursor の続きから最大 limit 件読む。
// created_at が同じ行があっても、id で順番が決まるので、抜けも重複も起きない。Tenant が無ければ model.ErrTenantNotFound。
func (repo *WorkloadRepository) List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.WorkloadCursor, limit int) ([]model.Workload, error) {
	db := repo.db.WithContext(ctx)
	if _, err := readTenant(db, tenantID); err != nil {
		return nil, err
	}
	query := workloadQuery(db).Where("w.tenant_id = ?", tenantID.String()).Order("w.created_at, w.id").Limit(limit)
	if after != nil {
		query = query.Where("(w.created_at, w.id) > (?, ?)", after.CreatedAt, after.ID.String())
	}
	var views []workloadView
	if err := query.Find(&views).Error; err != nil {
		return nil, fmt.Errorf("workloads の一覧の読み込み: %w", err)
	}
	workloads := make([]model.Workload, 0, len(views))
	for _, view := range views {
		record, err := view.record()
		if err != nil {
			return nil, err
		}
		workloads = append(workloads, model.RestoreWorkload(record))
	}
	return workloads, nil
}

// Update は、1つのトランザクションの中で、Tenant を FOR SHARE、Workload を FOR UPDATE でロックして読み、change を適用して保存する。
// ロックの順番は Tenant → Workload。Tenant の削除の受け付け(Tenant を FOR UPDATE でロックする)と、
// 同時に走っても、削除中の Tenant の中を変えてしまわない。
// 書くのは runner の列だけ(Select で列を指す)。status などの watcher の列には触れない。
func (repo *WorkloadRepository) Update(ctx context.Context, id sharedmodel.WorkloadID, change func(workload *model.Workload) error) (model.Workload, error) {
	var updated model.Workload
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// ロックの順番を守るため、Tenant の ID を、ロックせずに先に読む(Workload の Tenant は変わらない)
		var owner struct {
			TenantID string `gorm:"column:tenant_id"`
		}
		if err := tx.Table("workloads").Select("tenant_id").Where("id = ?", id.String()).Take(&owner).Error; err != nil {
			return missingAs(err, model.ErrWorkloadNotFound, "workloads の Tenant の取得")
		}
		if _, err := lockTenant(tx, sharedmodel.TenantID(owner.TenantID), clause.LockingStrengthShare); err != nil {
			return err
		}
		var view workloadView
		err := workloadQuery(tx).Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate, Table: clause.Table{Name: "w"}}).
			Where("w.id = ?", id.String()).Take(&view).Error
		workload, err := restoreWorkload(view, err)
		if err != nil {
			return err
		}
		if err := change(&workload); err != nil {
			return err
		}
		row := newWorkloadRow(workload)
		columns := []string{"count", "generation", "delete_requested_at", "updated_at"}
		if err := tx.Model(&workloadRow{}).Where("id = ?", row.ID).Select(columns).Updates(&row).Error; err != nil {
			return fmt.Errorf("workloads の更新: %w", err)
		}
		updated = workload
		return nil
	})
	if err != nil {
		return model.Workload{}, err
	}
	return updated, nil
}

// missingAs は、行が無いときのエラー(gorm.ErrRecordNotFound)を missing に変え、他のエラーは action を付けて包む。
func missingAs(err, missing error, action string) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return missing
	}
	return fmt.Errorf("%s: %w", action, err)
}
