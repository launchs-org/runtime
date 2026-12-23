package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeLogs は、受け取った条件を記録する LogStore の偽物。
type fakeLogs struct {
	queries []model.LogQuery
	err     error
}

// List は条件を記録して、1行を返す。
func (fake *fakeLogs) List(_ context.Context, query model.LogQuery) ([]model.LogEntry, bool, error) {
	fake.queries = append(fake.queries, query)
	return []model.LogEntry{{ID: 1, Time: time.Unix(1, 0)}}, false, fake.err
}

// fakeLogWorkloads は、決めた Workload を返す偽物。
type fakeLogWorkloads struct {
	workload model.Workload
	err      error
}

// Get は決めた値を返す。
func (fake *fakeLogWorkloads) Get(context.Context, sharedmodel.WorkloadID) (model.Workload, error) {
	return fake.workload, fake.err
}

// fakeLogTenants は、Tenant があるかだけを答える偽物。
type fakeLogTenants struct{ err error }

// Get は決めたエラーを返す。
func (fake *fakeLogTenants) Get(context.Context, sharedmodel.TenantID) (model.Tenant, error) {
	return model.Tenant{}, fake.err
}

// TestLogService_ListByWorkload は、Workload の Tenant と ID で絞り、別の Workload を指定できないことを確かめる。
func TestLogService_ListByWorkload(test *testing.T) {
	now := time.Unix(0, 0)
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: "api", Type: "long_running", Count: new(int), Spec: model.SpecInput{Image: "nginx"}},
		model.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600})
	if err != nil {
		test.Fatal(err)
	}
	logs := &fakeLogs{}
	workloads := &fakeLogWorkloads{workload: model.NewWorkload("w-1", "t-1", request, now)}
	svc := NewLogService(logs, workloads, &fakeLogTenants{})

	page, err := svc.ListByWorkload(test.Context(), "w-1", model.LogQueryInput{Limit: 1, WorkloadID: "other"})
	if err != nil || len(page.Items) != 1 {
		test.Fatalf("1行のはずが %+v、%v でした", page, err)
	}
	if query := logs.queries[0]; query.TenantID != "t-1" || query.WorkloadID != "w-1" {
		test.Errorf("Workload の Tenant と ID で絞るはずが %+v でした", query)
	}

	workloads.err = model.ErrWorkloadNotFound
	if _, err := svc.ListByWorkload(test.Context(), "w-1", model.LogQueryInput{Limit: 1}); !errors.Is(err, model.ErrWorkloadNotFound) || len(logs.queries) != 1 {
		test.Errorf("無い Workload はログを読まずに ErrWorkloadNotFound のはずが %v でした", err)
	}
}

// TestLogService_ListByTenant は、Tenant で絞り、無い Tenant と失敗をエラーにすることを確かめる。
func TestLogService_ListByTenant(test *testing.T) {
	logs := &fakeLogs{}
	tenants := &fakeLogTenants{}
	svc := NewLogService(logs, &fakeLogWorkloads{}, tenants)

	const workloadID = "01997a3e-0000-7000-8000-000000000001"
	if _, err := svc.ListByTenant(test.Context(), "t-1", model.LogQueryInput{Limit: 1, WorkloadID: workloadID, Instance: "pod"}); err != nil {
		test.Fatal(err)
	}
	if query := logs.queries[0]; query.TenantID != "t-1" || query.WorkloadID != workloadID || query.Instance != "" {
		test.Errorf("Tenant と workload_id だけで絞るはずが %+v でした", query)
	}
	logs.err = errors.New("DB の失敗")
	if _, err := svc.ListByTenant(test.Context(), "t-1", model.LogQueryInput{Limit: 1}); !errors.Is(err, logs.err) {
		test.Errorf("DB の失敗がそのまま返るはずが %v でした", err)
	}
	tenants.err = rule.ErrTenantNotFound
	if _, err := svc.ListByTenant(test.Context(), "t-1", model.LogQueryInput{Limit: 1}); !errors.Is(err, rule.ErrTenantNotFound) || len(logs.queries) != 2 {
		test.Errorf("無い Tenant はログを読まずに ErrTenantNotFound のはずが %v でした", err)
	}
}
