//go:build dbtest

package repository

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/launchs-org/runner/base/auth"
	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// testLimits は、既定の上限。
func testLimits() model.Limits {
	return model.Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600, MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400}
}

// plain は、テストに使う、秘密の型の値の指す先を作る。
func plain(text string) *secret.Value {
	value := secret.NewValue(text)
	return &value
}

// countRows は、条件に合う行の数を返す。数えるのに失敗したら、テストを止める(失敗を捨てて 0 と読み違えないため)。
func countRows(test *testing.T, db *gorm.DB, table, where string, args ...any) int64 {
	test.Helper()
	var count int64
	query := db.Table(table)
	if where != "" {
		query = query.Where(where, args...)
	}
	if err := query.Count(&count).Error; err != nil {
		test.Fatalf("%s の行の数を数えられません: %v", table, err)
	}
	return count
}

// newTestCipher は、テストに使う暗号化の道具を作る。
func newTestCipher(test *testing.T) *secret.Cipher {
	test.Helper()
	cipher, err := secret.NewCipher(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// workloadFixture は、DB と、その上の Tenant の repository と Workload の repository。
type workloadFixture struct {
	db      *gorm.DB
	tenants *TenantRepository
	repo    *WorkloadRepository
	cipher  *secret.Cipher
}

// newWorkloadFixture は、使い捨ての DB に接続する。
func newWorkloadFixture(test *testing.T) *workloadFixture {
	test.Helper()
	db := openTestDB(test)
	return &workloadFixture{db: db, tenants: NewTenantRepository(db), repo: NewWorkloadRepository(db), cipher: newTestCipher(test)}
}

// createTenant は、Workload の数の上限を決めて Tenant を作る。
func (fixture *workloadFixture) createTenant(test *testing.T, workloads int) model.Tenant {
	test.Helper()
	tenant := newTenant(test, "org", time.Now())
	record := tenant.Record()
	record.Quota.Workloads = workloads
	tenant = model.RestoreTenant(record)
	if err := fixture.tenants.Create(test.Context(), tenant); err != nil {
		test.Fatal(err)
	}
	return tenant
}

// build は、Workload と Spec(v1)を作る。秘密の env と file を1つずつ持つ。
func (fixture *workloadFixture) build(test *testing.T, tenantID sharedmodel.TenantID, name string, createdAt time.Time) (model.Workload, model.SpecRecord) {
	test.Helper()
	count := 2
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: name, Type: "long_running", Count: &count, Spec: model.SpecInput{
		Image:          "nginx:1.27",
		APIPermissions: []auth.PermissionInput{{Action: "workload.read", Workload: "*"}},
		Command:        []string{"nginx"},
		Env:            []model.EnvInput{{Name: "PLAIN", Value: plain("visible")}, {Name: "TOKEN", Value: plain("plain-s3cr3t"), Secret: true}},
		Files:          []model.FileInput{{Path: "/etc/key", Content: plain("file-s3cr3t"), Secret: true}},
		Ports:          []model.PortInput{{Name: "web", Port: 80, Protocol: "http"}},
	}}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	id, err := model.NewWorkloadID()
	if err != nil {
		test.Fatal(err)
	}
	spec, err := request.Spec().Publish(1, model.ImageDigest("docker.io/library/nginx@sha256:aaa"), createdAt).Record(id, fixture.cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	return model.NewWorkload(id, tenantID, request, createdAt), spec
}

// create は、Workload を作り、失敗したら止める。
func (fixture *workloadFixture) create(test *testing.T, tenantID sharedmodel.TenantID, name string) model.Workload {
	test.Helper()
	workload, spec := fixture.build(test, tenantID, name, time.Now())
	if err := fixture.repo.Create(test.Context(), workload, spec); err != nil {
		test.Fatal(err)
	}
	return workload
}

// TestWorkloadRepository_Create は、保存と読み出し(Spec v1 を同じトランザクションで作る)と、
// 秘密の値が平文で入らないことを確かめる。
func TestWorkloadRepository_Create(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")

	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil {
		test.Fatal(err)
	}
	want := workload.Record()
	if got.Record().ID != want.ID || got.Name() != "api" || *got.Count() != 2 || got.SpecVersion() != 1 || !got.Record().CreatedAt.Equal(want.CreatedAt) {
		test.Errorf("保存した値が読めるはずが %+v でした", got.Record())
	}
	if got.Status() != model.WorkloadProgressing || got.InternalAddress(model.ClusterDomain{}) == nil || got.ReadyCount() != 0 || len(got.Reasons()) != 0 {
		test.Errorf("まだ見ていない状態のはずが %v、%v でした", got.Status(), got.InternalAddress(model.ClusterDomain{}))
	}

	spec, err := fixture.repo.GetSpec(test.Context(), workload.ID(), 1)
	if err != nil || spec.ImageDigest() != "docker.io/library/nginx@sha256:aaa" || spec.Image() != "nginx:1.27" {
		test.Fatalf("v1 が読めるはずが %v、%v でした", spec.ImageDigest(), err)
	}
	if value, ok := spec.Env()[0].PlainValue(); !ok || value != "visible" || !spec.Env()[1].IsSecret() {
		test.Error("秘密でない env は値が読め、秘密の env は印だけのはずです")
	}

	if permissions := spec.APIPermissions(); len(permissions) != 1 || permissions[0].Action() != rule.ActionRead || permissions[0].Workload() != "*" {
		test.Errorf("api_permissions が読めるはずが %v でした", permissions)
	}

	var stored string
	if err := fixture.db.Raw("SELECT env::text || files::text || command::text FROM specs WHERE workload_id = ?", workload.ID().String()).Scan(&stored).Error; err != nil {
		test.Fatal(err)
	}
	for _, plain := range []string{"plain-s3cr3t", "file-s3cr3t"} {
		if strings.Contains(stored, plain) {
			test.Errorf("specs に秘密の値 %q が平文で入っています: %s", plain, stored)
		}
	}
	if !strings.Contains(stored, "ciphertext") || !strings.Contains(stored, "visible") {
		test.Errorf("秘密の値は暗号文、秘密でない値は平文で入るはずが %s でした", stored)
	}
	var watcherColumns int
	if err := fixture.db.Raw("SELECT count(*) FROM workloads WHERE status IS NOT NULL OR observed_spec_version IS NOT NULL OR observed_generation IS NOT NULL OR ready_count IS NOT NULL OR unready_since IS NOT NULL OR exit_code IS NOT NULL OR finished_at IS NOT NULL").Scan(&watcherColumns).Error; err != nil || watcherColumns != 0 {
		test.Errorf("watcher の列は NULL のままのはずが %d 行、%v でした", watcherColumns, err)
	}
}

// TestWorkloadRepository_NameUnique は、name が Tenant の中で一意(削除中も)で、別の Tenant なら同じ name でよいことを確かめる。
func TestWorkloadRepository_NameUnique(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant, other := fixture.createTenant(test, 10), fixture.createTenant(test, 10)
	first := fixture.create(test, tenant.ID(), "api")

	duplicate, spec := fixture.build(test, tenant.ID(), "api", time.Now())
	if err := fixture.repo.Create(test.Context(), duplicate, spec); !errors.Is(err, model.ErrNameTaken) {
		test.Errorf("同じ name は ErrNameTaken のはずが %v でした", err)
	}
	if _, err := fixture.repo.Update(test.Context(), first.ID(), func(workload *model.Workload) error {
		workload.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	duplicate, spec = fixture.build(test, tenant.ID(), "api", time.Now())
	if err := fixture.repo.Create(test.Context(), duplicate, spec); !errors.Is(err, model.ErrNameTaken) {
		test.Errorf("削除中の name も ErrNameTaken のはずが %v でした", err)
	}
	fixture.create(test, other.ID(), "api")

	// 失敗した作成は、Workload も Spec も残さない
	if count := countRows(test, fixture.db, "specs", "workload_id = ?", duplicate.ID().String()); count != 0 {
		test.Error("失敗した作成が Spec を残しています")
	}
}

// TestWorkloadRepository_CreateTenantStates は、Tenant が無いか削除中なら作れないことを確かめる。
func TestWorkloadRepository_CreateTenantStates(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	if _, err := fixture.tenants.Update(test.Context(), tenant.ID(), func(target *model.Tenant) error {
		target.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	workload, spec := fixture.build(test, tenant.ID(), "api", time.Now())
	if err := fixture.repo.Create(test.Context(), workload, spec); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("削除中の Tenant には ErrTenantDeleting のはずが %v でした", err)
	}
	missing, spec := fixture.build(test, "00000000-0000-7000-8000-000000000000", "api", time.Now())
	if err := fixture.repo.Create(test.Context(), missing, spec); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("無い Tenant には ErrTenantNotFound のはずが %v でした", err)
	}
}

// TestWorkloadRepository_QuotaConcurrent は、上限ぎりぎりで同時に作っても、上限を超えないことを確かめる。
// 数えるのと書くのが別のトランザクションだと、全部が通ってしまう。
func TestWorkloadRepository_QuotaConcurrent(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 2)
	const attempts = 6
	results := make([]error, attempts)
	var group sync.WaitGroup
	for index := range attempts {
		workload, spec := fixture.build(test, tenant.ID(), fmt.Sprintf("api-%d", index), time.Now())
		group.Add(1)
		go func() {
			defer group.Done()
			results[index] = fixture.repo.Create(test.Context(), workload, spec)
		}()
	}
	group.Wait()
	succeeded, exceeded := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, model.ErrQuotaExceeded):
			exceeded++
		default:
			test.Errorf("成功か ErrQuotaExceeded のはずが %v でした", err)
		}
	}
	if succeeded != 2 || exceeded != attempts-2 {
		test.Errorf("2 つだけ成功するはずが 成功 %d、超過 %d でした", succeeded, exceeded)
	}
	if stored := countRows(test, fixture.db, "workloads", "tenant_id = ?", tenant.ID().String()); stored != 2 {
		test.Errorf("保存された Workload は 2 つのはずが %d でした", stored)
	}
}

// TestWorkloadRepository_QuotaCountsDeleting は、削除中の Workload も数に入ることと、上限 0 では作れないことを確かめる。
func TestWorkloadRepository_QuotaCountsDeleting(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 1)
	first := fixture.create(test, tenant.ID(), "api")
	if _, err := fixture.repo.Update(test.Context(), first.ID(), func(workload *model.Workload) error {
		workload.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	second, spec := fixture.build(test, tenant.ID(), "web", time.Now())
	if err := fixture.repo.Create(test.Context(), second, spec); !errors.Is(err, model.ErrQuotaExceeded) {
		test.Errorf("削除中も数えるので ErrQuotaExceeded のはずが %v でした", err)
	}
	zero := fixture.createTenant(test, 0)
	third, spec := fixture.build(test, zero.ID(), "api", time.Now())
	if err := fixture.repo.Create(test.Context(), third, spec); !errors.Is(err, model.ErrQuotaExceeded) {
		test.Errorf("上限 0 は ErrQuotaExceeded のはずが %v でした", err)
	}
}

// TestWorkloadRepository_SpecVersionForeignKey は、存在しない版を指す Workload が、コミットで断られることを確かめる。
func TestWorkloadRepository_SpecVersionForeignKey(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload, _ := fixture.build(test, tenant.ID(), "api", time.Now())
	row := newWorkloadRow(workload)
	row.SpecVersion = 2 // specs には v1 しか入れない
	err := fixture.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("途中では断られないはずが %w", err)
		}
		return nil
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "workloads_spec_version_fkey" {
		test.Errorf("外部キー workloads_spec_version_fkey(23503)で、コミットのときに断られるはずが %v でした", err)
	}
	if stored := countRows(test, fixture.db, "workloads", "id = ?", row.ID); stored != 0 {
		test.Error("断られた Workload が残っています")
	}
}

// TestWorkloadRepository_TenantCascade は、Tenant の行を消すと、中の Workload と Spec も消えることを確かめる。
func TestWorkloadRepository_TenantCascade(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	fixture.create(test, tenant.ID(), "api")
	fixture.create(test, tenant.ID(), "web")
	if err := fixture.db.Exec("DELETE FROM tenants WHERE id = ?", tenant.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	for _, table := range []string{"workloads", "specs"} {
		if count := countRows(test, fixture.db, table, ""); count != 0 {
			test.Errorf("%s の行が %d 残っています", table, count)
		}
	}
}

// TestWorkloadRepository_UpdateKeepsWatcherColumns は、runner の更新が、watcher の列を上書きしないことを確かめる。
func TestWorkloadRepository_UpdateKeepsWatcherColumns(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	// watcher が状態を書いたことにする
	if err := fixture.db.Exec(`UPDATE workloads SET status = 'running', reasons = '[{"code":"x","message":"y"}]', observed_spec_version = 1, observed_generation = 1,
		ready_count = 2, exit_code = 3, finished_at = now() WHERE id = ?`, workload.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	updated, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
		return target.Scale(model.Count(0), time.Now())
	})
	if err != nil || *updated.Count() != 0 {
		test.Fatalf("0 台になるはずが %v、%v でした", updated.Count(), err)
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil {
		test.Fatal(err)
	}
	// 台数を変えたので、watcher がまだ見ていない(generation が進んだ)。watcher の列そのものは残る
	if got.Status() != model.WorkloadProgressing || got.Record().Status == nil || *got.Record().Status != "running" || got.Record().Generation != 2 ||
		got.Record().ObservedGeneration == nil || *got.Record().ObservedGeneration != 1 || got.ReadyCount() != 2 || got.ObservedSpecVersion() == nil || *got.ObservedSpecVersion() != 1 ||
		len(got.Record().Reasons) != 1 || got.Record().Reasons[0].Code != "x" || got.ExitCode() == nil || got.FinishedAt() == nil {
		test.Errorf("watcher の列が残るはずが %+v でした", got.Record())
	}
	if !got.Record().UpdatedAt.After(workload.Record().UpdatedAt) {
		test.Error("updated_at が進むはずです")
	}
}

// TestWorkloadRepository_UpdateStates は、削除中の Tenant の中の変更が断られることと、Workload の削除は受け付けることを確かめる。
func TestWorkloadRepository_UpdateStates(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	if _, err := fixture.repo.Update(test.Context(), "00000000-0000-7000-8000-000000000000", func(*model.Workload) error { return nil }); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無ければ ErrWorkloadNotFound のはずが %v でした", err)
	}
	boom := errors.New("変更の失敗")
	if _, err := fixture.repo.Update(test.Context(), workload.ID(), func(*model.Workload) error { return boom }); !errors.Is(err, boom) {
		test.Errorf("変更のエラーがそのまま返るはずが %v でした", err)
	}
	if _, err := fixture.tenants.Update(test.Context(), tenant.ID(), func(target *model.Tenant) error {
		target.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	if _, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
		return target.Scale(model.Count(5), time.Now())
	}); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("削除中の Tenant の中の変更は ErrTenantDeleting のはずが %v でした", err)
	}
	deleted, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
		target.RequestDelete(time.Now())
		return nil
	})
	if err != nil || deleted.Status() != model.WorkloadDeleting {
		test.Errorf("Tenant が削除中でも Workload の削除は受け付けるはずが %v、%v でした", deleted.Status(), err)
	}
	got, _ := fixture.repo.Get(test.Context(), workload.ID())
	if got.Status() != model.WorkloadDeleting || *got.Count() != 2 {
		test.Errorf("失敗した変更は保存されず、削除は保存されるはずが %v、%d でした", got.Status(), *got.Count())
	}
}

// TestWorkloadRepository_List は、Tenant の中の Workload が作った順に並び、cursor で重複も抜けもなく読めることと、
// 別の Tenant のものが入らないこと、Tenant が無ければ ErrTenantNotFound を確かめる。
func TestWorkloadRepository_List(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant, other := fixture.createTenant(test, 10), fixture.createTenant(test, 10)
	fixture.create(test, other.ID(), "other")
	base := time.Now().Add(-time.Hour)
	var created []sharedmodel.WorkloadID
	// 5 件のうち、3 件は作った時刻が同じ(id で順番が決まる)。ID は作った順に大きくなるので、
	// 時刻を逆の順にして、「時刻の順」と「ID の順」がずれる行を混ぜる(どちらか一方だけで並べると、順番が崩れる)
	times := []time.Time{base.Add(2 * time.Second), base.Add(time.Second), base.Add(time.Second), base.Add(time.Second), base}
	ids := make([]sharedmodel.WorkloadID, len(times))
	for index, at := range times {
		workload, spec := fixture.build(test, tenant.ID(), fmt.Sprintf("api-%d", index), at)
		if err := fixture.repo.Create(test.Context(), workload, spec); err != nil {
			test.Fatal(err)
		}
		ids[index] = workload.ID()
	}
	// 期待する順番: 時刻が古い順、同じなら ID の順
	for _, index := range []int{4, 1, 2, 3, 0} {
		created = append(created, ids[index])
	}
	var read []sharedmodel.WorkloadID
	var after *model.WorkloadCursor
	for range 10 {
		page, err := fixture.repo.List(test.Context(), tenant.ID(), after, 2, nil)
		if err != nil {
			test.Fatal(err)
		}
		for _, workload := range page {
			read = append(read, workload.ID())
		}
		if len(page) < 2 {
			break
		}
		cursor := page[len(page)-1].Cursor()
		after = &cursor
	}
	if len(read) != len(created) {
		test.Fatalf("5 件を重複も抜けもなく読むはずが %d 件でした", len(read))
	}
	for index, id := range created {
		if read[index] != id {
			test.Errorf("%d 番目が作った順になるはずが %s でした", index, read[index])
		}
	}
	if _, err := fixture.repo.List(test.Context(), "00000000-0000-7000-8000-000000000000", nil, 10, nil); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("Tenant が無ければ ErrTenantNotFound のはずが %v でした", err)
	}
}

// TestWorkloadRepository_TenantDeletingStatus は、Tenant が削除中なら、中の Workload の状態が deleting になることを確かめる。
func TestWorkloadRepository_TenantDeletingStatus(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	if _, err := fixture.tenants.Update(test.Context(), tenant.ID(), func(target *model.Tenant) error {
		target.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil || got.Status() != model.WorkloadDeleting {
		test.Errorf("Tenant が削除中なら deleting のはずが %v、%v でした", got.Status(), err)
	}
	page, err := fixture.repo.List(test.Context(), tenant.ID(), nil, 10, nil)
	if err != nil || len(page) != 1 || page[0].Status() != model.WorkloadDeleting {
		test.Errorf("一覧でも deleting のはずが %v でした", err)
	}
}

// TestWorkloadRepository_Specs は、Spec の取得と、版の新しい順の一覧と、無い版と無い Workload のエラーを確かめる。
func TestWorkloadRepository_Specs(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	for version := 2; version <= 3; version++ {
		record := model.SpecRecord{WorkloadID: workload.ID(), Version: version, Image: "i", ImageDigest: "d", CPUMillis: 1, MemoryMiB: 1,
			EphemeralStorageMiB: 1, StopGraceSeconds: 1, DeployTimeoutSeconds: 1, CreatedAt: time.Now(), Env: []model.EnvRecord{}, Files: []model.FileRecord{}, Ports: []model.PortRecord{}}
		row, err := newSpecRow(record)
		if err != nil {
			test.Fatal(err)
		}
		if err := fixture.db.Create(&row).Error; err != nil {
			test.Fatal(err)
		}
	}
	first, more, err := fixture.repo.ListSpecs(test.Context(), workload.ID(), nil, 2, 1<<20)
	if err != nil || len(first) != 2 || first[0].Version() != 3 || first[1].Version() != 2 || !more {
		test.Fatalf("新しい順に v3、v2 と続きのはずが %v、%v でした", more, err)
	}
	next, more, err := fixture.repo.ListSpecs(test.Context(), workload.ID(), &model.SpecCursor{Version: 2}, 2, 1<<20)
	if err != nil || len(next) != 1 || next[0].Version() != 1 || more {
		test.Errorf("続きは v1 だけのはずが %v、%v でした", more, err)
	}
	if _, err := fixture.repo.GetSpec(test.Context(), workload.ID(), 9); !errors.Is(err, model.ErrSpecNotFound) {
		test.Errorf("無い版は ErrSpecNotFound のはずが %v でした", err)
	}
	if _, err := fixture.repo.GetSpec(test.Context(), "00000000-0000-7000-8000-000000000000", 1); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無い Workload は ErrWorkloadNotFound のはずが %v でした", err)
	}
	if _, _, err := fixture.repo.ListSpecs(test.Context(), "00000000-0000-7000-8000-000000000000", nil, 2, 1<<20); !errors.Is(err, rule.ErrWorkloadNotFound) {
		test.Errorf("無い Workload は ErrWorkloadNotFound のはずが %v でした", err)
	}
	spec, err := fixture.repo.GetSpec(test.Context(), workload.ID(), 1)
	if err != nil || len(spec.Command()) != 1 || spec.Command()[0] != "nginx" || spec.Args() != nil {
		test.Errorf("command は戻り、省いた args は nil のはずが %v、%v でした", spec.Command(), err)
	}
}
