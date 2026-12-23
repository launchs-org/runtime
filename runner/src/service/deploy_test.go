package service

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// secretLeak は、ログとエラーに出てはいけない秘密の値(見張り用の偽の値)を返す。
// 定数にしないのは、本物の鍵と見間違えられないようにするため。
func secretLeak() string { return strings.Repeat("leak-", 2) + "canary" }

// deployInput は、デプロイのテストに使う入力。秘密の env と、秘密でない env、ポートを持つ。
func deployInput() model.SpecInput {
	return model.SpecInput{
		Image: "nginx:1.27",
		Env:   []model.EnvInput{{Name: "PLAIN", Value: plain("visible")}, {Name: "TOKEN", Value: plain(secretLeak()), Secret: true}},
		Files: []model.FileInput{{Path: "/etc/key", Content: plain("file-" + secretLeak()), Secret: true}},
		Ports: []model.PortInput{{Name: "http", Port: 80, Protocol: "http"}},
	}
}

// createDeployTarget は、deployInput で Workload を作る(版 1)。
func createDeployTarget(test *testing.T, fixture *workloadFixture) model.Workload {
	test.Helper()
	input := validInput()
	input.Spec = deployInput()
	workload, err := fixture.svc.Create(test.Context(), testTenantID, input)
	if err != nil {
		test.Fatal(err)
	}
	return workload
}

// captureLog は、既定のログの出力先を、テストの間だけ入れ替えて、出力を集める。
func captureLog(test *testing.T) *bytes.Buffer {
	test.Helper()
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	test.Cleanup(func() { slog.SetDefault(previous) })
	return &output
}

// TestWorkloadService_DeployNewVersion は、中身が違えば新しい版ができ、その版の置き場所で暗号化されることを確かめる。
func TestWorkloadService_DeployNewVersion(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := createDeployTarget(test, fixture)
	fixture.images.digest = "docker.io/library/nginx@sha256:bbb"
	fixture.sealer.slots = nil
	input := deployInput()
	input.Env[0].Value = plain("changed")

	deployed, err := fixture.svc.Deploy(test.Context(), workload.ID(), input)
	if err != nil {
		test.Fatal(err)
	}
	record := fixture.store.specs[len(fixture.store.specs)-1]
	if deployed.SpecVersion() != 2 || record.Version != 2 || record.ImageDigest != "docker.io/library/nginx@sha256:bbb" {
		test.Errorf("版 2 と新しい digest のはずが %d、%+v でした", deployed.SpecVersion(), record)
	}
	if deployed.Record().Generation != workload.Record().Generation+1 || deployed.Status() != model.WorkloadProgressing {
		test.Errorf("generation が増えて progressing のはずが %+v でした", deployed.Record())
	}
	if len(fixture.sealer.slots) == 0 {
		test.Fatal("暗号化した値が1つも無く、置き場所の確認が空振りになります")
	}
	for _, slot := range fixture.sealer.slots {
		if slot.Version != 2 || slot.WorkloadID != workload.ID().String() {
			test.Errorf("暗号文は新しい版(2)の置き場所に結び付けるはずが %+v でした", slot)
		}
	}
}

// TestWorkloadService_DeploySameContent は、同じ中身(並び順とタグの書き方だけが違うものを含む)では何も書かず、暗号化もしないことを確かめる。
func TestWorkloadService_DeploySameContent(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(input *model.SpecInput)
	}{
		{"そのまま送り直す", func(*model.SpecInput) {}},
		{"env と files の並び順だけを変える", func(input *model.SpecInput) { input.Env[0], input.Env[1] = input.Env[1], input.Env[0] }},
		{"タグの書き方だけを変える(digest は同じ)", func(input *model.SpecInput) { input.Image = "nginx:latest" }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fixture := newWorkloadFixture(test)
			workload := createDeployTarget(test, fixture)
			sealedBefore := len(fixture.sealer.sealed)
			input := deployInput()
			testCase.mutate(&input)

			deployed, err := fixture.svc.Deploy(test.Context(), workload.ID(), input)
			if err != nil {
				test.Fatal(err)
			}
			if fixture.store.writes != 0 || len(fixture.store.specs) != 1 || deployed.SpecVersion() != 1 {
				test.Errorf("何も書かず、版は 1 のままのはずが 書き込み %d、版 %d でした", fixture.store.writes, deployed.SpecVersion())
			}
			if deployed.Record().Generation != workload.Record().Generation || !deployed.Record().UpdatedAt.Equal(workload.Record().UpdatedAt) {
				test.Error("generation も updated_at も変わらないはずです")
			}
			if len(fixture.sealer.sealed) != sealedBefore {
				test.Error("同じ中身では暗号化しないはずです(版が決まる前に暗号化しない)")
			}
		})
	}
}

// TestWorkloadService_DeployDifferentSecret は、秘密の値が違うか、secret の印だけが違えば、新しい版ができることを確かめる。
func TestWorkloadService_DeployDifferentSecret(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(input *model.SpecInput)
	}{
		{"秘密の env の値が違う", func(input *model.SpecInput) { input.Env[1].Value = plain("other") }},
		{"秘密のファイルの中身が違う", func(input *model.SpecInput) { input.Files[0].Content = plain("other") }},
		{"値は同じで secret の印だけが違う", func(input *model.SpecInput) { input.Env[1].Secret = false }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fixture := newWorkloadFixture(test)
			workload := createDeployTarget(test, fixture)
			input := deployInput()
			testCase.mutate(&input)
			deployed, err := fixture.svc.Deploy(test.Context(), workload.ID(), input)
			if err != nil || deployed.SpecVersion() != 2 {
				test.Errorf("版 2 のはずが %v、%v でした", deployed.SpecVersion(), err)
			}
		})
	}
}

// TestWorkloadService_DeployUndecryptable は、今の版の秘密の値を復号できないとき、違う中身とみなして新しい版を作り、
// 警告に値も鍵も暗号文も出さないことを確かめる。
func TestWorkloadService_DeployUndecryptable(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := createDeployTarget(test, fixture)
	fixture.sealer.openFail = secret.ErrUnknownKey
	output := captureLog(test)

	deployed, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput())
	if err != nil || deployed.SpecVersion() != 2 {
		test.Fatalf("同じ中身でも、復号できなければ版 2 ができるはずが %v、%v でした", deployed.SpecVersion(), err)
	}
	logged := output.String()
	if !strings.Contains(logged, "WARN") || !strings.Contains(logged, workload.ID().String()) {
		test.Errorf("警告が Workload つきで出るはずが %q でした", logged)
	}
	for _, forbidden := range []string{secretLeak(), "cipher-", "key-1"} {
		if strings.Contains(logged, forbidden) {
			test.Errorf("ログに %q が出ています: %s", forbidden, logged)
		}
	}
}

// TestWorkloadService_DeployDifferentSkipsDecrypt は、秘密でない項目がもう違うなら、秘密の値を復号しない(鍵を失っていても、
// 警告なしに新しい版ができる)ことと、同じ形のときだけ復号することを確かめる。
func TestWorkloadService_DeployDifferentSkipsDecrypt(test *testing.T) {
	test.Run("秘密でない env が違えば、復号しない", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		fixture.sealer.openFail = secret.ErrUnknownKey
		fixture.sealer.opens = 0
		output := captureLog(test)
		input := deployInput()
		input.Env[0].Value = plain("changed")
		deployed, err := fixture.svc.Deploy(test.Context(), workload.ID(), input)
		if err != nil || deployed.SpecVersion() != 2 {
			test.Fatalf("版 2 のはずが %v、%v でした", deployed.SpecVersion(), err)
		}
		if fixture.sealer.opens != 0 || strings.Contains(output.String(), "WARN") {
			test.Errorf("復号も警告もしないはずが %d 回、%q でした", fixture.sealer.opens, output.String())
		}
	})
	test.Run("形が同じなら、復号して比べる", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		fixture.sealer.opens = 0
		if _, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput()); err != nil || fixture.sealer.opens == 0 {
			test.Errorf("復号して同じと判断するはずが %d 回、%v でした", fixture.sealer.opens, err)
		}
	})
}

// TestWorkloadService_DeployDeletedMeanwhile は、レジストリに問い合わせている間に削除が確定したら、同じ中身でも、
// 何も変わらないと答えず、削除中として断ることを確かめる(保存の中で、もう一度確かめる)。
func TestWorkloadService_DeployDeletedMeanwhile(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := createDeployTarget(test, fixture)
	fixture.images.onResolve = func() {
		deleting := fixture.store.workloads[0]
		deleting.RequestDelete(fixture.now)
		fixture.store.workloads[0] = deleting
	}
	if _, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput()); !errors.Is(err, model.ErrWorkloadDeleting) {
		test.Errorf("同じ中身でも ErrWorkloadDeleting のはずが %v でした", err)
	}
	if fixture.store.writes != 0 {
		test.Error("何も書かないはずです")
	}
}

// TestWorkloadService_DeployVersionNumber は、巻き戻した後のデプロイが、一番大きい版 + 1 になることを確かめる。
func TestWorkloadService_DeployVersionNumber(test *testing.T) {
	fixture := newWorkloadFixture(test)
	workload := createDeployTarget(test, fixture)
	for _, tag := range []string{"2", "3"} {
		input := deployInput()
		input.Env[0].Value = plain(tag)
		if _, err := fixture.svc.Deploy(test.Context(), workload.ID(), input); err != nil {
			test.Fatal(err)
		}
	}
	rolled, err := fixture.svc.Rollback(test.Context(), workload.ID(), model.SpecVersion(1))
	if err != nil || rolled.SpecVersion() != 1 {
		test.Fatalf("版 1 に戻るはずが %v、%v でした", rolled.SpecVersion(), err)
	}
	input := deployInput()
	input.Env[0].Value = plain("4")
	deployed, err := fixture.svc.Deploy(test.Context(), workload.ID(), input)
	if err != nil || deployed.SpecVersion() != 4 {
		test.Errorf("巻き戻した後でも、一番大きい版 3 の次の 4 のはずが %v、%v でした", deployed.SpecVersion(), err)
	}
}

// TestWorkloadService_DeployRefusals は、Workload が無い、削除中、入力の不正、イメージの不正では、
// 保存せず、無い、削除中なら、レジストリに問い合わせる前に断ることを確かめる。
func TestWorkloadService_DeployRefusals(test *testing.T) {
	test.Run("Workload が無ければ 404 相当で、レジストリに問い合わせない", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		_, err := fixture.svc.Deploy(test.Context(), "0190a1b2-0000-7000-8000-00000000ffff", deployInput())
		if !errors.Is(err, model.ErrWorkloadNotFound) || len(fixture.images.images) != 0 {
			test.Errorf("ErrWorkloadNotFound で問い合わせないはずが %v、%v でした", err, fixture.images.images)
		}
	})
	test.Run("削除中の Workload は断り、レジストリに問い合わせない", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		if _, err := fixture.svc.Delete(test.Context(), workload.ID()); err != nil {
			test.Fatal(err)
		}
		fixture.images.images = nil // 作成のときの問い合わせは数えない
		_, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput())
		if !errors.Is(err, model.ErrWorkloadDeleting) || len(fixture.images.images) != 0 || fixture.store.writes != 0 {
			test.Errorf("ErrWorkloadDeleting で問い合わせず書かないはずが %v、%v でした", err, fixture.images.images)
		}
	})
	test.Run("削除中の Workload には、同じ中身でも 409(何も変わらないと言わない)", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		if _, err := fixture.svc.Delete(test.Context(), workload.ID()); err != nil {
			test.Fatal(err)
		}
		fixture.images.images = nil
		if _, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput()); !errors.Is(err, model.ErrWorkloadDeleting) {
			test.Errorf("ErrWorkloadDeleting のはずが %v でした", err)
		}
	})
}

// TestWorkloadService_DeployInvalid は、入力の不正とイメージの不正の項目の場所に spec. が付かないこと、
// イメージが無いときに書かないことを確かめる。
func TestWorkloadService_DeployInvalid(test *testing.T) {
	test.Run("入力の不正は、spec. を付けない場所で返し、レジストリに問い合わせない", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		input := deployInput()
		input.Image = ""
		input.Ports = []model.PortInput{{Name: "http", Port: 0, Protocol: "http"}}
		fixture.images.images = nil // 作成のときの問い合わせは数えない
		_, err := fixture.svc.Deploy(test.Context(), workload.ID(), input)
		var inputErr *rule.InputError
		if !errors.As(err, &inputErr) || len(fixture.images.images) != 0 {
			test.Fatalf("InputError のはずが %v でした", err)
		}
		for _, problem := range inputErr.Problems {
			if strings.HasPrefix(problem.Field, "spec.") {
				test.Errorf("項目の場所に spec. が付いています: %s", problem.Field)
			}
		}
		if inputErr.Problems[0].Field != "image" || inputErr.Problems[1].Field != "ports[0].port" {
			test.Errorf("image と ports[0].port のはずが %+v でした", inputErr.Problems)
		}
	})
	test.Run("イメージの書き方の誤りは、項目の場所 image で返す", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		fixture.images.err = model.ErrInvalidImage
		_, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput())
		var inputErr *rule.InputError
		if !errors.As(err, &inputErr) || inputErr.Problems[0].Field != "image" {
			test.Errorf("image の InputError のはずが %v でした", err)
		}
	})
	test.Run("イメージが無ければそのまま返し、書かない", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		fixture.images.err = model.ErrImageNotFound
		if _, err := fixture.svc.Deploy(test.Context(), workload.ID(), deployInput()); !errors.Is(err, model.ErrImageNotFound) || fixture.store.writes != 0 {
			test.Errorf("ErrImageNotFound で書かないはずが %v でした", err)
		}
	})
}

// TestWorkloadService_Rollback は、巻き戻しの決まりを確かめる。
func TestWorkloadService_Rollback(test *testing.T) {
	prepare := func(test *testing.T) (*workloadFixture, sharedmodel.WorkloadID) {
		test.Helper()
		fixture := newWorkloadFixture(test)
		workload := createDeployTarget(test, fixture)
		input := deployInput()
		input.Ports = nil
		if _, err := fixture.svc.Deploy(test.Context(), workload.ID(), input); err != nil {
			test.Fatal(err)
		}
		fixture.store.writes = 0
		return fixture, workload.ID()
	}
	test.Run("前の版に戻り、新しい版は作らず、その版のポートの有無になる", func(test *testing.T) {
		fixture, id := prepare(test)
		rolled, err := fixture.svc.Rollback(test.Context(), id, model.SpecVersion(1))
		if err != nil || rolled.SpecVersion() != 1 || len(fixture.store.specs) != 2 || rolled.InternalAddress(model.ClusterDomain{}) == nil {
			test.Errorf("版 1 で版は増えず、アドレスがあるはずが %v、%v でした", rolled.Record(), err)
		}
	})
	test.Run("今の版を指すと、何も書かない", func(test *testing.T) {
		fixture, id := prepare(test)
		if _, err := fixture.svc.Rollback(test.Context(), id, model.SpecVersion(2)); err != nil || fixture.store.writes != 0 {
			test.Errorf("何も書かないはずが %v、書き込み %d でした", err, fixture.store.writes)
		}
	})
	test.Run("無い版は ErrSpecNotFound", func(test *testing.T) {
		fixture, id := prepare(test)
		if _, err := fixture.svc.Rollback(test.Context(), id, model.SpecVersion(9)); !errors.Is(err, model.ErrSpecNotFound) {
			test.Errorf("ErrSpecNotFound のはずが %v でした", err)
		}
	})
	test.Run("削除中は断る", func(test *testing.T) {
		fixture, id := prepare(test)
		if _, err := fixture.svc.Delete(test.Context(), id); err != nil {
			test.Fatal(err)
		}
		if _, err := fixture.svc.Rollback(test.Context(), id, model.SpecVersion(1)); !errors.Is(err, model.ErrWorkloadDeleting) {
			test.Errorf("ErrWorkloadDeleting のはずが %v でした", err)
		}
	})
	test.Run("Workload が無ければ ErrWorkloadNotFound", func(test *testing.T) {
		fixture := newWorkloadFixture(test)
		if _, err := fixture.svc.Rollback(test.Context(), "0190a1b2-0000-7000-8000-00000000ffff", model.SpecVersion(1)); !errors.Is(err, model.ErrWorkloadNotFound) {
			test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
		}
	})
}
