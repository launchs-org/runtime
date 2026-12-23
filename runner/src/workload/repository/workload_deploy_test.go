//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// deployPlan は、service の planDeploy と同じ手順(一番大きい版 + 1 で公開し、暗号化し、版を切り替える)で、
// 中身の違う Spec(env の PLAIN が value で、ポートが ports)に切り替える plan を作る。
// 中身の比較は service の仕事なので、ここでは、渡された状態に対して、常に新しい版を作る。
func (fixture *workloadFixture) deployPlan(test *testing.T, value string, ports []model.PortInput) func(state model.DeployState) (*model.DeployChange, error) {
	test.Helper()
	spec, err := model.NewSpec("", model.SpecInput{
		Image: "nginx:1.27", Env: []model.EnvInput{{Name: "PLAIN", Value: plain(value)}, {Name: "TOKEN", Value: plain("plain-s3cr3t"), Secret: true}}, Ports: ports,
	}, testLimits())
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

// rowVersion は、行の xmin(最後に書いたトランザクションの ID)を返す。書かれていなければ変わらないので、「何も書かない」の確認に使う。
func rowVersion(test *testing.T, db *gorm.DB, table string, id sharedmodel.WorkloadID) string {
	test.Helper()
	var xmin string
	if err := db.Raw("SELECT xmin::text FROM "+table+" WHERE id = ?", id.String()).Scan(&xmin).Error; err != nil { //nolint:gosec // table はテストの中の固定の文字列で、外からの入力ではない
		test.Fatal(err)
	}
	return xmin
}

// TestWorkloadRepository_Deploy は、新しい版の挿入と版の切り替えが1つのトランザクションで行われ、
// 一番大きい版 + 1 になり、応答のポートの有無(internal_address)が新しい版のものになることを確かめる。
func TestWorkloadRepository_Deploy(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api") // 版 1(ポートあり)

	deployed, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v2", nil))
	if err != nil {
		test.Fatal(err)
	}
	if deployed.SpecVersion() != 2 || deployed.Record().Generation != 2 || deployed.InternalAddress(rule.ClusterDomain{}) != nil {
		test.Errorf("版 2、generation 2、ポートなしのはずが %+v でした", deployed.Record())
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil || got.SpecVersion() != 2 || got.InternalAddress(rule.ClusterDomain{}) != nil || got.Record().Generation != 2 {
		test.Errorf("読み直しても版 2 でポートなしのはずが %+v、%v でした", got.Record(), err)
	}
	if countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 2 {
		test.Error("版 1 と版 2 の 2 行のはずです")
	}
	// 巻き戻した後のデプロイは、番号を使い回さず、一番大きい版 + 1 になる
	if _, err := fixture.repo.Rollback(test.Context(), workload.ID(), 1, func(target *model.Workload, spec *model.SpecRecord) error {
		return target.Rollback(1, spec, time.Now())
	}); err != nil {
		test.Fatal(err)
	}
	again, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v3", nil))
	if err != nil || again.SpecVersion() != 3 {
		test.Errorf("巻き戻した後でも、一番大きい版 2 の次の 3 のはずが %v、%v でした", again.SpecVersion(), err)
	}
}

// TestWorkloadRepository_DeployNoWrite は、plan が nil(同じ中身)を返したとき、行も xmin も変わらないことと、
// 今の版への巻き戻しと、同じ台数への変更でも書かないことを確かめる。
func TestWorkloadRepository_DeployNoWrite(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	before := rowVersion(test, fixture.db, "workloads", workload.ID())
	beforeRow, _ := fixture.repo.Get(test.Context(), workload.ID())

	test.Run("plan が nil を返すと、何も書かない", func(test *testing.T) {
		got, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, func(model.DeployState) (*model.DeployChange, error) { return nil, nil })
		if err != nil {
			test.Fatal(err)
		}
		if got.Record().Generation != beforeRow.Record().Generation || countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 1 {
			test.Error("版も generation も変わらないはずです")
		}
	})
	test.Run("今の版への巻き戻しは、何も書かない", func(test *testing.T) {
		if _, err := fixture.repo.Rollback(test.Context(), workload.ID(), 1, func(target *model.Workload, spec *model.SpecRecord) error {
			return target.Rollback(1, spec, time.Now().Add(time.Hour))
		}); err != nil {
			test.Fatal(err)
		}
	})
	test.Run("同じ台数への変更は、何も書かない", func(test *testing.T) {
		if _, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			return target.Scale(model.Count(2), time.Now().Add(time.Hour))
		}); err != nil {
			test.Fatal(err)
		}
	})
	if after := rowVersion(test, fixture.db, "workloads", workload.ID()); after != before {
		test.Errorf("行が書き換えられています(xmin が %s から %s に変わりました)", before, after)
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if !got.Record().UpdatedAt.Equal(beforeRow.Record().UpdatedAt) {
		test.Error("updated_at が動いています")
	}
}

// TestWorkloadRepository_DeployRefusals は、plan のエラー(削除中など)では何も保存されないことと、
// Workload が無いことを確かめる。
func TestWorkloadRepository_DeployRefusals(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	plan := fixture.deployPlan(test, "v2", nil)

	test.Run("削除中の Workload は plan が断り、版は増えない", func(test *testing.T) {
		if _, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
			target.RequestDelete(time.Now())
			return nil
		}); err != nil {
			test.Fatal(err)
		}
		if _, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, plan); !errors.Is(err, rule.ErrWorkloadDeleting) {
			test.Errorf("ErrWorkloadDeleting のはずが %v でした", err)
		}
		if countRows(test, fixture.db, "specs", "workload_id = ?", workload.ID().String()) != 1 {
			test.Error("断られたデプロイの版が残っています")
		}
	})
	test.Run("削除中の Tenant の中は断る", func(test *testing.T) {
		other := fixture.create(test, tenant.ID(), "other")
		if err := fixture.db.Exec("UPDATE tenants SET delete_requested_at = now() WHERE id = ?", tenant.ID().String()).Error; err != nil {
			test.Fatal(err)
		}
		if _, err := fixture.repo.Deploy(test.Context(), other.ID(), nil, plan); !errors.Is(err, rule.ErrTenantDeleting) {
			test.Errorf("ErrTenantDeleting のはずが %v でした", err)
		}
	})
	test.Run("Workload が無ければ ErrWorkloadNotFound", func(test *testing.T) {
		if _, err := fixture.repo.Deploy(test.Context(), "0190a1b2-0000-7000-8000-00000000ffff", nil, plan); !errors.Is(err, rule.ErrWorkloadNotFound) {
			test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
		}
		if _, err := fixture.repo.Rollback(test.Context(), "0190a1b2-0000-7000-8000-00000000ffff", 1, nil); !errors.Is(err, rule.ErrWorkloadNotFound) {
			test.Errorf("巻き戻しも ErrWorkloadNotFound のはずが %v でした", err)
		}
	})
}

// TestWorkloadRepository_RollbackTarget は、巻き戻しが、指定した版の行(無ければ nil)を渡し、版が無ければ何も書かないことを確かめる。
func TestWorkloadRepository_RollbackTarget(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	if _, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v2", nil)); err != nil {
		test.Fatal(err)
	}
	var seen *model.SpecRecord
	rolled, err := fixture.repo.Rollback(test.Context(), workload.ID(), 1, func(target *model.Workload, spec *model.SpecRecord) error {
		seen = spec
		return target.Rollback(1, spec, time.Now())
	})
	if err != nil || rolled.SpecVersion() != 1 || rolled.InternalAddress(rule.ClusterDomain{}) == nil || seen == nil || seen.Version != 1 || rolled.Record().Generation != 3 {
		test.Errorf("版 1(ポートあり)、generation 3 のはずが %+v、%v でした", rolled.Record(), err)
	}
	_, err = fixture.repo.Rollback(test.Context(), workload.ID(), 9, func(target *model.Workload, spec *model.SpecRecord) error {
		return target.Rollback(9, spec, time.Now())
	})
	if !errors.Is(err, model.ErrSpecNotFound) {
		test.Errorf("ErrSpecNotFound のはずが %v でした", err)
	}
}
