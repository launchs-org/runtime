package model

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
)

// deployTarget は、デプロイと巻き戻しのテストに使う、ポートの無い Workload を作る。
func deployTarget(test *testing.T) Workload {
	test.Helper()
	request := newTestRequest(test, "api", 2, nil)
	return NewWorkload("wl-1", "tenant-1", request, testNow())
}

// publishedWith は、ポートの有無を指定して、版 version として公開した Spec を作る。
func publishedWith(test *testing.T, version int, hasPorts bool) Spec {
	test.Helper()
	input := validSpecInput()
	input.Ports = nil
	if hasPorts {
		input.Ports = []PortInput{{Name: "http", Port: 80, Protocol: "http"}}
	}
	spec, err := NewSpec("", input, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	return spec.Publish(version, "docker.io/library/nginx@sha256:abc", testNow())
}

// TestDeployState_NextVersion は、新しい版の番号が、一番大きい版 + 1 になる(今の版ではない)ことを確かめる。
func TestDeployState_NextVersion(test *testing.T) {
	state := DeployState{LatestVersion: 5}
	if state.NextVersion() != 6 {
		test.Errorf("6 のはずが %d でした", state.NextVersion())
	}
}

// TestWorkload_Deploy は、デプロイが版と generation とポートの有無を変え、削除中なら断ることを確かめる。
func TestWorkload_Deploy(test *testing.T) {
	later := testNow().Add(time.Minute)
	test.Run("版が切り替わり、generation が増え、ポートの有無と updated_at が変わる", func(test *testing.T) {
		workload := deployTarget(test)
		if err := workload.Deploy(publishedWith(test, 4, true), later); err != nil {
			test.Fatal(err)
		}
		record := workload.Record()
		if record.SpecVersion != 4 || record.Generation != 2 || !record.UpdatedAt.Equal(later) || workload.InternalAddress(rule.ClusterDomain{}) == nil {
			test.Errorf("版 4、generation 2、ポートありのはずが %+v でした", record)
		}
	})
	test.Run("ポートの無い版にすると、internal_address が無くなる", func(test *testing.T) {
		workload := NewWorkload("wl-1", "tenant-1", newTestRequest(test, "api", 1, []PortInput{{Name: "http", Port: 80, Protocol: "http"}}), testNow())
		if err := workload.Deploy(publishedWith(test, 2, false), later); err != nil || workload.InternalAddress(rule.ClusterDomain{}) != nil {
			test.Errorf("アドレスが無くなるはずが %v、%v でした", err, workload.InternalAddress(rule.ClusterDomain{}))
		}
	})
	test.Run("削除中の Workload は断り、何も変えない", func(test *testing.T) {
		workload := deployTarget(test)
		workload.RequestDelete(testNow())
		before := workload.Record().Generation
		if err := workload.Deploy(publishedWith(test, 2, false), later); !errors.Is(err, rule.ErrWorkloadDeleting) || workload.Record().Generation != before || workload.SpecVersion() != 1 {
			test.Errorf("ErrWorkloadDeleting で変わらないはずが %v でした", err)
		}
	})
	test.Run("削除中の Tenant の中の Workload は断る", func(test *testing.T) {
		record := deployTarget(test).Record()
		record.TenantDeleting = true
		workload := RestoreWorkload(record)
		if err := workload.Deploy(publishedWith(test, 2, false), later); !errors.Is(err, rule.ErrTenantDeleting) {
			test.Errorf("rule.ErrTenantDeleting のはずが %v でした", err)
		}
	})
}

// TestWorkload_Rollback は、巻き戻しが版だけを切り替え、同じ版なら何も変えず、無い版と削除中を断ることを確かめる。
func TestWorkload_Rollback(test *testing.T) {
	later := testNow().Add(time.Minute)
	withPorts := &SpecRecord{Version: 1, Ports: []PortRecord{{Name: "http", Port: 80, Protocol: "http"}}}
	test.Run("今と違う版なら切り替わる", func(test *testing.T) {
		workload := deployTarget(test)
		if err := workload.Deploy(publishedWith(test, 2, false), later); err != nil {
			test.Fatal(err)
		}
		if err := workload.Rollback(1, withPorts, later.Add(time.Minute)); err != nil {
			test.Fatal(err)
		}
		record := workload.Record()
		if record.SpecVersion != 1 || record.Generation != 3 || workload.InternalAddress(rule.ClusterDomain{}) == nil {
			test.Errorf("版 1、generation 3、ポートありのはずが %+v でした", record)
		}
	})
	test.Run("今の版を指すと、何も変えない(generation も updated_at も)", func(test *testing.T) {
		workload := deployTarget(test)
		before := workload.Record()
		if err := workload.Rollback(1, withPorts, later); err != nil {
			test.Fatal(err)
		}
		after := workload.Record()
		if after.Generation != before.Generation || !after.UpdatedAt.Equal(before.UpdatedAt) || after.SpecVersion != 1 {
			test.Errorf("変わらないはずが %+v でした", after)
		}
	})
	test.Run("版が無ければ ErrSpecNotFound", func(test *testing.T) {
		workload := deployTarget(test)
		if err := workload.Rollback(9, nil, later); !errors.Is(err, ErrSpecNotFound) {
			test.Errorf("ErrSpecNotFound のはずが %v でした", err)
		}
	})
	test.Run("削除中の Tenant の中の Workload は、巻き戻しを断り、版を変えない", func(test *testing.T) {
		record := deployTarget(test).Record()
		record.TenantDeleting = true
		workload := RestoreWorkload(record)
		if err := workload.Rollback(2, &SpecRecord{Version: 2}, later); !errors.Is(err, rule.ErrTenantDeleting) || workload.SpecVersion() != 1 {
			test.Errorf("rule.ErrTenantDeleting で版が変わらないはずが %v、版 %d でした", err, workload.SpecVersion())
		}
	})
	test.Run("削除中は、版が無くても削除中として断る", func(test *testing.T) {
		workload := deployTarget(test)
		workload.RequestDelete(testNow())
		if err := workload.Rollback(9, nil, later); !errors.Is(err, rule.ErrWorkloadDeleting) {
			test.Errorf("ErrWorkloadDeleting のはずが %v でした", err)
		}
	})
}
