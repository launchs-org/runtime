package model

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestWorkload_Restart は、再起動が restart_generation と generation を 1 ずつ増やし、版と台数は変えず、
// 削除中なら断ることを確かめる。
func TestWorkload_Restart(test *testing.T) {
	later := testNow().Add(time.Minute)
	test.Run("restart_generation と generation が増え、版と台数は変わらない", func(test *testing.T) {
		workload := deployTarget(test)
		if err := workload.Restart(later); err != nil {
			test.Fatal(err)
		}
		record := workload.Record()
		if *record.RestartGeneration != 1 || record.Generation != 2 || record.SpecVersion != 1 || *record.Count != 2 || !record.UpdatedAt.Equal(later) {
			test.Errorf("再起動 1、generation 2、版 1、台数 2 のはずが %+v でした", record)
		}
	})
	test.Run("2回目も増える(送り直しの分だけ入れ替わる)", func(test *testing.T) {
		workload := deployTarget(test)
		_ = workload.Restart(later)
		_ = workload.Restart(later)
		if *workload.Record().RestartGeneration != 2 || workload.Record().Generation != 3 {
			test.Errorf("2 と 3 のはずが %+v でした", workload.Record())
		}
	})
	test.Run("count が 0 でも増える", func(test *testing.T) {
		workload := NewWorkload("wl-1", "tenant-1", newTestRequest(test, "api", 0, nil), testNow())
		if err := workload.Restart(later); err != nil || *workload.Record().RestartGeneration != 1 {
			test.Errorf("0 台でも増えるはずが %v、%+v でした", err, workload.Record())
		}
	})
	test.Run("削除中は断り、何も変えない", func(test *testing.T) {
		workload := deployTarget(test)
		workload.RequestDelete(testNow())
		if err := workload.Restart(later); !errors.Is(err, rule.ErrWorkloadDeleting) || *workload.Record().RestartGeneration != 0 {
			test.Errorf("ErrWorkloadDeleting で変わらないはずが %v でした", err)
		}
	})
	test.Run("削除中の Tenant の中は断る", func(test *testing.T) {
		record := deployTarget(test).Record()
		record.TenantDeleting = true
		workload := RestoreWorkload(record)
		if err := workload.Restart(later); !errors.Is(err, rule.ErrTenantDeleting) {
			test.Errorf("rule.ErrTenantDeleting のはずが %v でした", err)
		}
	})
	test.Run("job は断る", func(test *testing.T) {
		record := deployTarget(test).Record()
		record.RestartGeneration = nil
		record.Type = sharedmodel.WorkloadTypeJob
		workload := RestoreWorkload(record)
		if err := workload.Restart(later); !errors.Is(err, ErrNotSupportedForJob) {
			test.Errorf("ErrNotSupportedForJob のはずが %v でした", err)
		}
	})
}

// TestWorkload_SupersededVersions は、反映が終わるまでは外れた版を覚え、終わった後の最初の変更で空にすることを確かめる。
func TestWorkload_SupersededVersions(test *testing.T) {
	zero, settled := 0, int64(1)
	workload := RestoreWorkload(WorkloadRecord{
		Type: sharedmodel.WorkloadTypeLongRunning, SpecVersion: 1, Generation: 1, RestartGeneration: &zero, SettledGeneration: &settled, SupersededVersions: []int{9},
	})
	check := func(step string, want ...int) {
		test.Helper()
		if got := workload.Record().SupersededVersions; !slices.Equal(got, want) {
			test.Fatalf("%s: %v のはずが %v でした", step, want, got)
		}
	}
	for _, version := range []int{2, 1, 2, 3} {
		if err := workload.Rollback(version, &SpecRecord{Version: version}, time.Now()); err != nil {
			test.Fatal(err)
		}
	}
	check("反映が終わらないまま切り替えた", 1, 2)
	if err := workload.Restart(time.Now()); err != nil {
		test.Fatal(err)
	}
	check("反映の途中の再起動", 1, 2)
	record := workload.Record()
	record.SettledGeneration = &record.Generation
	workload = RestoreWorkload(record)
	if err := workload.Restart(time.Now()); err != nil {
		test.Fatal(err)
	}
	check("反映が終わった後の再起動")
}
