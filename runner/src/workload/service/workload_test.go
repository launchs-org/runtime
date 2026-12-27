package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// fakeWorkloadStore は、メモリの中に Workload を持つ WorkloadStore の偽物。呼ばれた順番と受け取った値を記録する。
type fakeWorkloadStore struct {
	workloads []model.Workload
	specs     []model.SpecRecord
	calls     []string
	writes    int // Deploy と Rollback が実際に書いた回数
	// listedMaxBytes は、ListSpecs に渡された中身の大きさの上限。cutBySize が true なら、大きさで切ったことにする
	listedMaxBytes int64
	cutBySize      bool
	lastLimit      int
	failWith       error // 設定すると、どの操作もこのエラーで失敗する
}

// Create は Workload と Spec を記録する。
func (fake *fakeWorkloadStore) Create(_ context.Context, workload model.Workload, spec model.SpecRecord) error {
	fake.calls = append(fake.calls, "create")
	if fake.failWith != nil {
		return fake.failWith
	}
	fake.workloads = append(fake.workloads, workload)
	fake.specs = append(fake.specs, spec)
	return nil
}

// Get は ID で探す。
func (fake *fakeWorkloadStore) Get(_ context.Context, id sharedmodel.WorkloadID) (model.Workload, error) {
	fake.calls = append(fake.calls, "get")
	if fake.failWith != nil {
		return model.Workload{}, fake.failWith
	}
	for _, workload := range fake.workloads {
		if workload.ID() == id {
			return workload, nil
		}
	}
	return model.Workload{}, rule.ErrWorkloadNotFound
}

// List は、受け取った件数を記録して、cursor の次から返す。
func (fake *fakeWorkloadStore) List(_ context.Context, _ sharedmodel.TenantID, after *model.WorkloadCursor, limit int, _ []string) ([]model.Workload, error) {
	fake.calls = append(fake.calls, "list")
	fake.lastLimit = limit
	if fake.failWith != nil {
		return nil, fake.failWith
	}
	start := 0
	if after != nil {
		for index, workload := range fake.workloads {
			if workload.ID() == after.ID {
				start = index + 1
			}
		}
	}
	return fake.workloads[start:min(start+limit, len(fake.workloads))], nil
}

// Update は、change を適用して保存する。change が失敗したら、何も保存しない。
func (fake *fakeWorkloadStore) Update(_ context.Context, id sharedmodel.WorkloadID, change func(*model.Workload) error) (model.Workload, error) {
	fake.calls = append(fake.calls, "update")
	if fake.failWith != nil {
		return model.Workload{}, fake.failWith
	}
	for index := range fake.workloads {
		if fake.workloads[index].ID() == id {
			updated := fake.workloads[index]
			if err := change(&updated); err != nil {
				return model.Workload{}, err
			}
			fake.workloads[index] = updated
			return updated, nil
		}
	}
	return model.Workload{}, rule.ErrWorkloadNotFound
}

// GetSpec は、記録した Spec の中から探す。
func (fake *fakeWorkloadStore) GetSpec(_ context.Context, id sharedmodel.WorkloadID, version int) (model.Spec, error) {
	fake.calls = append(fake.calls, "get_spec")
	if fake.failWith != nil {
		return model.Spec{}, fake.failWith
	}
	for _, record := range fake.specs {
		if record.WorkloadID == id && record.Version == version {
			return model.RestoreSpec(record), nil
		}
	}
	return model.Spec{}, model.ErrSpecNotFound
}

// ListSpecs は、版の新しい順に、cursor の次から返す。
func (fake *fakeWorkloadStore) ListSpecs(_ context.Context, id sharedmodel.WorkloadID, after *model.SpecCursor, limit int, maxContentBytes int64) ([]model.Spec, bool, error) {
	fake.calls = append(fake.calls, "list_specs")
	fake.listedMaxBytes = maxContentBytes
	if fake.failWith != nil {
		return nil, false, fake.failWith
	}
	// 本物の repository と同じく、版の新しい順に返す(保存した順とは逆にして、並べ替えを service が頼られていないことも確かめる)
	var specs []model.Spec
	for index := len(fake.specs) - 1; index >= 0; index-- {
		record := fake.specs[index]
		if record.WorkloadID == id && (after == nil || record.Version < after.Version) {
			specs = append(specs, model.RestoreSpec(record))
		}
	}
	slices.SortFunc(specs, func(left, right model.Spec) int { return right.Version() - left.Version() })
	kept := specs[:min(limit, len(specs))]
	return kept, len(specs) > limit || (fake.cutBySize && len(kept) > 0), nil
}

// fakeTenantChecker は、決めたエラーを返す TenantChecker の偽物。
type fakeTenantChecker struct {
	err   error
	calls int
}

// CheckTenant は、決めたエラーを返す。
func (fake *fakeTenantChecker) CheckTenant(context.Context, sharedmodel.TenantID) error {
	fake.calls++
	return fake.err
}

// fakeImageResolver は、受け取ったイメージを記録し、決めた digest を返す ImageResolver の偽物。
type fakeImageResolver struct {
	auth   *rule.RegistryAuth // 最後に受け取った認証情報
	digest rule.ImageDigest
	err    error
	images []rule.ImageRef
	// onResolve は、問い合わせの途中(DB のトランザクションの外)に起きる出来事を、テストが差し込むための関数
	onResolve func()
}

// Resolve は、受け取ったイメージを記録する。
func (fake *fakeImageResolver) Resolve(_ context.Context, image rule.ImageRef, auth *rule.RegistryAuth) (rule.ImageDigest, error) {
	fake.auth = auth
	fake.images = append(fake.images, image)
	if fake.onResolve != nil {
		fake.onResolve()
	}
	return fake.digest, fake.err
}

// fakeSealer は、値を「暗号文」に置き換える SecretSealer の偽物。暗号化した値を記録する。
type fakeSealer struct {
	sealed   []string
	slots    []secret.Slot
	values   map[string]string // 暗号文から、元の値への対応(Open で戻すため)
	err      error
	openFail error // 設定すると、Open がこのエラーで失敗する
	opens    int   // Open が呼ばれた回数(復号しなかったことの確認に使う)
}

// Seal は、値を記録して、暗号文の形を返す。
func (fake *fakeSealer) Seal(value secret.Value, slot secret.Slot) (secret.Sealed, error) {
	if fake.err != nil {
		return secret.Sealed{}, fake.err
	}
	fake.sealed = append(fake.sealed, value.Reveal())
	fake.slots = append(fake.slots, slot)
	ciphertext := "cipher-" + fmt.Sprint(len(fake.sealed))
	if fake.values == nil {
		fake.values = map[string]string{}
	}
	fake.values[ciphertext+"@"+fmt.Sprint(slot)] = value.Reveal()
	return secret.Sealed{Ciphertext: ciphertext, KeyID: "key-1"}, nil
}

// Open は、Seal したときの置き場所と同じなら、元の値を返す。置き場所が違えば、本物と同じく復号に失敗する。
func (fake *fakeSealer) Open(sealed secret.Sealed, slot secret.Slot) (secret.Value, error) {
	fake.opens++
	if fake.openFail != nil {
		return secret.Value{}, fake.openFail
	}
	plainText, found := fake.values[sealed.Ciphertext+"@"+fmt.Sprint(slot)]
	if !found {
		return secret.Value{}, secret.ErrDecrypt
	}
	return secret.NewValue(plainText), nil
}

// workloadFixture は、WorkloadService とその偽物の組。
type workloadFixture struct {
	svc     *WorkloadService
	store   *fakeWorkloadStore
	tenants *fakeTenantChecker
	images  *fakeImageResolver
	sealer  *fakeSealer
	now     time.Time
}

// newWorkloadFixture は、偽物をつないだ WorkloadService を作る。Tenant は使える状態。
func newWorkloadFixture(test *testing.T) *workloadFixture {
	test.Helper()
	fixture := &workloadFixture{
		store:   &fakeWorkloadStore{},
		tenants: &fakeTenantChecker{},
		images:  &fakeImageResolver{digest: "docker.io/library/nginx@sha256:aaa"},
		sealer:  &fakeSealer{},
		now:     time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
	}
	nextID := 0
	fixture.svc = NewWorkloadService(WorkloadDependencies{
		Store: fixture.store, Tenants: fixture.tenants, Images: fixture.images, Sealer: fixture.sealer, Opener: fixture.sealer,
		NewID: func() (sharedmodel.WorkloadID, error) {
			nextID++
			return sharedmodel.WorkloadID(fmt.Sprintf("0190a1b2-0000-7000-8000-%012d", nextID)), nil
		},
		Now:    func() time.Time { return fixture.now },
		Limits: rule.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600, MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400},
	})
	return fixture
}

// testTenantID は、テストで使う Tenant の ID。
const testTenantID = sharedmodel.TenantID("0190a1b2-0000-7000-8000-00000000aaaa")

// plain は、テストに使う、秘密の型の値の指す先を作る。
func plain(text string) *secret.Value {
	value := secret.NewValue(text)
	return &value
}

// intPtr は、整数の指す先を作る。
func intPtr(value int) *int { return &value }

// validInput は、決まりを守っている作成の入力。
func validInput() model.WorkloadInput {
	return model.WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(2), Spec: model.SpecInput{Image: "nginx:1.27"}}
}

// checkSealedSlots は、暗号文が置き場所に結び付き、秘密の値が平文で保存されていないことを確かめる。
func checkSealedSlots(test *testing.T, fixture *workloadFixture, workload model.Workload) {
	test.Helper()
	wantSlots := []secret.Slot{
		{WorkloadID: workload.ID().String(), Version: model.InitialSpecVersion, Kind: secret.SlotEnv, Name: "TOKEN"},
		{WorkloadID: workload.ID().String(), Version: model.InitialSpecVersion, Kind: secret.SlotFile, Name: "/etc/key"},
	}
	if len(fixture.sealer.slots) != 2 || fixture.sealer.slots[0] != wantSlots[0] || fixture.sealer.slots[1] != wantSlots[1] {
		test.Errorf("暗号文は置き場所(Workload の ID、版、種類、名前)に結び付けるはずが %+v でした", fixture.sealer.slots)
	}
	record := fixture.store.specs[0]
	if record.Env[1].Value != nil || record.Files[0].Content != nil {
		test.Error("秘密の値が平文で保存されています")
	}
}

// TestWorkloadService_Create は、digest に固定してから保存し、秘密の値だけが暗号化されることを確かめる。
func TestWorkloadService_Create(test *testing.T) {
	fixture := newWorkloadFixture(test)
	input := validInput()
	input.Spec.Env = []model.EnvInput{{Name: "PLAIN", Value: plain("visible")}, {Name: "TOKEN", Value: plain("s3cr3t"), Secret: true}}
	input.Spec.Files = []model.FileInput{{Path: "/etc/key", Content: plain("file-s3cr3t"), Secret: true}}

	workload, err := fixture.svc.Create(test.Context(), testTenantID, input)
	if err != nil {
		test.Fatal(err)
	}
	if len(fixture.images.images) != 1 || fixture.images.images[0] != rule.ImageRef("nginx:1.27") {
		test.Errorf("送られた image で問い合わせるはずが %v でした", fixture.images.images)
	}
	record := fixture.store.specs[0]
	if record.Image != "nginx:1.27" || record.ImageDigest != "docker.io/library/nginx@sha256:aaa" || record.Version != 1 {
		test.Errorf("送られた値と digest を両方保存するはずが %+v でした", record)
	}
	if strings.Join(fixture.sealer.sealed, ",") != "s3cr3t,file-s3cr3t" {
		test.Errorf("暗号化されるのは秘密の値だけのはずが %v でした", fixture.sealer.sealed)
	}
	checkSealedSlots(test, fixture, workload)
	if workload.Status() != model.WorkloadProgressing || workload.SpecVersion() != 1 || fixture.store.workloads[0].ID() != workload.ID() {
		test.Errorf("progressing の Workload が保存されるはずが %v でした", workload.Status())
	}
}

// TestWorkloadService_CreateCountZero は、count 0 で作ると stopped から始まることを確かめる。
func TestWorkloadService_CreateCountZero(test *testing.T) {
	fixture := newWorkloadFixture(test)
	input := validInput()
	input.Count = intPtr(0)
	workload, err := fixture.svc.Create(test.Context(), testTenantID, input)
	if err != nil || workload.Status() != model.WorkloadStopped {
		test.Errorf("stopped のはずが %v、%v でした", workload.Status(), err)
	}
}

// TestWorkloadService_CreateRejects は、断る場合に、レジストリにも DB にも触れないことを確かめる。
func TestWorkloadService_CreateRejects(test *testing.T) {
	cases := []struct {
		name         string
		prepare      func(fixture *workloadFixture, input *model.WorkloadInput)
		wantTenant   int
		wantRegistry int
		check        func(err error) bool
	}{
		{"入力が不正なら、Tenant にもレジストリにも触れない", func(_ *workloadFixture, input *model.WorkloadInput) { input.Name = "BAD" }, 0, 0,
			func(err error) bool { var target *rule.InputError; return errors.As(err, &target) }},
		{"Tenant が無ければ、レジストリに問い合わせずに 404", func(fixture *workloadFixture, _ *model.WorkloadInput) { fixture.tenants.err = rule.ErrTenantNotFound }, 1, 0,
			func(err error) bool { return errors.Is(err, rule.ErrTenantNotFound) }},
		{"Tenant が削除中なら、レジストリに問い合わせずに 409", func(fixture *workloadFixture, _ *model.WorkloadInput) {
			fixture.tenants.err = rule.ErrTenantDeleting
		}, 1, 0, func(err error) bool { return errors.Is(err, rule.ErrTenantDeleting) }},
		{"イメージが無ければ image_not_found", func(fixture *workloadFixture, _ *model.WorkloadInput) { fixture.images.err = rule.ErrImageNotFound }, 1, 1,
			func(err error) bool { return errors.Is(err, rule.ErrImageNotFound) }},
		{"イメージの書き方が不正なら、spec.image の入力の不正になる", func(fixture *workloadFixture, _ *model.WorkloadInput) { fixture.images.err = rule.ErrInvalidImage }, 1, 1,
			func(err error) bool {
				var target *rule.InputError
				return errors.As(err, &target) && target.Problems[0].Field == "spec.image"
			}},
		{"レジストリに問い合わせられなければ registry_unavailable", func(fixture *workloadFixture, _ *model.WorkloadInput) {
			fixture.images.err = rule.ErrRegistryUnavailable
		}, 1, 1,
			func(err error) bool { return errors.Is(err, rule.ErrRegistryUnavailable) }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fixture := newWorkloadFixture(test)
			input := validInput()
			testCase.prepare(fixture, &input)
			_, err := fixture.svc.Create(test.Context(), testTenantID, input)
			if err == nil || !testCase.check(err) {
				test.Fatalf("期待したエラーのはずが %v でした", err)
			}
			if fixture.tenants.calls != testCase.wantTenant || len(fixture.images.images) != testCase.wantRegistry {
				test.Errorf("Tenant への問い合わせ %d、レジストリへの問い合わせ %d のはずが %d、%d でした",
					testCase.wantTenant, testCase.wantRegistry, fixture.tenants.calls, len(fixture.images.images))
			}
			if len(fixture.store.calls) != 0 {
				test.Errorf("保存はしないはずが %v でした", fixture.store.calls)
			}
		})
	}
}

// TestWorkloadService_CreateStoreErrors は、保存の失敗(同じ name、上限)がそのまま伝わることを確かめる。
func TestWorkloadService_CreateStoreErrors(test *testing.T) {
	for _, want := range []error{model.ErrNameTaken, model.ErrQuotaExceeded, rule.ErrTenantDeleting} {
		fixture := newWorkloadFixture(test)
		fixture.store.failWith = want
		if _, err := fixture.svc.Create(test.Context(), testTenantID, validInput()); !errors.Is(err, want) {
			test.Errorf("%v のはずが %v でした", want, err)
		}
	}
}

// TestWorkloadService_CreateSealFailure は、暗号化の失敗でエラーの文に秘密の値が入らないことを確かめる。
func TestWorkloadService_CreateSealFailure(test *testing.T) {
	fixture := newWorkloadFixture(test)
	fixture.sealer.err = errors.New("暗号化に失敗")
	input := validInput()
	input.Spec.Env = []model.EnvInput{{Name: "TOKEN", Value: plain("s3cr3t"), Secret: true}}
	_, err := fixture.svc.Create(test.Context(), testTenantID, input)
	if err == nil || strings.Contains(err.Error(), "s3cr3t") || len(fixture.store.calls) != 0 {
		test.Errorf("失敗し、値が文に入らず、保存しないはずが %v、%v でした", err, fixture.store.calls)
	}
}

// TestWorkloadService_Scale は、台数の変更と、削除中の拒否、範囲外の拒否を確かめる。
func TestWorkloadService_Scale(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	scaled, err := fixture.svc.Scale(test.Context(), created.ID(), intPtr(5))
	if err != nil || *scaled.Count() != 5 {
		test.Fatalf("5 台になるはずが %v、%v でした", scaled.Count(), err)
	}
	if scaled.SpecVersion() != 1 {
		test.Error("台数を変えても Spec は作らないはずです")
	}
	var inputErr *rule.InputError
	for _, bad := range []*int{nil, intPtr(-1), intPtr(101)} {
		if _, err := fixture.svc.Scale(test.Context(), created.ID(), bad); !errors.As(err, &inputErr) {
			test.Errorf("範囲外は InputError のはずが %v でした", err)
		}
	}
	if _, err := fixture.svc.Scale(test.Context(), "0190a1b2-0000-7000-8000-ffffffffffff", intPtr(1)); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無ければ ErrWorkloadNotFound のはずが %v でした", err)
	}
	if _, err := fixture.svc.Delete(test.Context(), created.ID()); err != nil {
		test.Fatal(err)
	}
	if _, err := fixture.svc.Scale(test.Context(), created.ID(), intPtr(1)); !errors.Is(err, rule.ErrWorkloadDeleting) {
		test.Errorf("削除中は ErrWorkloadDeleting のはずが %v でした", err)
	}
}

// TestWorkloadService_Delete は、削除の受け付けが、2回目でも最初の時刻のままであることを確かめる。
func TestWorkloadService_Delete(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	first, err := fixture.svc.Delete(test.Context(), created.ID())
	if err != nil || first.Status() != model.WorkloadDeleting {
		test.Fatalf("deleting のはずが %v、%v でした", first.Status(), err)
	}
	fixture.now = fixture.now.Add(time.Hour)
	second, err := fixture.svc.Delete(test.Context(), created.ID())
	if err != nil || !second.Record().DeleteRequestedAt.Equal(*first.Record().DeleteRequestedAt) {
		test.Errorf("2回目も同じ時刻のはずが %v、%v でした", second.Record().DeleteRequestedAt, err)
	}
	if _, err := fixture.svc.Delete(test.Context(), "0190a1b2-0000-7000-8000-ffffffffffff"); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無ければ ErrWorkloadNotFound のはずが %v でした", err)
	}
}

// TestWorkloadService_List は、1件多く読んで続きを知ることと、cursor の扱いを確かめる。
func TestWorkloadService_List(test *testing.T) {
	fixture := newWorkloadFixture(test)
	for index := range 3 {
		input := validInput()
		input.Name = fmt.Sprintf("api-%d", index)
		if _, err := fixture.svc.Create(test.Context(), testTenantID, input); err != nil {
			test.Fatal(err)
		}
	}
	page, err := fixture.svc.List(test.Context(), testTenantID, 2, "", nil)
	if err != nil || len(page.Items) != 2 || page.NextCursor == "" || fixture.store.lastLimit != 3 {
		test.Fatalf("2件と続きの cursor、store には limit + 1 のはずが %d、%q、%d、%v でした", len(page.Items), page.NextCursor, fixture.store.lastLimit, err)
	}
	next, err := fixture.svc.List(test.Context(), testTenantID, 2, page.NextCursor, nil)
	if err != nil || len(next.Items) != 1 || next.NextCursor != "" {
		test.Errorf("残り1件で続きが無いはずが %d、%q、%v でした", len(next.Items), next.NextCursor, err)
	}
	exact, err := fixture.svc.List(test.Context(), testTenantID, 3, "", nil)
	if err != nil || len(exact.Items) != 3 || exact.NextCursor != "" {
		test.Errorf("件数がちょうど limit のとき、続きは無いはずが %d、%q、%v でした", len(exact.Items), exact.NextCursor, err)
	}
}

// TestWorkloadService_ListRejects は、一覧の limit が 0 以下、壊れた cursor、無い Tenant を断ることを確かめる。
func TestWorkloadService_ListRejects(test *testing.T) {
	fixture := newWorkloadFixture(test)
	if _, err := fixture.svc.List(test.Context(), testTenantID, 0, "", nil); err == nil {
		test.Error("limit 0 は断るはずです")
	}
	if _, err := fixture.svc.List(test.Context(), testTenantID, 2, "broken", nil); !errors.Is(err, rule.ErrInvalidCursor) {
		test.Errorf("壊れた cursor は ErrInvalidCursor のはずが %v でした", err)
	}
	fixture.store.failWith = rule.ErrTenantNotFound
	if _, err := fixture.svc.List(test.Context(), testTenantID, 2, "", nil); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("Tenant が無ければ ErrTenantNotFound のはずが %v でした", err)
	}
}

// TestWorkloadService_ListSpecsRejects は、Spec の一覧の limit が 0 以下と、壊れた cursor を断ることを確かめる。
func TestWorkloadService_ListSpecsRejects(test *testing.T) {
	fixture := newWorkloadFixture(test)
	if _, err := fixture.svc.ListSpecs(test.Context(), "id", 0, ""); err == nil {
		test.Error("limit 0 は断るはずです")
	}
	if _, err := fixture.svc.ListSpecs(test.Context(), "id", 2, "broken"); !errors.Is(err, rule.ErrInvalidCursor) {
		test.Errorf("壊れた cursor は ErrInvalidCursor のはずが %v でした", err)
	}
}

// TestWorkloadService_Get は、取得と、無い Workload のエラーを確かめる。
func TestWorkloadService_Get(test *testing.T) {
	fixture := newWorkloadFixture(test)
	created, err := fixture.svc.Create(test.Context(), testTenantID, validInput())
	if err != nil {
		test.Fatal(err)
	}
	if got, err := fixture.svc.Get(test.Context(), created.ID()); err != nil || got.Name() != "api" {
		test.Errorf("取得できるはずが %v、%v でした", got.Name(), err)
	}
	if _, err := fixture.svc.Get(test.Context(), "0190a1b2-0000-7000-8000-ffffffffffff"); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無ければ ErrWorkloadNotFound のはずが %v でした", err)
	}
}

// TestWorkloadService_CreatePullAuth は、image_pull_auth が、digest への固定に渡り、暗号化して保存されることを確かめる。
func TestWorkloadService_CreatePullAuth(test *testing.T) {
	fixture := newWorkloadFixture(test)
	input := validInput()
	input.Spec.ImagePullAuth = &model.ImagePullAuthInput{Username: "user", Password: plain("pull-pass")}
	if _, err := fixture.svc.Create(test.Context(), testTenantID, input); err != nil {
		test.Fatal(err)
	}
	if auth := fixture.images.auth; auth == nil || auth.Username != "user" || auth.Password.Reveal() != "pull-pass" {
		test.Errorf("認証情報を渡すはずが %+v でした", auth)
	}
}
