package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// fakeWorkloadSource は、決めた Workload を返す WorkloadSource の偽物。
type fakeWorkloadSource struct {
	records []model.WorkloadRecord
	err     error
	wanted  bool
	asked   []int64 // Wanted に渡された generation
}

// List は、決めた Workload かエラーを返す。
func (fake *fakeWorkloadSource) List(context.Context) ([]model.WorkloadRecord, error) {
	return fake.records, fake.err
}

// Wanted は、決めた答えを返す。
func (fake *fakeWorkloadSource) Wanted(_ context.Context, _ sharedmodel.WorkloadID, generation int64) (bool, error) {
	fake.asked = append(fake.asked, generation)
	return fake.wanted, nil
}

// fakeWorkloadCluster は、呼ばれた操作を順に記録する WorkloadCluster の偽物。
type fakeWorkloadCluster struct {
	calls     []string
	failOn    sharedmodel.WorkloadID // この Workload の反映を失敗させる
	guardSaid []bool                 // 作る前の確認の答え
	decrypt   bool                   // true なら、cluster と同じく、反映の中で復号する
}

// ApplyWorkload は、呼ばれたことと、作る前の確認の答えを記録する。
func (fake *fakeWorkloadCluster) ApplyWorkload(ctx context.Context, workload model.Workload, open model.Opener, stillWanted model.CreateGuard) error {
	shown := workload.Spec.Env[0].Value.Reveal()
	if fake.decrypt {
		opened, err := workload.OpenSecrets(open)
		if err != nil {
			return err
		}
		shown = opened.Spec.Env[0].Value.Reveal()
	}
	fake.calls = append(fake.calls, "apply "+workload.ID.String()+" "+shown)
	wanted, err := stillWanted(ctx)
	if err != nil {
		return err
	}
	fake.guardSaid = append(fake.guardSaid, wanted)
	if workload.ID == fake.failOn {
		return errors.New("Kubernetes が断りました")
	}
	return nil
}

// DeleteWorkload は、呼ばれたことを記録する。
func (fake *fakeWorkloadCluster) DeleteWorkload(_ context.Context, ref model.WorkloadRef) error {
	fake.calls = append(fake.calls, "delete "+ref.ID.String())
	return nil
}

// workloadRecord は、秘密の env を1つ持つ、反映できる WorkloadRecord を作る。
func workloadRecord(test *testing.T, id string, mutate func(record *model.WorkloadRecord)) model.WorkloadRecord {
	test.Helper()
	cipher, err := secret.NewCipher("MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA=")
	if err != nil {
		test.Fatal(err)
	}
	sealed, err := cipher.Seal(secret.NewValue("hidden"), secret.Slot{WorkloadID: id, Version: 1, Kind: secret.SlotEnv, Name: "TOKEN"})
	if err != nil {
		test.Fatal(err)
	}
	record := model.WorkloadRecord{
		ID: sharedmodel.WorkloadID(id), TenantID: "t", Name: id, Count: 1, SpecVersion: 1, TenantReady: true,
		Spec: &model.SpecRecord{Env: []sharedmodel.EnvRecord{{Name: "TOKEN", Secret: true, Ciphertext: sealed.Ciphertext, KeyID: sealed.KeyID}}},
	}
	if mutate != nil {
		mutate(&record)
	}
	return record
}

// stepOpener は、テストの鍵で復号する関数。
func stepOpener(test *testing.T) model.Opener {
	test.Helper()
	cipher, err := secret.NewCipher("MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA=")
	if err != nil {
		test.Fatal(err)
	}
	return cipher.Open
}

// TestWorkloadStep_Run は、反映する・消す・飛ばす手順と、失敗の扱いを確かめる。
func TestWorkloadStep_Run(test *testing.T) {
	test.Run("反映するものは反映し、削除は消し、Tenant が ready でないものは何もしない", func(test *testing.T) {
		cluster := &fakeWorkloadCluster{}
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{
			workloadRecord(test, "a", nil),
			workloadRecord(test, "b", func(record *model.WorkloadRecord) { record.DeleteRequested = true }),
			workloadRecord(test, "c", func(record *model.WorkloadRecord) { record.TenantReady = false }),
			workloadRecord(test, "d", func(record *model.WorkloadRecord) { record.TenantDeleting, record.DeleteRequested = true, true }),
		}}
		if err := NewWorkloadStep(source, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if strings.Join(cluster.calls, ",") != "apply a ,delete b" {
			test.Errorf("a の反映と b の削除だけのはずが %v でした", cluster.calls)
		}
	})
	test.Run("1つの Workload が失敗しても、他の反映を続け、失敗を返す", func(test *testing.T) {
		cluster := &fakeWorkloadCluster{failOn: "a"}
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{workloadRecord(test, "a", nil), workloadRecord(test, "b", nil)}}
		err := NewWorkloadStep(source, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context())
		if err == nil || len(cluster.calls) != 2 {
			test.Errorf("両方を試して失敗を返すはずが %v、%v でした", cluster.calls, err)
		}
	})
	test.Run("一覧が読めなければ、何も反映せずに失敗する", func(test *testing.T) {
		cluster := &fakeWorkloadCluster{}
		err := NewWorkloadStep(&fakeWorkloadSource{err: errors.New("DB が落ちました")}, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context())
		if err == nil || len(cluster.calls) != 0 {
			test.Errorf("失敗して何も呼ばないはずが %v、%v でした", cluster.calls, err)
		}
	})
	test.Run("作る前と置き換える前の確認には、判断に使った行の generation を渡す", func(test *testing.T) {
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{workloadRecord(test, "a", func(record *model.WorkloadRecord) { record.Generation = 7 })}}
		if err := NewWorkloadStep(source, &fakeWorkloadCluster{}, stepSecrets(test), NewTenantResults()).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if len(source.asked) != 1 || source.asked[0] != 7 {
			test.Errorf("generation 7 で確かめるはずが %v でした", source.asked)
		}
	})
	test.Run("名前は workload", func(test *testing.T) {
		if NewWorkloadStep(nil, nil, SecretSource{}, nil).Name() != "workload" {
			test.Error("Name は workload のはずです")
		}
	})
}

// TestWorkloadStep_RunDecryptFailure は、復号の失敗が、その Workload だけの失敗になり、削除は復号に頼らないことを確かめる。
func TestWorkloadStep_RunDecryptFailure(test *testing.T) {
	test.Run("復号に失敗した Workload があっても、他の反映と削除を止めない。エラーに値は入らない", func(test *testing.T) {
		cluster := &fakeWorkloadCluster{decrypt: true}
		broken := workloadRecord(test, "a", func(record *model.WorkloadRecord) { record.Spec.Env[0].Ciphertext = "AAAA" })
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{
			broken, workloadRecord(test, "b", nil),
			workloadRecord(test, "c", func(record *model.WorkloadRecord) { record.DeleteRequested = true }),
		}}
		err := NewWorkloadStep(source, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context())
		if !errors.Is(err, secret.ErrDecrypt) || strings.Join(cluster.calls, ",") != "apply b hidden,delete c" {
			test.Errorf("a だけが失敗し、b と c は続くはずが %v、%v でした", cluster.calls, err)
		}
		if strings.Contains(err.Error(), "hidden") {
			test.Errorf("エラーに値が入っています: %v", err)
		}
	})
	test.Run("削除する Workload は、復号できなくても消せる", func(test *testing.T) {
		cluster := &fakeWorkloadCluster{}
		broken := workloadRecord(test, "a", func(record *model.WorkloadRecord) {
			record.DeleteRequested, record.Spec = true, nil
		})
		if err := NewWorkloadStep(&fakeWorkloadSource{records: []model.WorkloadRecord{broken}}, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if strings.Join(cluster.calls, ",") != "delete a" {
			test.Errorf("消すはずが %v でした", cluster.calls)
		}
	})
	test.Run("Step は復号せず、復号の関数を cluster に渡す(復号は、中身を作る直前に cluster が行う)", func(test *testing.T) {
		cluster := &fakeWorkloadCluster{}
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{workloadRecord(test, "a", func(record *model.WorkloadRecord) { record.Spec.Env[0].Ciphertext = "AAAA" })}}
		if err := NewWorkloadStep(source, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context()); err != nil {
			test.Errorf("復号しないので、壊れた暗号文でも Step は失敗しないはずが %v でした", err)
		}
	})
	test.Run("作る前の確認は、DB の読み直しの答えを cluster に渡す", func(test *testing.T) {
		for _, wanted := range []bool{true, false} {
			cluster := &fakeWorkloadCluster{}
			source := &fakeWorkloadSource{wanted: wanted, records: []model.WorkloadRecord{workloadRecord(test, "a", nil)}}
			if err := NewWorkloadStep(source, cluster, stepSecrets(test), NewTenantResults()).Run(test.Context()); err != nil {
				test.Fatal(err)
			}
			if len(cluster.guardSaid) != 1 || cluster.guardSaid[0] != wanted {
				test.Errorf("確認の答えが %v のはずが %v でした", wanted, cluster.guardSaid)
			}
		}
	})
}

// TestWorkloadStep_RunTenantFailed は、同じ回に Tenant の反映が失敗した Tenant の Workload を、反映も削除もしないことを確かめる。
func TestWorkloadStep_RunTenantFailed(test *testing.T) {
	forTenant := func(tenant string) func(record *model.WorkloadRecord) {
		return func(record *model.WorkloadRecord) { record.TenantID = sharedmodel.TenantID(tenant) }
	}
	test.Run("失敗した Tenant の反映は飛ばし、削除は行い、他の Tenant の Workload は反映する", func(test *testing.T) {
		results := NewTenantResults()
		results.Fail("bad")
		cluster := &fakeWorkloadCluster{}
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{
			workloadRecord(test, "a", forTenant("bad")),
			workloadRecord(test, "b", forTenant("good")),
			workloadRecord(test, "c", func(record *model.WorkloadRecord) { forTenant("bad")(record); record.DeleteRequested = true }),
		}}
		if err := NewWorkloadStep(source, cluster, stepSecrets(test), results).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if strings.Join(cluster.calls, ",") != "apply b ,delete c" {
			test.Errorf("b の反映と c の削除だけのはずが %v でした", cluster.calls)
		}
	})
	test.Run("Tenant の一覧を読めなかった回は、どの Workload も反映しない", func(test *testing.T) {
		results := NewTenantResults()
		results.FailAll()
		cluster := &fakeWorkloadCluster{}
		source := &fakeWorkloadSource{wanted: true, records: []model.WorkloadRecord{workloadRecord(test, "a", nil)}}
		if err := NewWorkloadStep(source, cluster, stepSecrets(test), results).Run(test.Context()); err != nil || len(cluster.calls) != 0 {
			test.Errorf("何も呼ばないはずが %v、%v でした", cluster.calls, err)
		}
	})
}

// TestTenantResults_FailedAndReset は、失敗の記録と、回ごとの初期化を確かめる。
func TestTenantResults_FailedAndReset(test *testing.T) {
	results := NewTenantResults()
	if results.Failed("a") {
		test.Error("最初は失敗していないはずです")
	}
	results.Fail("a")
	if !results.Failed("a") || results.Failed("b") {
		test.Error("a だけが失敗のはずです")
	}
	results.Reset()
	if results.Failed("a") {
		test.Error("Reset の後は失敗していないはずです")
	}
	results.FailAll()
	if !results.Failed("zzz") {
		test.Error("FailAll の後は、どの Tenant も失敗のはずです")
	}
}
