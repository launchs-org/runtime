package repository

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// cleanupBatch は、1ページの件数。env と files を読むので、一度に多く読まない。
const cleanupBatch = 20

// firstID は、一覧を最初から読むときの、どの ID よりも小さい ID。
const firstID = "00000000-0000-0000-0000-000000000000"

// settledCondition は、古い版を片付けてよい Workload(w)の条件。
// 反映の途中は、古い版の Pod がまた作られることがあるので、片付けない。
const settledCondition = "w.type = 'long_running' AND w.delete_requested_at IS NULL AND w.settled_generation = w.generation"

// prunableCondition は、片付けてよい版(s)の条件。引数は、残す版の数。
// 鍵の行が残っている版は、先に鍵を片付ける(版の行を消すと、鍵の Secret の名前が分からなくなるため)。
const prunableCondition = settledCondition + ` AND s.version <> w.spec_version
	AND (SELECT count(*) FROM specs newer WHERE newer.workload_id = s.workload_id AND newer.version > s.version) >= ?
	AND NOT EXISTS (SELECT 1 FROM workload_api_keys k WHERE k.workload_id = s.workload_id AND k.spec_version = s.version)`

// oldVersionView は、片付ける版か鍵の行。名前の指紋を作るのに要る列だけを読む。
type oldVersionView struct {
	WorkloadID string    `gorm:"column:workload_id"`
	TenantID   string    `gorm:"column:tenant_id"`
	Name       string    `gorm:"column:name"`
	Version    int       `gorm:"column:version"`
	Env        []byte    `gorm:"column:env"`
	Files      []byte    `gorm:"column:files"`
	CreatedAt  time.Time `gorm:"column:created_at"`
	KeyID      string    `gorm:"column:key_id"`
}

// CleanupRepository は、DB に無いものと、古い版の片付けに使う読み書き。
type CleanupRepository struct {
	db *gorm.DB
}

// NewCleanupRepository は CleanupRepository を作る。
func NewCleanupRepository(db *gorm.DB) *CleanupRepository {
	return &CleanupRepository{db: db}
}

// ExistingIDs は、DB にある行の ID をすべて返す。削除を受け付けた行も、まだあるものとして入れる。
func (repo *CleanupRepository) ExistingIDs(ctx context.Context) (model.ExistingIDs, error) {
	ids := model.ExistingIDs{Tenants: map[string]bool{}, Workloads: map[string]bool{}, Volumes: map[string]bool{}, Routes: map[string]bool{}}
	for table, found := range map[string]map[string]bool{"tenants": ids.Tenants, "workloads": ids.Workloads, "volumes": ids.Volumes, "routes": ids.Routes} {
		var rows []string
		if err := repo.db.WithContext(ctx).Table(table).Pluck("id", &rows).Error; err != nil {
			return model.ExistingIDs{}, fmt.Errorf("%s の ID の読み込み: %w", table, err)
		}
		for _, id := range rows {
			found[id] = true
		}
	}
	return ids, nil
}

// ListOldVersions は、片付けてよい古い版を、after の続きから返す。keep は、番号の大きい方から残す数。
func (repo *CleanupRepository) ListOldVersions(ctx context.Context, keep int, after model.CleanupCursor) (model.CleanupPage, error) {
	return repo.list(ctx, repo.db.Table("specs AS s").Select("s.workload_id, w.tenant_id, w.name, s.version, s.env, s.files, s.created_at").
		Joins("JOIN workloads w ON w.id = s.workload_id").Where(prunableCondition, keep).
		Where("(s.workload_id, s.version) > (?, ?)", cmp.Or(after.WorkloadID, firstID), after.Version).Order("s.workload_id, s.version"))
}

// Prunable は、版を、今も片付けてよいかを返す。一覧を読んだ後に巻き戻された版の、使っている ConfigMap を消さないよう、消す直前に確かめる。
func (repo *CleanupRepository) Prunable(ctx context.Context, old model.OldVersion, keep int) (bool, error) {
	var count int64
	err := repo.db.WithContext(ctx).Table("specs AS s").Joins("JOIN workloads w ON w.id = s.workload_id").
		Where("s.workload_id = ? AND s.version = ?", old.Ref.ID.String(), old.Version).Where(prunableCondition, keep).Count(&count).Error
	if err != nil {
		return false, fmt.Errorf("古い版の確認: %w", err)
	}
	return count == 1, nil
}

// ListRevokedKeys は、使えなくなった鍵を、after の続きから返す。
func (repo *CleanupRepository) ListRevokedKeys(ctx context.Context, after model.CleanupCursor) (model.CleanupPage, error) {
	return repo.list(ctx, repo.db.Table("workload_api_keys AS k").Select("s.workload_id, w.tenant_id, w.name, s.version, s.env, s.files, s.created_at, k.id AS key_id").
		Joins("JOIN workloads w ON w.id = k.workload_id").Joins("JOIN specs s ON s.workload_id = k.workload_id AND s.version = k.spec_version").
		Where(settledCondition+" AND k.revoked_at IS NOT NULL AND k.id > ?", cmp.Or(after.KeyID, firstID)).Order("k.id"))
}

// list は、問い合わせを決まった件数まで読み、名前の指紋と、続きの位置を付けて返す。
func (repo *CleanupRepository) list(ctx context.Context, query *gorm.DB) (model.CleanupPage, error) {
	var views []oldVersionView
	if err := query.WithContext(ctx).Limit(cleanupBatch).Find(&views).Error; err != nil {
		return model.CleanupPage{}, fmt.Errorf("片付けるものの読み込み: %w", err)
	}
	var page model.CleanupPage
	if len(views) == cleanupBatch {
		// 読めなかった行も飛ばして進めるよう、位置は、返したものではなく読んだ行から決める
		last := views[len(views)-1]
		page.Next = model.CleanupCursor{WorkloadID: last.WorkloadID, Version: last.Version, KeyID: last.KeyID}
	}
	for _, view := range views {
		fingerprint, err := view.fingerprint()
		if err != nil {
			// 1つの壊れた行で、ほかの片付けを止めない
			slog.WarnContext(ctx, "Spec を読めないので片付けません", "workload_id", view.WorkloadID, "spec_version", view.Version, "error", err)
			continue
		}
		page.Items = append(page.Items, model.OldVersion{
			Ref:     model.WorkloadRef{ID: sharedmodel.WorkloadID(view.WorkloadID), TenantID: sharedmodel.TenantID(view.TenantID), Name: view.Name},
			Version: view.Version, Fingerprint: fingerprint, KeyID: view.KeyID,
		})
	}
	return page, nil
}

// fingerprint は、ConfigMap と Secret の名前に入っている、Spec の行の指紋を作る。
func (view oldVersionView) fingerprint() (string, error) {
	record := model.SpecRecord{CreatedAt: view.CreatedAt}
	for _, column := range []struct {
		raw    []byte
		target any
	}{{view.Env, &record.Env}, {view.Files, &record.Files}} {
		if len(column.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(column.raw, column.target); err != nil {
			return "", fmt.Errorf("specs の env か files を読めません: %w", err)
		}
	}
	return record.Fingerprint(view.Version)
}

// DeleteOldVersion は、片付けた版の行を消す。その間に巻き戻されて、今の版になっていれば、消さずに false を返す。
// runner の版の切り替えと重ならないよう、Workload の行をロックしてから、条件をもう一度確かめる。
func (repo *CleanupRepository) DeleteOldVersion(ctx context.Context, old model.OldVersion, keep int) (bool, error) {
	deleted := false
	err := repo.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT 1 FROM workloads WHERE id = ? FOR UPDATE", old.Ref.ID.String()).Error; err != nil {
			return fmt.Errorf("workloads のロック: %w", err)
		}
		result := tx.Exec("DELETE FROM specs s USING workloads w WHERE w.id = s.workload_id AND s.workload_id = ? AND s.version = ? AND "+prunableCondition, old.Ref.ID.String(), old.Version, keep)
		deleted = result.RowsAffected == 1
		return result.Error
	})
	if err != nil {
		return false, fmt.Errorf("specs の古い版の削除: %w", err)
	}
	return deleted, nil
}

// DeleteRevokedKey は、使えなくなった鍵の行を消す。
func (repo *CleanupRepository) DeleteRevokedKey(ctx context.Context, keyID string) error {
	if err := repo.db.WithContext(ctx).Exec("DELETE FROM workload_api_keys WHERE id = ? AND revoked_at IS NOT NULL", keyID).Error; err != nil {
		return fmt.Errorf("workload_api_keys の削除: %w", err)
	}
	return nil
}
