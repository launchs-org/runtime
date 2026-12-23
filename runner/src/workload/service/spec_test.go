package service

import (
	"errors"
	"testing"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestWorkloadService_Specs は、Spec の取得と一覧(版の新しい順)を確かめる。
func TestWorkloadService_Specs(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	spec, err := fixture.svc.GetSpec(test.Context(), created.ID(), 1)
	if err != nil || spec.ImageDigest() != "docker.io/library/nginx@sha256:aaa" {
		test.Errorf("v1 が取れるはずが %v、%v でした", spec.ImageDigest(), err)
	}
	if _, err := fixture.svc.GetSpec(test.Context(), created.ID(), 2); !errors.Is(err, model.ErrSpecNotFound) {
		test.Errorf("無い版は ErrSpecNotFound のはずが %v でした", err)
	}
	page, err := fixture.svc.ListSpecs(test.Context(), created.ID(), 10, "")
	if err != nil || len(page.Items) != 1 || page.NextCursor != "" {
		test.Errorf("v1 だけが返るはずが %d、%v でした", len(page.Items), err)
	}
	fixture.store.specs = append(fixture.store.specs, model.SpecRecord{WorkloadID: created.ID(), Version: 2}, model.SpecRecord{WorkloadID: created.ID(), Version: 3})
	checkSpecPaging(test, fixture, created.ID())
}

// checkSpecPaging は、版が 1、2、3 あるとき、新しい順(3、2、1)で、2件ずつ区切って読めることを確かめる。
func checkSpecPaging(test *testing.T, fixture *workloadFixture, id sharedmodel.WorkloadID) {
	test.Helper()
	page, err := fixture.svc.ListSpecs(test.Context(), id, 2, "")
	if err != nil || len(page.Items) != 2 || page.NextCursor == "" {
		test.Fatalf("2件と続きのはずが %d、%q、%v でした", len(page.Items), page.NextCursor, err)
	}
	if page.Items[0].Version() != 3 || page.Items[1].Version() != 2 {
		test.Errorf("最初のページは版 3、2 の順のはずが %d、%d でした", page.Items[0].Version(), page.Items[1].Version())
	}
	next, err := fixture.svc.ListSpecs(test.Context(), id, 2, page.NextCursor)
	if err != nil || len(next.Items) != 1 || next.Items[0].Version() != 1 {
		test.Errorf("残りは v1 のはずが %d、%v でした", len(next.Items), err)
	}
}

// TestWorkloadService_ListSpecsCutBySize は、中身の大きさの上限を repository に渡し、大きさで切ったときも続きの cursor を返すことを確かめる。
func TestWorkloadService_ListSpecsCutBySize(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	fixture.store.specs = append(fixture.store.specs, model.SpecRecord{WorkloadID: created.ID(), Version: 2})
	fixture.store.cutBySize = true
	page, err := fixture.svc.ListSpecs(test.Context(), created.ID(), 10, "")
	if err != nil {
		test.Fatal(err)
	}
	if fixture.store.listedMaxBytes != 8<<20 {
		test.Errorf("上限は 8MiB のはずが %d でした", fixture.store.listedMaxBytes)
	}
	if page.NextCursor == "" || page.Items[len(page.Items)-1].Version() != 1 {
		test.Errorf("大きさで切ったら、最後に返した版(1)からの cursor を返すはずが %q でした", page.NextCursor)
	}
	next, err := model.DecodeSpecCursor(page.NextCursor)
	if err != nil || next.Version != 1 {
		test.Errorf("cursor は版 1 を指すはずが %v、%v でした", next, err)
	}
}
