//go:build dbtest

package repository

import (
	"testing"

	"gorm.io/gorm"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

const (
	workloadOne = sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-0000000000a1")
	workloadTwo = sharedmodel.WorkloadID("0190a1b2-0000-7000-8000-0000000000a2")
)

// openWithWorkloads は、Tenant と、runner が書いたのと同じ形の Workload の行(v1 の Spec つき)を入れた DB を返す。
// 1つ目は通常、2つ目は削除を受け付けたもの。
func openWithWorkloads(test *testing.T) *gorm.DB {
	test.Helper()
	db := openWithTenant(test, false)
	for _, row := range []struct {
		id                sharedmodel.WorkloadID
		name              string
		deleteRequestedAt any
	}{{workloadOne, "one", nil}, {workloadTwo, "two", "2026-12-22 01:00:00+00"}} {
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, delete_requested_at, created_at, updated_at)
				VALUES (?, ?, ?, 'long_running', 2, 1, 0, 7, ?, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`,
				row.id.String(), tenantID.String(), row.name, row.deleteRequestedAt).Error; err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds,
				deploy_timeout_seconds, created_at) VALUES (?, 1, 'nginx', 'nginx@sha256:aa', 250, 256, 1024, 30, 300, '2026-12-22 00:00:00+00')`, row.id.String()).Error
		})
		if err != nil {
			test.Fatal(err)
		}
	}
	return db
}

// TestWorkloadRepository_List は、行を読めることを確かめる。まだ一度も見ていない状態は NULL のまま。
func TestWorkloadRepository_List(test *testing.T) {
	workloads, err := NewWorkloadRepository(openWithWorkloads(test)).List(test.Context())
	if err != nil || len(workloads) != 2 {
		test.Fatalf("2 件のはずが %d 件、%v でした", len(workloads), err)
	}
	first, second := workloads[0], workloads[1]
	if first.ID != workloadOne || first.Count != 2 || first.SpecVersion != 1 || first.Generation != 7 || first.DeleteRequested || first.TenantDeleting ||
		first.Status != nil || !first.ReasonsEmpty || first.ObservedGeneration != nil || first.ReadyCount != nil || first.ObservedSpecVersion != nil {
		test.Errorf("1 件目は、一度も見ていない通常の Workload のはずが %+v でした", first)
	}
	if !second.DeleteRequested {
		test.Errorf("2 件目は削除の受け付けつきのはずが %+v でした", second)
	}
}

// TestWorkloadRepository_UpdateState は、状態の列を1回の更新で書き、runner の列に触れないことを確かめる。
func TestWorkloadRepository_UpdateState(test *testing.T) {
	db := openWithWorkloads(test)
	repo := NewWorkloadRepository(db)
	version := 1
	state := model.WorkloadState{Status: model.WorkloadRunning, ReadyCount: 2, ObservedSpecVersion: &version, ObservedGeneration: 7}
	if err := repo.UpdateState(test.Context(), workloadOne, state); err != nil {
		test.Fatal(err)
	}
	workloads, err := repo.List(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	written := workloads[0]
	if written.Status == nil || *written.Status != "running" || *written.ReadyCount != 2 || *written.ObservedSpecVersion != 1 ||
		*written.ObservedGeneration != 7 || !written.ReasonsEmpty {
		test.Errorf("状態の列が書かれるはずが %+v でした", written)
	}
	if !written.Matches(state) {
		test.Error("書いた状態と一致するはずです(同じ状態を書き続けない)")
	}
	// runner の列(generation、count、updated_at)は変わらない
	var row struct {
		Generation int64
		Count      int
		UpdatedAt  string
	}
	if err := db.Raw(`SELECT generation, count, to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS') AS updated_at FROM workloads WHERE id = ?`, workloadOne.String()).Scan(&row).Error; err != nil {
		test.Fatal(err)
	}
	if row.Generation != 7 || row.Count != 2 || row.UpdatedAt != "2026-12-22 00:00:00" {
		test.Errorf("runner の列は変わらないはずが %+v でした", row)
	}
	// 反映済みの版が無い(NULL)状態も書ける
	if err := repo.UpdateState(test.Context(), workloadOne, model.WorkloadState{Status: model.WorkloadProgressing, ObservedGeneration: 8}); err != nil {
		test.Fatal(err)
	}
	if workloads, _ = repo.List(test.Context()); workloads[0].ObservedSpecVersion != nil || *workloads[0].ReadyCount != 0 {
		test.Errorf("反映済みの版は NULL、ready_count は 0 のはずが %+v でした", workloads[0])
	}
}

// TestWorkloadRepository_Delete は、削除を受け付けた行だけを消し、受け付けていない行は消さないことを確かめる。
func TestWorkloadRepository_Delete(test *testing.T) {
	db := openWithWorkloads(test)
	repo := NewWorkloadRepository(db)
	if err := repo.Delete(test.Context(), workloadOne); err != nil {
		test.Fatal(err)
	}
	if err := repo.Delete(test.Context(), workloadTwo); err != nil {
		test.Fatal(err)
	}
	workloads, err := repo.List(test.Context())
	if err != nil || len(workloads) != 1 || workloads[0].ID != workloadOne {
		test.Fatalf("削除を受け付けた 2 件目だけが消えるはずが %+v、%v でした", workloads, err)
	}
	var specs int64
	if err := db.Raw(`SELECT count(*) FROM specs`).Scan(&specs).Error; err != nil || specs != 1 {
		test.Errorf("specs も CASCADE で消えて 1 件のはずが %d、%v でした", specs, err)
	}
}
