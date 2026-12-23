package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/log/model"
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

// fakeLogWorkloads は、Workload の Tenant として決めた値を返す偽物。
type fakeLogWorkloads struct {
	tenantID sharedmodel.TenantID
	err      error
}

// WorkloadTenant は決めた値を返す。
func (fake *fakeLogWorkloads) WorkloadTenant(context.Context, sharedmodel.WorkloadID) (sharedmodel.TenantID, error) {
	return fake.tenantID, fake.err
}

// fakeLogTenants は、Tenant があるかだけを答える偽物。
type fakeLogTenants struct{ err error }

// CheckTenant は決めたエラーを返す。
func (fake *fakeLogTenants) CheckTenant(context.Context, sharedmodel.TenantID) error {
	return fake.err
}

// TestLogService_ListByWorkload は、Workload の Tenant と ID で絞り、別の Workload を指定できないことを確かめる。
func TestLogService_ListByWorkload(test *testing.T) {
	logs := &fakeLogs{}
	workloads := &fakeLogWorkloads{tenantID: "t-1"}
	svc := NewLogService(logs, workloads, &fakeLogTenants{})

	page, err := svc.ListByWorkload(test.Context(), "w-1", model.LogQueryInput{Limit: 1, WorkloadID: "other"})
	if err != nil || len(page.Items) != 1 {
		test.Fatalf("1行のはずが %+v、%v でした", page, err)
	}
	if query := logs.queries[0]; query.TenantID != "t-1" || query.WorkloadID != "w-1" {
		test.Errorf("Workload の Tenant と ID で絞るはずが %+v でした", query)
	}

	workloads.err = rule.ErrWorkloadNotFound
	if _, err := svc.ListByWorkload(test.Context(), "w-1", model.LogQueryInput{Limit: 1}); !errors.Is(err, rule.ErrWorkloadNotFound) || len(logs.queries) != 1 {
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
