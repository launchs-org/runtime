package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeInstanceReader は、決めた Instance を返し、受け取った ID を記録する InstanceReader の偽物。
type fakeInstanceReader struct {
	instances   []model.Instance
	err         error
	tenantID    sharedmodel.TenantID
	workloadID  sharedmodel.WorkloadID
	callCounter int
}

// List は、受け取った ID を記録する。
func (fake *fakeInstanceReader) List(_ context.Context, tenantID sharedmodel.TenantID, workloadID sharedmodel.WorkloadID) ([]model.Instance, error) {
	fake.callCounter++
	fake.tenantID, fake.workloadID = tenantID, workloadID
	return fake.instances, fake.err
}

// TestInstanceService_List は、Workload の Tenant と ID で Instance を読み、無い Workload には Kubernetes を呼ばないことを確かめる。
func TestInstanceService_List(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	reader := &fakeInstanceReader{instances: []model.Instance{{ID: "api-1", SpecVersion: 1, State: model.InstanceRunning}}}
	svc := NewInstanceService(fixture.store, reader, time.Second)

	got, err := svc.List(test.Context(), created.ID())
	if err != nil || len(got) != 1 || reader.tenantID != testTenantID || reader.workloadID != created.ID() {
		test.Errorf("Workload の Tenant と ID で読むはずが %v、%v、%v でした", got, reader.tenantID, err)
	}
	if _, err := svc.List(test.Context(), "0190a1b2-0000-7000-8000-ffffffffffff"); !errors.Is(err, rule.ErrWorkloadNotFound) || reader.callCounter != 1 {
		test.Errorf("無ければ ErrWorkloadNotFound で、Kubernetes を呼ばないはずが %v、%d 回でした", err, reader.callCounter)
	}
	reader.err = model.ErrClusterUnavailable
	if _, err := svc.List(test.Context(), created.ID()); !errors.Is(err, model.ErrClusterUnavailable) {
		test.Errorf("Kubernetes の失敗は ErrClusterUnavailable のはずが %v でした", err)
	}
}

// blockingInstanceReader は、context が終わるまで返らない InstanceReader の偽物(応答しない Kubernetes の API サーバー)。
type blockingInstanceReader struct{}

// List は、context が終わるまで待って、その理由で失敗する。
func (blockingInstanceReader) List(ctx context.Context, _ sharedmodel.TenantID, _ sharedmodel.WorkloadID) ([]model.Instance, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestInstanceService_ListTimeout は、Kubernetes が応答しないとき、決めた時間で問い合わせを打ち切ることを確かめる。
func TestInstanceService_ListTimeout(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	svc := NewInstanceService(fixture.store, blockingInstanceReader{}, 20*time.Millisecond)
	started := time.Now()
	_, err = svc.List(test.Context(), created.ID())
	if !errors.Is(err, context.DeadlineExceeded) {
		test.Errorf("時間切れのはずが %v でした", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		test.Errorf("打ち切られるはずが %v かかりました", elapsed)
	}
}
