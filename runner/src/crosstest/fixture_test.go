//go:build dbtest

// Package crosstest は、2つの機能にまたがる動き(Volume を Workload がマウントするなど)を、本物の DB で確かめる。
// 機能のパッケージの中に置くと、片方を変えたときに、もう片方のテストが全部流れ直すので、ここに分ける。
// 使うのは、それぞれの機能の公開された入り口だけ。
package crosstest

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/runner/workload/model"
	"github.com/launchs-org/runner/workload/repository"
	"github.com/launchs-org/shared/database"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// workloadFixture は、DB と、その上の Workload の repository。
type workloadFixture struct {
	db     *gorm.DB
	repo   *repository.WorkloadRepository
	cipher *secret.Cipher
}

// testLimits は、既定の上限。
func testLimits() rule.Limits {
	return rule.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600, MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400}
}

// newWorkloadFixture は、使い捨てのデータベースを作る。
func newWorkloadFixture(test *testing.T) *workloadFixture {
	test.Helper()
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		test.Fatal(err)
	}
	return &workloadFixture{db: db, repo: repository.NewWorkloadRepository(db), cipher: cipher}
}

// createTenant は、容量の上限が 50GiB の Tenant を作る。
func (fixture *workloadFixture) createTenant(test *testing.T) sharedmodel.TenantID {
	test.Helper()
	const id = "01997a3e-0000-7000-8000-0000000000aa"
	err := fixture.db.Exec(`INSERT INTO tenants (id, name, namespace, quota_cpu_millis, quota_memory_mib, quota_ephemeral_storage_mib,
		quota_volume_gib, quota_workloads, created_at, updated_at) VALUES (?, 'tenant', 't-aa', 100000, 100000, 100000, 50, 20, now(), now())`, id).Error
	if err != nil {
		test.Fatal(err)
	}
	return id
}

// build は、mounts をマウントする Workload と Spec(v1)を作る。
func (fixture *workloadFixture) build(test *testing.T, tenantID sharedmodel.TenantID, input model.WorkloadInput) (model.Workload, model.SpecRecord) {
	test.Helper()
	input.Spec.Image = "nginx:1.27"
	request, err := model.NewWorkloadRequest(input, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	id, err := model.NewWorkloadID()
	if err != nil {
		test.Fatal(err)
	}
	spec, err := request.Spec().Publish(1, rule.ImageDigest("docker.io/library/nginx@sha256:aaa"), time.Now()).Record(id, fixture.cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	return model.NewWorkload(id, tenantID, request, time.Now()), spec
}

// buildMounting は、data をマウントする Workload と Spec を作る。
func (fixture *workloadFixture) buildMounting(test *testing.T, tenantID sharedmodel.TenantID, name, kind string, count *int) (model.Workload, model.SpecRecord) {
	test.Helper()
	return fixture.build(test, tenantID, model.WorkloadInput{Name: name, Type: kind, Count: count, Spec: model.SpecInput{Mounts: []model.MountInput{{Volume: "data", Path: "/data"}}}})
}

// deployPlan は、service の planDeploy と同じ手順(一番大きい版 + 1 で公開し、暗号化し、版を切り替える)で、
// env の値だけを変えた、mounts の無い版をデプロイする。
func (fixture *workloadFixture) deployPlan(test *testing.T, value string) func(state model.DeployState) (*model.DeployChange, error) {
	test.Helper()
	plain := secret.NewValue(value)
	spec, err := model.NewSpec("", model.SpecInput{Image: "nginx:1.27", Env: []model.EnvInput{{Name: "PLAIN", Value: &plain}}}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	return func(state model.DeployState) (*model.DeployChange, error) {
		published := spec.Publish(state.NextVersion(), "docker.io/library/nginx@sha256:bbb", time.Now())
		workload := state.Workload
		if err := workload.Deploy(published, time.Now()); err != nil {
			return nil, err
		}
		record, err := published.Record(workload.ID(), fixture.cipher.Seal)
		if err != nil {
			return nil, err
		}
		return &model.DeployChange{Workload: workload, Spec: record}, nil
	}
}
