//go:build dbtest

package repository

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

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
	repo := NewWorkloadRepository(openWithWorkloads(test))
	if only, err := repo.List(test.Context(), workloadTwo); err != nil || len(only) != 1 || only[0].ID != workloadTwo {
		test.Errorf("指定した 1 つだけのはずが %+v(%v)でした", only, err)
	}
	workloads, err := repo.List(test.Context())
	if err != nil || len(workloads) != 2 {
		test.Fatalf("2 件のはずが %d 件、%v でした", len(workloads), err)
	}
	first, second := workloads[0], workloads[1]
	if first.ID != workloadOne || first.Count != 2 || first.SpecVersion != 1 || first.Generation != 7 || first.DeleteRequested || first.TenantDeleting ||
		first.Status != nil || len(first.Reasons) != 0 || first.SettledGeneration != nil || first.UnreadySince != nil || first.TenantReady || first.DeployTimeoutSecs != 300 || first.ObservedGeneration != nil || first.ReadyCount != nil || first.ObservedSpecVersion != nil {
		test.Errorf("1 件目は、一度も見ていない通常の Workload のはずが %+v でした", first)
	}
	if !second.DeleteRequested {
		test.Errorf("2 件目は削除の受け付けつきのはずが %+v でした", second)
	}
}

// TestWorkloadRepository_ListJudgementColumns は、判断に使う列(再起動の回数、Tenant の ready、readiness、settled_generation、unready_since)を読むことを確かめる。
func TestWorkloadRepository_ListJudgementColumns(test *testing.T) {
	db := openWithWorkloads(test)
	statements := []string{
		`UPDATE tenants SET status = 'ready'`,
		`UPDATE workloads SET restart_generation = 3, settled_generation = 6, unready_since = '2026-12-22 03:04:05.123456+00' WHERE id = '` + workloadOne.String() + `'`,
		`UPDATE specs SET ports = '[{"name":"http","port":80,"protocol":"http"}]'::jsonb, deploy_timeout_seconds = 10 WHERE workload_id = '` + workloadOne.String() + `'`,
		`UPDATE specs SET health_check = '{"readiness":{"type":"http","port":"http","path":"/","initial_delay_seconds":5,"period_seconds":2,"timeout_seconds":1,"failure_threshold":4}}'::jsonb WHERE workload_id = '` + workloadTwo.String() + `'`,
		`UPDATE specs SET ports = '[{"name":"http","port":80,"protocol":"http"}]'::jsonb WHERE workload_id = '` + workloadTwo.String() + `'`,
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			test.Fatal(err)
		}
	}
	workloads, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil || len(workloads) != 2 {
		test.Fatalf("2 件のはずが %d 件、%v でした", len(workloads), err)
	}
	first, second := workloads[0], workloads[1]
	if !first.TenantReady || first.RestartGeneration != 3 || *first.SettledGeneration != 6 || first.DeployTimeoutSecs != 10 ||
		!first.UnreadySince.Equal(time.Date(2026, 12, 22, 3, 4, 5, 123456000, time.UTC)) {
		test.Errorf("読めるはずが %+v でした", first)
	}
	if first.Readiness == nil || first.Readiness.PeriodSeconds != 10 || first.Readiness.FailureThreshold != 3 || first.Readiness.InitialDelaySeconds != 0 {
		test.Errorf("readiness を省いたときは、ポートへの TCP 接続の既定値のはずが %+v でした", first.Readiness)
	}
	if second.Readiness == nil || second.Readiness.InitialDelaySeconds != 5 || second.Readiness.PeriodSeconds != 2 || second.Readiness.FailureThreshold != 4 {
		test.Errorf("書かれた readiness のはずが %+v でした", second.Readiness)
	}
}

// TestWorkloadRepository_UpdateState は、状態の列を1回の更新で書き、runner の列に触れないことを確かめる。
func TestWorkloadRepository_UpdateState(test *testing.T) {
	db := openWithWorkloads(test)
	repo := NewWorkloadRepository(db)
	before := wholeRow(test, db, workloadOne)
	version := 1
	settled := int64(7)
	since := time.Date(2026, 12, 22, 3, 4, 5, 123456000, time.UTC)
	state := model.WorkloadState{
		Status: model.WorkloadDegraded, ReadyCount: 2, ObservedSpecVersion: &version, ObservedGeneration: 7, SettledGeneration: &settled, UnreadySince: &since,
		Reasons: []model.Reason{{Code: "oom_killed", Message: "メモリの上限を超えて終了しました"}},
	}
	if err := repo.UpdateState(test.Context(), workloadOne, state, nil); err != nil {
		test.Fatal(err)
	}
	workloads, err := repo.List(test.Context())
	if err != nil {
		test.Fatal(err)
	}
	written := workloads[0]
	if written.Status == nil || *written.Status != "degraded" || *written.ReadyCount != 2 || *written.ObservedSpecVersion != 1 ||
		*written.ObservedGeneration != 7 || len(written.Reasons) != 1 || written.Reasons[0].Code != "oom_killed" ||
		*written.SettledGeneration != 7 || written.UnreadySince == nil || !written.UnreadySince.Equal(since) {
		test.Errorf("状態の列が書かれるはずが %+v でした", written)
	}
	if !written.Matches(state) {
		test.Error("書いた状態と一致するはずです(同じ状態を書き続けない)")
	}
	// 書いた列は状態の5つだけで、runner の列(generation、count、updated_at など)と、他の行は変わらない
	after := wholeRow(test, db, workloadOne)
	written5 := map[string]bool{
		"status": true, "reasons": true, "ready_count": true, "observed_spec_version": true, "observed_generation": true,
		"settled_generation": true, "unready_since": true,
	}
	for column, value := range after {
		if !written5[column] && !reflect.DeepEqual(value, before[column]) {
			test.Errorf("列 %s は変わらないはずが %v から %v になりました", column, before[column], value)
		}
	}
	for column := range written5 {
		if reflect.DeepEqual(after[column], before[column]) {
			test.Errorf("列 %s は書かれるはずが変わりません: %v", column, after[column])
		}
	}
	if len(after) != len(before) || wholeRow(test, db, workloadTwo)["status"] != nil {
		test.Error("列の数が変わらず、他の行(workloadTwo)の status も NULL のままのはずです")
	}
	// 反映済みの版が無い(NULL)状態も書ける
	if err := repo.UpdateState(test.Context(), workloadOne, model.WorkloadState{Status: model.WorkloadProgressing, ObservedGeneration: 8}, nil); err != nil {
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
	// 向いている Route の行が残っている間は、失敗にせず、消さずに待つ
	insertRoute(test, db, workloadTwo)
	if err := repo.Delete(test.Context(), workloadTwo); err != nil {
		test.Fatal(err)
	}
	if waiting, err := repo.List(test.Context()); err != nil || len(waiting) != 2 {
		test.Fatalf("Route が残っている間は 2 件のはずが %d 件、%v でした", len(waiting), err)
	}
	if err := db.Exec("DELETE FROM routes").Error; err != nil {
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

// wholeRow は、workloads の1行を、すべての列の名前と値の組で返す(書いた列と書いていない列を、行全体で比べるため)。
func wholeRow(test *testing.T, db *gorm.DB, id sharedmodel.WorkloadID) map[string]any {
	test.Helper()
	var encoded string
	if err := db.Raw(`SELECT to_jsonb(w)::text FROM workloads w WHERE id = ?`, id.String()).Scan(&encoded).Error; err != nil {
		test.Fatal(err)
	}
	row := map[string]any{}
	if err := json.Unmarshal([]byte(encoded), &row); err != nil {
		test.Fatal(err)
	}
	return row
}

// TestWorkloadRepository_UpdateStateStale は、新しい generation の判断が書かれた後は、古い generation の判断で上書きしないことを確かめる。
func TestWorkloadRepository_UpdateStateStale(test *testing.T) {
	repo := NewWorkloadRepository(openWithWorkloads(test))
	newer := model.WorkloadState{Status: model.WorkloadRunning, ReadyCount: 2, ObservedGeneration: 8}
	older := model.WorkloadState{Status: model.WorkloadProgressing, ReadyCount: 0, ObservedGeneration: 7}
	if err := repo.UpdateState(test.Context(), workloadOne, newer, nil); err != nil {
		test.Fatal(err)
	}
	if err := repo.UpdateState(test.Context(), workloadOne, older, nil); err != nil {
		test.Fatal(err)
	}
	workloads, _ := repo.List(test.Context())
	if workloads[0].Status == nil || *workloads[0].Status != "running" || *workloads[0].ObservedGeneration != 8 {
		test.Errorf("新しい判断(running、8)が残るはずが %+v でした", workloads[0])
	}
	// 同じ generation の書き直しは通る(同じ世代の中で、状態が進むため)
	same := model.WorkloadState{Status: model.WorkloadProgressing, ReadyCount: 1, ObservedGeneration: 8}
	if err := repo.UpdateState(test.Context(), workloadOne, same, nil); err != nil {
		test.Fatal(err)
	}
	if workloads, _ = repo.List(test.Context()); *workloads[0].Status != "progressing" {
		test.Errorf("同じ generation なら書けるはずが %+v でした", workloads[0])
	}
}

// TestWorkloadRepository_ListScope は、job を読まないことと、Tenant が削除中の行を、そう分かる形で読むことを確かめる。
func TestWorkloadRepository_ListScope(test *testing.T) {
	db := openWithTenant(test, true)
	insert := func(id, name, workloadType string) {
		count, restart := any(1), any(0)
		if workloadType == "job" {
			count, restart = nil, nil
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`INSERT INTO workloads (id, tenant_id, name, type, count, spec_version, restart_generation, generation, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, 1, ?, 1, '2026-12-22 00:00:00+00', '2026-12-22 00:00:00+00')`, id, tenantID.String(), name, workloadType, count, restart).Error; err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO specs (workload_id, version, image, image_digest, cpu_millis, memory_mib, ephemeral_storage_mib, stop_grace_seconds,
				deploy_timeout_seconds, created_at) VALUES (?, 1, 'nginx', 'nginx@sha256:aa', 250, 256, 1024, 30, 300, '2026-12-22 00:00:00+00')`, id).Error
		})
		if err != nil {
			test.Fatal(err)
		}
	}
	insert(workloadOne.String(), "svc", "long_running")
	insert(workloadTwo.String(), "batch", "job")
	workloads, err := NewWorkloadRepository(db).List(test.Context())
	if err != nil || len(workloads) != 1 || workloads[0].ID != workloadOne {
		test.Fatalf("job を読まず 1 件のはずが %+v、%v でした", workloads, err)
	}
	if !workloads[0].TenantDeleting || workloads[0].Action() != model.WorkloadSkip {
		test.Errorf("Tenant が削除中の行は、何もしない(Skip)はずが %+v でした", workloads[0])
	}
}
