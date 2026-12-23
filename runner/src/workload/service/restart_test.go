package service

import (
	"errors"
	"testing"

	"github.com/launchs-org/runner/base/rule"
)

// TestWorkloadService_Restart は、再起動が restart_generation を増やし、版を変えず、無い Workload と削除中を断ることを確かめる。
func TestWorkloadService_Restart(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	restarted, err := fixture.svc.Restart(test.Context(), created.ID())
	if err != nil || *restarted.RestartGeneration() != 1 || restarted.SpecVersion() != 1 {
		test.Fatalf("再起動 1、版 1 のはずが %+v、%v でした", restarted.Record(), err)
	}
	if _, err := fixture.svc.Restart(test.Context(), "0190a1b2-0000-7000-8000-ffffffffffff"); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無ければ ErrWorkloadNotFound のはずが %v でした", err)
	}
	if _, err := fixture.svc.Delete(test.Context(), created.ID()); err != nil {
		test.Fatal(err)
	}
	if _, err := fixture.svc.Restart(test.Context(), created.ID()); !errors.Is(err, rule.ErrWorkloadDeleting) {
		test.Errorf("削除中は ErrWorkloadDeleting のはずが %v でした", err)
	}
}
