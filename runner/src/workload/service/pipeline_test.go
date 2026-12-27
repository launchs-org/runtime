package service

import (
	"context"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// fakePipelineStore は、作成で渡されたものを記録する PipelineStore の偽物。
type fakePipelineStore struct {
	PipelineStore
	specs []model.SpecRecord
}

// Create は Spec を記録する。
func (fake *fakePipelineStore) Create(_ context.Context, _ model.Pipeline, specs []model.SpecRecord) error {
	fake.specs = specs
	return nil
}

// TestPipelineService_Create は、ある step の秘密の値が、その step の Spec にだけ、その Workload に結び付けて暗号化されて入ることを確かめる。
func TestPipelineService_Create(test *testing.T) {
	store, sealer := &fakePipelineStore{}, &fakeSealer{values: map[string]string{}}
	next := 0
	svc := NewPipelineService(PipelineDependencies{
		Store: store, Tenants: &fakeTenantChecker{}, Images: &fakeImageResolver{digest: "docker.io/library/nginx@sha256:aa"}, Sealer: sealer,
		NewPipelineID: func() (sharedmodel.PipelineID, error) { return "p1", nil },
		NewWorkloadID: func() (sharedmodel.WorkloadID, error) {
			next++
			return []sharedmodel.WorkloadID{"w1", "w2"}[next-1], nil
		},
		Now:    time.Now,
		Limits: rule.Limits{MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400},
	})
	value := secret.NewValue("only-first")
	_, err := svc.Create(test.Context(), "t1", model.PipelineInput{Name: "ci", Steps: []model.PipelineStepInput{
		{Name: "a", Spec: model.SpecInput{Image: "nginx", Env: []model.EnvInput{{Name: "TOKEN", Value: &value, Secret: true}}}},
		{Name: "b", Spec: model.SpecInput{Image: "nginx"}},
	}})
	if err != nil {
		test.Fatal(err)
	}
	if len(store.specs) != 2 || len(store.specs[0].Env) != 1 || len(store.specs[1].Env) != 0 {
		test.Fatalf("秘密の値は 1 つ目だけのはずが %+v でした", store.specs)
	}
	if store.specs[0].Env[0].Value != nil || len(sealer.slots) != 1 || sealer.slots[0].WorkloadID != "w1" {
		test.Errorf("平文を持たず、w1 に結び付くはずが %+v でした", sealer.slots)
	}
}
