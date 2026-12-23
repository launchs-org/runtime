//go:build dbtest

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/runner/workload/model"
)

// insertSizedSpec は、env の値と files の中身を合わせて size バイトにした版を入れる(secret の項目は数えない)。
func (fixture *workloadFixture) insertSizedSpec(test *testing.T, workload model.Workload, version, size int) {
	test.Helper()
	plain := make([]byte, size)
	for index := range plain {
		plain[index] = 'a'
	}
	value := string(plain)
	record := model.SpecRecord{WorkloadID: workload.ID(), Version: version, Image: "i", ImageDigest: "d", CPUMillis: 1, MemoryMiB: 1,
		EphemeralStorageMiB: 1, StopGraceSeconds: 1, DeployTimeoutSeconds: 1, CreatedAt: time.Now(),
		Env:   []model.EnvRecord{{Name: "BIG", Value: &value}, {Name: "S", Secret: true, Ciphertext: "ignored-ciphertext-is-not-counted", KeyID: "k"}},
		Files: []model.FileRecord{}, Ports: []model.PortRecord{}}
	row, err := newSpecRow(record)
	if err != nil {
		test.Fatal(err)
	}
	if err := fixture.db.Create(&row).Error; err != nil {
		test.Fatal(err)
	}
}

// TestWorkloadRepository_ListSpecsBySize は、中身の大きさの合計で一覧を切り、続きの印を返し、最低 1 件は返すことを確かめる。
func TestWorkloadRepository_ListSpecsBySize(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	for version := 2; version <= 4; version++ {
		fixture.insertSizedSpec(test, workload, version, 400)
	}
	specs, more, err := fixture.repo.ListSpecs(test.Context(), workload.ID(), nil, 10, 900)
	if err != nil || len(specs) != 2 || specs[0].Version() != 4 || specs[1].Version() != 3 || !more {
		test.Fatalf("400 バイトずつで上限 900 なら、版 4、3 と続きのはずが %d 件、%v、%v でした", len(specs), more, err)
	}
	specs, more, err = fixture.repo.ListSpecs(test.Context(), workload.ID(), &model.SpecCursor{Version: 3}, 10, 900)
	if err != nil || len(specs) != 2 || specs[0].Version() != 2 || specs[1].Version() != 1 || more {
		test.Errorf("続きは版 2、1 で最後のはずが %d 件、%v、%v でした", len(specs), more, err)
	}
	specs, more, err = fixture.repo.ListSpecs(test.Context(), workload.ID(), nil, 10, 1)
	if err != nil || len(specs) != 1 || specs[0].Version() != 4 || !more {
		test.Errorf("上限を超えていても最初の 1 件は返すはずが %d 件、%v、%v でした", len(specs), more, err)
	}
}

// TestWorkloadRepository_CurrentSpecRowMissing は、今の版の Spec の行が無い不整合を、版が無い(404)ではなく内部のエラーにすることを確かめる。
func TestWorkloadRepository_CurrentSpecRowMissing(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	// 外部キーが守っている不整合なので、テストの使い捨てのデータベースでだけ、外部キーを外して作る
	var name string
	if err := fixture.db.Raw("SELECT conname FROM pg_constraint WHERE conrelid = 'workloads'::regclass AND confrelid = 'specs'::regclass").Scan(&name).Error; err != nil || name == "" {
		test.Fatalf("外部キーが見つかりません: %v", err)
	}
	if err := fixture.db.Exec(`ALTER TABLE workloads DROP CONSTRAINT "` + name + `"`).Error; err != nil { //nolint:gosec // 名前は pg_constraint から読んだもので、外からの入力ではない
		test.Fatal(err)
	}
	if err := fixture.db.Exec("DELETE FROM specs WHERE workload_id = ?", workload.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	_, err := fixture.repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v2", nil))
	if err == nil || errors.Is(err, model.ErrSpecNotFound) {
		test.Errorf("版が無い(404)ではなく内部のエラーのはずが %v でした", err)
	}
}
