package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/base/table"
	"github.com/launchs-org/runner/workload/model"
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

// lockTenant は、Tenant の行をロックして、Workload を作れるかの判断に要る列だけを読む。無ければ rule.ErrTenantNotFound。
// strength はロックの強さ(clause.LockingStrengthUpdate か clause.LockingStrengthShare)。
// Workload の変更は、いつも Tenant を先にロックする(Tenant → Workload の順番。dev-docs/database.md の「同時の要求の扱い」)。
func lockTenant(tx *gorm.DB, id sharedmodel.TenantID, strength string) (model.TenantRoom, error) {
	var view struct {
		DeleteRequestedAt *time.Time `gorm:"column:delete_requested_at"`
		QuotaWorkloads    int        `gorm:"column:quota_workloads"`
		QuotaVolumeGiB    int        `gorm:"column:quota_volume_gib"`
	}
	err := tx.Table("tenants").Select("delete_requested_at, quota_workloads, quota_volume_gib").
		Clauses(clause.Locking{Strength: strength}).Where("id = ?", id.String()).Take(&view).Error
	if err != nil {
		return model.TenantRoom{}, table.MissingAs(err, rule.ErrTenantNotFound, "tenants のロック")
	}
	return model.TenantRoom{Deleting: view.DeleteRequestedAt != nil, MaxWorkloads: view.QuotaWorkloads, MaxVolumeGiB: view.QuotaVolumeGiB}, nil
}

// CheckTenant は、Tenant が Workload の作成を受け付ける状態かを、ロックせずに確かめる(保存のときに、ロックして確かめ直す)。
// 無ければ rule.ErrTenantNotFound、削除中なら rule.ErrTenantDeleting。
func (repo *WorkloadRepository) CheckTenant(ctx context.Context, id sharedmodel.TenantID) error {
	deleting, err := table.TenantDeleting(repo.db.WithContext(ctx), id)
	if err != nil {
		return err
	}
	if deleting {
		return rule.ErrTenantDeleting
	}
	return nil
}

// Create は、1つのトランザクションの中で、Tenant をロックし、Workload の数を数えて上限を確かめ、Workload と Spec(v1)を保存する。
// Tenant を FOR UPDATE でロックするので、同じ Tenant への同時の作成は順番に処理され、上限を超えない。
// workloads と specs は互いに外部キーを持つので、specs への外部キーはコミットのときに確かめられる。
// status などの watcher の列は書かず、NULL のままにする。
func (repo *WorkloadRepository) Create(ctx context.Context, workload model.Workload, spec model.SpecRecord) error {
	row := newWorkloadRow(workload)
	return repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		tenant, err := lockTenant(tx, workload.TenantID(), clause.LockingStrengthUpdate)
		if err != nil {
			return err
		}
		existing, err := countWorkloads(tx, workload.TenantID())
		if err != nil {
			return err
		}
		if err := tenant.Admit(existing); err != nil {
			return err
		}
		// 名前の重複を、mounts の確認より先に断る。作成を送り直した PaaS に、volume_in_use ではなく name_taken を返すため
		// (Tenant をロックしているので、この後で同じ name は増えない)
		var sameName int64
		if err := tx.Table("workloads").Where("tenant_id = ? AND name = ?", row.TenantID, row.Name).Count(&sameName).Error; err != nil {
			return fmt.Errorf("workloads の name の確認: %w", err)
		}
		if sameName > 0 {
			return model.ErrNameTaken
		}
		if err := lockedVolumes(tx, workload.TenantID(), spec.Mounts); err != nil {
			return err
		}
		if err := checkMounts(tx, workload, spec.Mounts); err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return translateInsertError(err)
		}
		return insertSpec(tx, spec)
	})
}

// countWorkloads は、Workload の数の上限に数える Workload の数を返す。
// 削除中の行も、消え終わるまで数える(Kubernetes ではまだ動いているため)。終わった job は、何も動いていないので数えない。
// 順番待ちのパイプラインの step は、終わっていない job なので数える。
func countWorkloads(tx *gorm.DB, tenantID sharedmodel.TenantID) (int, error) {
	var existing int64
	err := tx.Table("workloads").Where("tenant_id = ? AND NOT (type = 'job' AND finished_at IS NOT NULL)", tenantID.String()).Count(&existing).Error
	if err != nil {
		return 0, fmt.Errorf("workloads の数の取得: %w", err)
	}
	return int(existing), nil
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

// Get は Workload を読む。無ければ rule.ErrWorkloadNotFound。
func (repo *WorkloadRepository) Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	var view workloadView
	err := workloadQuery(repo.db.WithContext(ctx)).Where("w.id = ?", id.String()).Take(&view).Error
	return restoreWorkload(view, err)
}

// restoreWorkload は、読んだ行と、読んだときのエラーから、Workload か適切なエラーを返す。
func restoreWorkload(view workloadView, err error) (model.Workload, error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Workload{}, rule.ErrWorkloadNotFound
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
// created_at が同じ行があっても、id で順番が決まるので、抜けも重複も起きない。Tenant が無ければ rule.ErrTenantNotFound。
// names が nil でなければ、その name のものだけを読む。
func (repo *WorkloadRepository) List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.WorkloadCursor, limit int, names []string) ([]model.Workload, error) {
	db := repo.db.WithContext(ctx)
	if _, err := table.TenantDeleting(db, tenantID); err != nil {
		return nil, err
	}
	query := workloadQuery(db).Where("w.tenant_id = ?", tenantID.String()).Order("w.created_at, w.id").Limit(limit)
	if names != nil {
		query = query.Where("w.name IN ?", names)
	}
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
