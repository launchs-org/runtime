//go:build dbtest

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/launchs-org/runner/workload/model"
	"github.com/launchs-org/shared/secret"
)

// sqlRecorder は、GORM が実行した SQL を記録する logger。実際に発行された SQL を調べるために使う。
type sqlRecorder struct {
	mutex      sync.Mutex
	statements []string
}

// LogMode は logger の interface を満たすためのもので、何もしない。
func (recorder *sqlRecorder) LogMode(gormlogger.LogLevel) gormlogger.Interface { return recorder }

// Info は logger の interface を満たすためのもので、何もしない。
func (recorder *sqlRecorder) Info(context.Context, string, ...any) {}

// Warn は logger の interface を満たすためのもので、何もしない。
func (recorder *sqlRecorder) Warn(context.Context, string, ...any) {}

// Error は logger の interface を満たすためのもので、何もしない。
func (recorder *sqlRecorder) Error(context.Context, string, ...any) {}

// Trace は、実行した SQL を記録する。
func (recorder *sqlRecorder) Trace(_ context.Context, _ time.Time, build func() (string, int64), _ error) {
	statement, _ := build()
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.statements = append(recorder.statements, statement)
}

// writes は、記録した SQL のうち、書き込み(INSERT と UPDATE)だけを返す。
func (recorder *sqlRecorder) writes() []string {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	var writes []string
	for _, statement := range recorder.statements {
		upper := strings.ToUpper(strings.TrimSpace(statement))
		if strings.HasPrefix(upper, "INSERT") || strings.HasPrefix(upper, "UPDATE") {
			writes = append(writes, statement)
		}
	}
	return writes
}

// TestWorkloadRepository_NoWatcherWrites は、実際の Create と Update が発行した SQL が、watcher の列を書かないことを確かめる。
// SQL の部品を組み立てて調べるのではなく、本物の repository を動かして、発行された SQL を見る。
func TestWorkloadRepository_NoWatcherWrites(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	recorder := &sqlRecorder{}
	repo := NewWorkloadRepository(fixture.db.Session(&gorm.Session{Logger: recorder}))

	workload, spec := fixture.build(test, tenant.ID(), "api", time.Now())
	if err := repo.Create(test.Context(), workload, spec); err != nil {
		test.Fatal(err)
	}
	if _, err := repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error { return target.Scale(model.Count(7), time.Now()) }); err != nil {
		test.Fatal(err)
	}
	// デプロイと巻き戻し(別の列を書き換える更新)も、watcher の列を書かない
	if _, err := repo.Deploy(test.Context(), workload.ID(), nil, fixture.deployPlan(test, "v2", nil)); err != nil {
		test.Fatal(err)
	}
	if _, err := repo.Rollback(test.Context(), workload.ID(), 1, func(target *model.Workload, spec *model.SpecRecord) error {
		return target.Rollback(1, spec, time.Now())
	}); err != nil {
		test.Fatal(err)
	}
	if _, err := repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error {
		target.RequestDelete(time.Now())
		return nil
	}); err != nil {
		test.Fatal(err)
	}
	writes := recorder.writes()
	// workloads の INSERT、specs の INSERT、workloads の UPDATE を 2 回、デプロイ(specs の INSERT と workloads の UPDATE)、巻き戻し(UPDATE)
	if len(writes) < 7 {
		test.Fatalf("書き込みの SQL が 7 つ以上あるはずが %d 個でした: %v", len(writes), writes)
	}
	updates := 0
	for _, statement := range writes {
		if strings.Contains(statement, "UPDATE") && strings.Contains(statement, "spec_version") {
			updates++
		}
	}
	if updates < 2 {
		test.Errorf("デプロイと巻き戻しの UPDATE(spec_version を書く)が 2 つ以上あるはずが %d 個でした", updates)
	}
	for _, statement := range writes {
		if !strings.Contains(statement, "workloads") {
			continue
		}
		for _, column := range []string{"status", "reasons", "observed_spec_version", "observed_generation", "ready_count", "unready_since", "exit_code", "finished_at"} {
			if strings.Contains(statement, column) {
				test.Errorf("runner の SQL が watcher の列 %s を書いています: %s", column, statement)
			}
		}
	}
}

// TestWorkloadRepository_Generation は、generation が 1 から始まり、台数の変更で進み、同じ台数では進まず、
// watcher の observed_generation を上書きしないことと、状態の導出が DB を通しても同じになることを確かめる。
func TestWorkloadRepository_Generation(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	workload := fixture.create(test, tenant.ID(), "api")
	got, err := fixture.repo.Get(test.Context(), workload.ID())
	if err != nil || got.Record().Generation != 1 || got.Record().ObservedGeneration != nil {
		test.Fatalf("generation 1、observed_generation NULL のはずが %+v、%v でした", got.Record(), err)
	}
	// watcher が、generation 1 を見て running と書いた
	if err := fixture.db.Exec("UPDATE workloads SET status = 'running', observed_generation = 1 WHERE id = ?", workload.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	if got, _ = fixture.repo.Get(test.Context(), workload.ID()); got.Status() != model.WorkloadRunning {
		test.Fatalf("見た後は running のはずが %s でした", got.Status())
	}
	scaled, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error { return target.Scale(model.Count(3), time.Now()) })
	if err != nil || scaled.Record().Generation != 2 || scaled.Status() != model.WorkloadProgressing {
		test.Fatalf("台数を変えると generation 2 で progressing のはずが %+v、%v でした", scaled.Record(), err)
	}
	if got, _ = fixture.repo.Get(test.Context(), workload.ID()); got.Status() != model.WorkloadProgressing || got.Record().ObservedGeneration == nil || *got.Record().ObservedGeneration != 1 {
		test.Errorf("読み直しても progressing で、observed_generation は 1 のまま(runner は書かない)のはずが %+v でした", got.Record())
	}
	updatedAt := got.Record().UpdatedAt
	same, err := fixture.repo.Update(test.Context(), workload.ID(), func(target *model.Workload) error { return target.Scale(model.Count(3), time.Now().Add(time.Hour)) })
	if err != nil || same.Record().Generation != 2 || !same.Record().UpdatedAt.Equal(updatedAt) {
		test.Errorf("同じ台数では generation も updated_at も変わらないはずが %+v、%v でした", same.Record(), err)
	}
	// watcher が generation 2 を見て、running と書いた
	if err := fixture.db.Exec("UPDATE workloads SET status = 'running', observed_generation = 2 WHERE id = ?", workload.ID().String()).Error; err != nil {
		test.Fatal(err)
	}
	if got, _ = fixture.repo.Get(test.Context(), workload.ID()); got.Status() != model.WorkloadRunning {
		test.Errorf("generation がそろえば running のはずが %s でした", got.Status())
	}
}

// TestWorkloadRepository_DuplicateID は、ID の重複(主キーの違反)が、name の重複(ErrNameTaken)と区別されることを確かめる。
func TestWorkloadRepository_DuplicateID(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	first := fixture.create(test, tenant.ID(), "api")
	other, spec := fixture.build(test, tenant.ID(), "web", time.Now())
	record := other.Record()
	record.ID = first.ID() // 別の name で、同じ ID
	spec.WorkloadID = first.ID()
	err := fixture.repo.Create(test.Context(), model.RestoreWorkload(record), spec)
	if err == nil || errors.Is(err, model.ErrNameTaken) {
		test.Errorf("ID の重複は ErrNameTaken ではない別のエラーのはずが %v でした", err)
	}
}

// TestWorkloadRepository_SpecRoundTrip は、Spec のすべての項目を、他と区別できる値で保存し、読み戻せることを確かめる。
// 秘密の値は、保存された暗号文を、置き場所つきで復号して、元の値に戻ることまで確かめる。
func TestWorkloadRepository_SpecRoundTrip(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	cpu, memory, disk, grace, timeout := 777, 333, 4444, 17, 123
	count := 4
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: "full", Type: "long_running", Count: &count, Spec: model.SpecInput{
		Image: "ghcr.io/org/app:9", Command: []string{"/bin/app", "serve"}, Args: []string{"--port", "8080"},
		Env:              []model.EnvInput{{Name: "A", Value: plain("alpha")}, {Name: "B", Value: plain("bravo-secret"), Secret: true}, {Name: "C", Value: plain("")}},
		Files:            []model.FileInput{{Path: "/etc/one", Content: plain("one")}, {Path: "/etc/two", Content: plain("two-secret"), Secret: true}},
		Ports:            []model.PortInput{{Name: "web", Port: 8080, Protocol: "http"}, {Name: "dns", Port: 5353, Protocol: "udp"}},
		Resources:        model.ResourcesInput{CPUMillis: &cpu, MemoryMiB: &memory, EphemeralStorageMiB: &disk},
		StopGraceSeconds: &grace, DeployTimeoutSeconds: &timeout,
		ImagePullAuth: &model.ImagePullAuthInput{Username: "puller", Password: plain("pull-secret")},
		HealthCheck: &model.HealthCheckInput{
			Readiness: &model.ProbeInput{Type: "http", Port: "web", Path: "/ready", InitialDelaySeconds: &grace, PeriodSeconds: &cpu, TimeoutSeconds: &grace, FailureThreshold: &count},
			Liveness:  &model.ProbeInput{Type: "command", Command: []string{"/bin/app", "ping"}},
		},
	}}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	id, err := model.NewWorkloadID()
	if err != nil {
		test.Fatal(err)
	}
	now := time.Now()
	published := request.Spec().Publish(1, rule.ImageDigest("ghcr.io/org/app@sha256:feed"), now)
	spec, err := published.Record(id, fixture.cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	if err := fixture.repo.Create(test.Context(), model.NewWorkload(id, tenant.ID(), request, now), spec); err != nil {
		test.Fatal(err)
	}
	got, err := fixture.repo.GetSpec(test.Context(), id, 1)
	if err != nil {
		test.Fatal(err)
	}
	checkRoundTripPlain(test, got)
	checkRoundTripSecrets(test, fixture, id.String())

	// DB から読んだ行を、秘密の値まで復号して、送った中身と「同じ中身」と判断できる(同じ Spec の送り直しで、新しい版を作らない)
	record, err := readSpecRecord(fixture.db, id, 1)
	if err != nil || record == nil {
		test.Fatalf("行を読めるはずが %v でした", err)
	}
	restored, err := model.RestoreSpecWithSecrets(*record, fixture.cipher.Open)
	if err != nil || !restored.SameContent(published) {
		test.Errorf("DB を通しても、同じ中身と判断できるはずが %v でした", err)
	}
	if !model.RestoreSpec(*record).SameNonSecret(published) {
		test.Error("DB を通しても、秘密を除いた比較で同じになるはずです")
	}
}

// checkRoundTripPlain は、読み戻した Spec の、秘密でない項目が、保存した値と同じことを確かめる。
func checkRoundTripPlain(test *testing.T, got model.Spec) {
	test.Helper()
	if got.Image() != "ghcr.io/org/app:9" || got.ImageDigest() != "ghcr.io/org/app@sha256:feed" || got.Version() != 1 {
		test.Errorf("イメージと版が戻るはずが %s、%s、%d でした", got.Image(), got.ImageDigest(), got.Version())
	}
	if strings.Join(got.Command(), " ") != "/bin/app serve" || strings.Join(got.Args(), " ") != "--port 8080" {
		test.Errorf("command と args が戻るはずが %v、%v でした", got.Command(), got.Args())
	}
	resources := got.Resources()
	if resources.CPUMillis != 777 || resources.MemoryMiB != 333 || resources.EphemeralStorageMiB != 4444 || got.StopGraceSeconds() != 17 || got.DeployTimeoutSeconds() != 123 {
		test.Errorf("資源と秒数が戻るはずが %+v、%d、%d でした", resources, got.StopGraceSeconds(), got.DeployTimeoutSeconds())
	}
	if len(got.Ports()) != 2 || got.Ports()[0].Number() != 8080 || got.Ports()[1].Protocol() != model.ProtocolUDP || got.Ports()[1].Name() != "dns" {
		test.Errorf("ポートが戻るはずが %+v でした", got.Ports())
	}
	readiness, liveness := got.HealthCheck().Readiness(), got.HealthCheck().Liveness()
	if readiness == nil || readiness.Type() != "http" || readiness.Port() != "web" || readiness.Path() != "/ready" || readiness.InitialDelaySeconds() != 17 ||
		readiness.PeriodSeconds() != 777 || readiness.TimeoutSeconds() != 17 || readiness.FailureThreshold() != 4 {
		test.Errorf("readiness が戻るはずが %+v でした", readiness)
	}
	if liveness == nil || liveness.Type() != "command" || strings.Join(liveness.Command(), " ") != "/bin/app ping" || liveness.PeriodSeconds() != 10 {
		test.Errorf("liveness が戻るはずが %+v でした", liveness)
	}
	if len(got.Env()) != 3 || got.Env()[0].Name() != "A" || got.Env()[2].Name() != "C" || len(got.Files()) != 2 || got.Files()[0].Path() != "/etc/one" {
		test.Errorf("env と files が順番どおりに戻るはずが %+v、%+v でした", got.Env(), got.Files())
	}
	if value, ok := got.Env()[2].PlainValue(); !ok || value != "" {
		test.Errorf("空の値は空のまま戻るはずが %q、%v でした", value, ok)
	}
	if content, ok := got.Files()[0].PlainContent(); !ok || content != "one" || !got.Env()[1].IsSecret() || !got.Files()[1].IsSecret() {
		test.Error("秘密でない file の中身が戻り、秘密の項目は印が戻るはずです")
	}
}

// checkRoundTripSecrets は、DB に保存された秘密の暗号文を、置き場所つきで復号すると元の値に戻り、別の置き場所では戻らないことを確かめる。
func checkRoundTripSecrets(test *testing.T, fixture *workloadFixture, workloadID string) {
	test.Helper()
	var row struct {
		Env   []byte
		Files []byte
	}
	if err := fixture.db.Raw("SELECT env, files FROM specs WHERE workload_id = ? AND version = 1", workloadID).Scan(&row).Error; err != nil {
		test.Fatal(err)
	}
	var envs []model.EnvRecord
	var files []model.FileRecord
	if err := json.Unmarshal(row.Env, &envs); err != nil {
		test.Fatal(err)
	}
	if err := json.Unmarshal(row.Files, &files); err != nil {
		test.Fatal(err)
	}
	envSlot := secret.Slot{WorkloadID: workloadID, Version: 1, Kind: secret.SlotEnv, Name: "B"}
	opened, err := fixture.cipher.Open(secret.Sealed{Ciphertext: envs[1].Ciphertext, KeyID: envs[1].KeyID}, envSlot)
	if err != nil || opened.Reveal() != "bravo-secret" {
		test.Errorf("env の暗号文が元の値に戻るはずが %v でした", err)
	}
	fileSlot := secret.Slot{WorkloadID: workloadID, Version: 1, Kind: secret.SlotFile, Name: "/etc/two"}
	opened, err = fixture.cipher.Open(secret.Sealed{Ciphertext: files[1].Ciphertext, KeyID: files[1].KeyID}, fileSlot)
	if err != nil || opened.Reveal() != "two-secret" {
		test.Errorf("file の暗号文が元の値に戻るはずが %v でした", err)
	}
	if _, err := fixture.cipher.Open(secret.Sealed{Ciphertext: envs[1].Ciphertext, KeyID: envs[1].KeyID}, secret.Slot{WorkloadID: workloadID, Version: 1, Kind: secret.SlotEnv, Name: "A"}); err == nil {
		test.Error("別の名前の置き場所では復号できないはずです")
	}
}

// TestWorkloadRepository_InternalAddress は、ポートがある Workload にだけ、クラスタ内のアドレスが付くことを確かめる。
func TestWorkloadRepository_InternalAddress(test *testing.T) {
	fixture := newWorkloadFixture(test)
	tenant := fixture.createTenant(test, 10)
	withPorts := fixture.create(test, tenant.ID(), "web")

	count := 1
	request, err := model.NewWorkloadRequest(model.WorkloadInput{Name: "worker", Type: "long_running", Count: &count, Spec: model.SpecInput{Image: "busybox:1"}}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	id, _ := model.NewWorkloadID()
	spec, err := request.Spec().Publish(1, rule.ImageDigest("docker.io/library/busybox@sha256:bbb"), time.Now()).Record(id, fixture.cipher.Seal)
	if err != nil {
		test.Fatal(err)
	}
	if err := fixture.repo.Create(test.Context(), model.NewWorkload(id, tenant.ID(), request, time.Now()), spec); err != nil {
		test.Fatal(err)
	}
	web, err := fixture.repo.Get(test.Context(), withPorts.ID())
	if err != nil || web.InternalAddress(rule.ClusterDomain{}) == nil || *web.InternalAddress(rule.ClusterDomain{}) != "web."+tenant.ID().Namespace()+".svc." {
		test.Errorf("ポートがあればアドレスが付くはずが %v、%v でした", web.InternalAddress(rule.ClusterDomain{}), err)
	}
	worker, err := fixture.repo.Get(test.Context(), id)
	if err != nil || worker.InternalAddress(rule.ClusterDomain{}) != nil {
		test.Errorf("ポートが無ければ nil のはずが %v、%v でした", worker.InternalAddress(rule.ClusterDomain{}), err)
	}
	page, err := fixture.repo.List(test.Context(), tenant.ID(), nil, 10, nil)
	if err != nil || len(page) != 2 {
		test.Fatalf("2件のはずが %d、%v でした", len(page), err)
	}
	for _, item := range page {
		if (item.Name() == "web") != (item.InternalAddress(rule.ClusterDomain{}) != nil) {
			test.Errorf("一覧でも、%s のアドレスの有無が詳細と同じはずです", item.Name())
		}
	}
}
