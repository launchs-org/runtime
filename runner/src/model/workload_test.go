package model

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// testNow は、テストで使う決まった時刻を返す。
func testNow() time.Time { return time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC) }

// newTestRequest は、確かめ終えた作成の要求を作る。
func newTestRequest(test *testing.T, name string, count int, ports []PortInput) WorkloadRequest {
	test.Helper()
	spec := validSpecInput()
	spec.Ports = ports
	request, err := NewWorkloadRequest(WorkloadInput{Name: name, Type: "long_running", Count: &count, Spec: spec}, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	return request
}

// TestWorkloadRequest_New は、name、type、count の決まりと、複数の誤りを一度に返すことを確かめる。
func TestWorkloadRequest_New(test *testing.T) {
	cases := []struct {
		name  string
		input WorkloadInput
		want  string // 断る項目。空なら通る
	}{
		{"count 0 は通る", WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(0), Spec: validSpecInput()}, ""},
		{"count が上限ちょうどなら通る", WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(100), Spec: validSpecInput()}, ""},
		{"count が省略なら断る", WorkloadInput{Name: "api", Type: "long_running", Spec: validSpecInput()}, "count"},
		{"count が負なら断る", WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(-1), Spec: validSpecInput()}, "count"},
		{"count が上限 + 1 なら断る", WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(101), Spec: validSpecInput()}, "count"},
		{"type が job ならまだ使えない", WorkloadInput{Name: "api", Type: "job", Spec: validSpecInput()}, "type"},
		{"retries は long_running では断る", WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(1), Spec: SpecInput{Image: "nginx:1", Retries: intPtr(1)}}, "spec.retries"},
		{"type が知らない値なら断る", WorkloadInput{Name: "api", Type: "cron", Count: intPtr(1), Spec: validSpecInput()}, "type"},
		{"type が空なら断る", WorkloadInput{Name: "api", Count: intPtr(1), Spec: validSpecInput()}, "type"},
		{"name が不正なら断る", WorkloadInput{Name: "Api", Type: "long_running", Count: intPtr(1), Spec: validSpecInput()}, "name"},
		{"Spec の誤りは spec の下の場所で返す", WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(1)}, "spec.image"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewWorkloadRequest(testCase.input, testLimits())
			if testCase.want == "" && err != nil {
				test.Errorf("通るはずが %v でした", err)
			}
			if testCase.want != "" && !hasField(problemFields(err), testCase.want) {
				test.Errorf("%s が断られるはずが %v でした", testCase.want, err)
			}
		})
	}

	// job の Workload に retries を付けても、long_running の項目だという指摘は出さない(type の指摘だけで十分)
	jobInput := SpecInput{Image: "nginx:1", Retries: intPtr(1), TimeoutSeconds: intPtr(10)}
	_, err := NewWorkloadRequest(WorkloadInput{Name: "api", Type: "job", Spec: jobInput}, testLimits())
	if fields := problemFields(err); !hasField(fields, "type") || hasField(fields, "spec.retries") || hasField(fields, "spec.timeout_seconds") {
		test.Errorf("job なら type だけが断られるはずが %v でした", fields)
	}

	_, err = NewWorkloadRequest(WorkloadInput{Name: "BAD", Type: "x"}, testLimits())
	fields := problemFields(err)
	for _, want := range []string{"name", "type", "spec.image"} {
		if !hasField(fields, want) {
			test.Errorf("複数の誤りに %s が含まれるはずが %v でした", want, fields)
		}
	}
}

// TestCount_New は、台数の境界を確かめる。
func TestCount_New(test *testing.T) {
	cases := []struct {
		name  string
		raw   *int
		valid bool
	}{
		{"0 は通る", intPtr(0), true},
		{"上限ちょうどは通る", intPtr(100), true},
		{"上限 + 1 は断る", intPtr(101), false},
		{"負は断る", intPtr(-1), false},
		{"省略は断る", nil, false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewCount(testCase.raw, testLimits())
			if (err == nil) != testCase.valid {
				test.Errorf("通るかが %v のはずが %v でした", testCase.valid, err)
			}
		})
	}
}

// TestWorkload_Status は、状態の導出(dev-docs/database.md の「状態と削除の列の分け方」)を確かめる。
func TestWorkload_Status(test *testing.T) {
	deleted := testNow()
	running, degraded := "running", "degraded"
	zero, two := 0, 2
	one, other := int64(1), int64(2)
	cases := []struct {
		name   string
		record WorkloadRecord
		want   WorkloadStatus
	}{
		{"削除の受け付けがあれば、status に関係なく deleting", WorkloadRecord{DeleteRequestedAt: &deleted, Status: &running, Count: &two}, WorkloadDeleting},
		{"Tenant が削除中なら deleting", WorkloadRecord{TenantDeleting: true, Status: &running, Count: &two}, WorkloadDeleting},
		{"status が NULL で count が 0 で generation が 1 なら stopped", WorkloadRecord{Count: &zero, Generation: 1}, WorkloadStopped},
		{"count 2 で作って、見られる前に 0 にしたら progressing(Pod がまだ動いている)", WorkloadRecord{Count: &zero, Generation: 2}, WorkloadProgressing},
		{"status が NULL で count が 1 以上なら progressing", WorkloadRecord{Count: &two}, WorkloadProgressing},
		{"watcher が書いた running をそのまま返す", WorkloadRecord{Status: &running, Count: &two, Generation: 1, ObservedGeneration: &one}, WorkloadRunning},
		{"watcher が書いた degraded をそのまま返す", WorkloadRecord{Status: &degraded, Count: &two, Generation: 1, ObservedGeneration: &one}, WorkloadDegraded},
		{"count が 0 でも watcher の status を優先する", WorkloadRecord{Status: &running, Count: &zero, Generation: 1, ObservedGeneration: &one}, WorkloadRunning},
		{"変えた後を watcher がまだ見ていなければ、古い running でも progressing", WorkloadRecord{Status: &running, Count: &two, Generation: 2, ObservedGeneration: &one}, WorkloadProgressing},
		{"変えた後を見ていなければ、古い degraded でも progressing", WorkloadRecord{Status: &degraded, Count: &two, Generation: 2, ObservedGeneration: &one}, WorkloadProgressing},
		{"変えた後を見ていなければ、count が 0 でも progressing(watcher が見て stopped にするまで)", WorkloadRecord{Status: &running, Count: &zero, Generation: 2, ObservedGeneration: &one}, WorkloadProgressing},
		{"observed_generation が generation より大きくても、違うので progressing", WorkloadRecord{Status: &running, Count: &two, Generation: 1, ObservedGeneration: &other}, WorkloadProgressing},
		{"status があるのに observed_generation が NULL なら progressing", WorkloadRecord{Status: &running, Count: &two, Generation: 1}, WorkloadProgressing},
		{"削除の受け付けは、generation の差より先に deleting", WorkloadRecord{DeleteRequestedAt: &deleted, Status: &running, Count: &two, Generation: 2, ObservedGeneration: &one}, WorkloadDeleting},
		{"status が NULL で generation が進んでいれば、count が 0 でも progressing", WorkloadRecord{Count: &zero, Generation: 3}, WorkloadProgressing},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if got := RestoreWorkload(testCase.record).Status(); got != testCase.want {
				test.Errorf("%s のはずが %s でした", testCase.want, got)
			}
		})
	}
}

// TestWorkload_Reasons は、変えた後を watcher がまだ見ていない間は、古い理由を返さないことを確かめる。
func TestWorkload_Reasons(test *testing.T) {
	degraded := "degraded"
	one := int64(1)
	reasons := []Reason{{Code: "OOMKilled", Message: "メモリ不足"}}
	seen := RestoreWorkload(WorkloadRecord{Status: &degraded, Reasons: reasons, Generation: 1, ObservedGeneration: &one})
	if len(seen.Reasons()) != 1 || seen.Reasons()[0].Code != "OOMKilled" {
		test.Errorf("見た後は理由を返すはずが %+v でした", seen.Reasons())
	}
	stale := RestoreWorkload(WorkloadRecord{Status: &degraded, Reasons: reasons, Generation: 2, ObservedGeneration: &one})
	if stale.Reasons() == nil || len(stale.Reasons()) != 0 {
		test.Errorf("変えた後を見ていなければ空の配列(nil ではない)のはずが %#v でした", stale.Reasons())
	}
}

// TestWorkload_InternalAddress は、ポートがあるときだけ、クラスタ内のアドレスが組み立てられることを確かめる。
func TestWorkload_InternalAddress(test *testing.T) {
	tenantID := sharedmodel.TenantID("0190a1b2-0000-7000-8000-000000000001")
	withPort := RestoreWorkload(WorkloadRecord{Name: "api", TenantID: tenantID, HasPorts: true})
	address := withPort.InternalAddress()
	if address == nil || *address != "api.t-0190a1b2-0000-7000-8000-000000000001.svc.cluster.local" {
		test.Errorf("アドレスが違います: %v", address)
	}
	if RestoreWorkload(WorkloadRecord{Name: "api", TenantID: tenantID}).InternalAddress() != nil {
		test.Error("ポートが無ければ nil のはずです")
	}
}

// checkNewWorkloadWatcherColumns は、作った直後の Workload が、watcher の列を持たず、最初の状態であることを確かめる。
func checkNewWorkloadWatcherColumns(test *testing.T, workload Workload) {
	test.Helper()
	record := workload.Record()
	if record.Status != nil || record.ObservedSpecVersion != nil || record.ReadyCount != nil || record.ExitCode != nil || record.FinishedAt != nil {
		test.Errorf("watcher の列は NULL のはずです: %+v", record)
	}
	if workload.InternalAddress() == nil || workload.Status() != WorkloadProgressing {
		test.Error("ポートがあり、最初は progressing のはずです")
	}
	if workload.ReadyCount() != 0 || len(workload.Reasons()) != 0 {
		test.Error("まだ見ていないので ready_count は 0、reasons は空のはずです")
	}
}

// TestWorkload_New は、作った Workload が、watcher の列を持たず、版 1 から始まることを確かめる。
func TestWorkload_New(test *testing.T) {
	request := newTestRequest(test, "api", 2, []PortInput{{Name: "web", Port: 80, Protocol: "http"}})
	now := time.Date(2026, 12, 22, 9, 0, 0, 123456789, time.UTC)
	workload := NewWorkload("id-1", "tenant-1", request, now)
	record := workload.Record()
	if record.Generation != 1 || record.ObservedGeneration != nil {
		test.Errorf("generation は 1 から、observed_generation は NULL のはずが %+v でした", record)
	}
	if record.SpecVersion != 1 || *record.Count != 2 || *record.RestartGeneration != 0 || record.Type != sharedmodel.WorkloadTypeLongRunning {
		test.Errorf("初期値が違います: %+v", record)
	}
	checkNewWorkloadWatcherColumns(test, workload)
	if record.CreatedAt.Nanosecond() != 123456000 {
		test.Errorf("時刻は DB の精度(マイクロ秒)にそろうはずが %v でした", record.CreatedAt)
	}
}

// TestWorkload_Scale は、台数の変更と、削除中の拒否と、generation の増え方を確かめる。
func TestWorkload_Scale(test *testing.T) {
	deleted := testNow()
	two := 2
	cases := []struct {
		name           string
		record         WorkloadRecord
		count          int
		want           error
		wantCount      int
		wantGeneration int64
		wantUpdatedAt  time.Time
	}{
		{"台数が変われば generation が 1 増え、updated_at が変わる", WorkloadRecord{Count: &two, Generation: 4, UpdatedAt: testNow()}, 5, nil, 5, 5, testNow().Add(time.Hour)},
		{"0 に変えても 1 増える", WorkloadRecord{Count: &two, Generation: 1, UpdatedAt: testNow()}, 0, nil, 0, 2, testNow().Add(time.Hour)},
		{"同じ台数なら generation も updated_at も変えない", WorkloadRecord{Count: &two, Generation: 4, UpdatedAt: testNow()}, 2, nil, 2, 4, testNow()},
		{"削除中の Workload は ErrWorkloadDeleting", WorkloadRecord{Count: &two, Generation: 4, DeleteRequestedAt: &deleted, UpdatedAt: testNow()}, 5, ErrWorkloadDeleting, 2, 4, testNow()},
		{"削除中の Tenant の中は ErrTenantDeleting", WorkloadRecord{Count: &two, Generation: 4, TenantDeleting: true, UpdatedAt: testNow()}, 5, ErrTenantDeleting, 2, 4, testNow()},
		{"削除中なら、同じ台数でも断る", WorkloadRecord{Count: &two, Generation: 4, DeleteRequestedAt: &deleted, UpdatedAt: testNow()}, 2, ErrWorkloadDeleting, 2, 4, testNow()},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			workload := RestoreWorkload(testCase.record)
			err := workload.Scale(Count(testCase.count), testNow().Add(time.Hour))
			if !errors.Is(err, testCase.want) {
				test.Fatalf("%v のはずが %v でした", testCase.want, err)
			}
			record := workload.Record()
			if *record.Count != testCase.wantCount || record.Generation != testCase.wantGeneration || !record.UpdatedAt.Equal(testCase.wantUpdatedAt) {
				test.Errorf("台数 %d、generation %d、updated_at %v のはずが %d、%d、%v でした",
					testCase.wantCount, testCase.wantGeneration, testCase.wantUpdatedAt, *record.Count, record.Generation, record.UpdatedAt)
			}
		})
	}
}

// TestWorkload_ScaleThenStatus は、台数を変えた直後に、古い running が返らないことを確かめる(変更から状態までの一続き)。
func TestWorkload_ScaleThenStatus(test *testing.T) {
	running := "running"
	one, two := int64(1), 2
	workload := RestoreWorkload(WorkloadRecord{Status: &running, Count: &two, Generation: 1, ObservedGeneration: &one})
	if workload.Status() != WorkloadRunning {
		test.Fatalf("変える前は running のはずが %s でした", workload.Status())
	}
	if err := workload.Scale(Count(3), testNow()); err != nil {
		test.Fatal(err)
	}
	if workload.Status() != WorkloadProgressing {
		test.Errorf("変えた直後は progressing のはずが %s でした", workload.Status())
	}
	if err := workload.Scale(Count(3), testNow()); err != nil || workload.Record().Generation != 2 {
		test.Errorf("同じ台数の2回目は何も変えないはずが %v、generation %d でした", err, workload.Record().Generation)
	}
}

// TestWorkload_RequestDelete は、削除の受け付けが、2回目でも最初の時刻のままであることを確かめる。
func TestWorkload_RequestDelete(test *testing.T) {
	workload := RestoreWorkload(WorkloadRecord{})
	workload.RequestDelete(testNow())
	workload.RequestDelete(testNow().Add(time.Hour))
	record := workload.Record()
	if record.DeleteRequestedAt == nil || !record.DeleteRequestedAt.Equal(testNow()) {
		test.Errorf("最初の時刻のままのはずが %v でした", record.DeleteRequestedAt)
	}
	if workload.Status() != WorkloadDeleting {
		test.Error("deleting になるはずです")
	}
}

// TestWorkloadCursor_Encode は、cursor の往復と、壊れた cursor を断ることを確かめる。
func TestWorkloadCursor_Encode(test *testing.T) {
	cursor := WorkloadCursor{CreatedAt: time.UnixMicro(1_700_000_000_123_456).UTC(), ID: "0190a1b2-0000-7000-8000-000000000003"}
	decoded, err := DecodeWorkloadCursor(cursor.Encode())
	if err != nil || decoded != cursor {
		test.Errorf("往復で戻るはずが %+v、%v でした", decoded, err)
	}
	futureMicros := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	lastMicros := time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC).UnixMicro()
	id := "0190a1b2-0000-7000-8000-000000000003"
	rangeCases := []struct {
		name   string
		micros int64
		valid  bool
	}{
		{"0 は通る", 0, true},
		{"西暦 9999 年の終わりは通る", lastMicros, true},
		{"負の時刻は断る", -1, false},
		{"西暦 10000 年は断る", futureMicros, false},
		{"int64 の最大は断る", math.MaxInt64, false},
		{"int64 の最小は断る", math.MinInt64, false},
	}
	for _, testCase := range rangeCases {
		raw := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d,%s", testCase.micros, id)))
		if _, err := DecodeWorkloadCursor(raw); (err == nil) != testCase.valid {
			test.Errorf("%s: 通るかが %v のはずが %v でした", testCase.name, testCase.valid, err)
		}
	}
	for _, broken := range []string{"", "***", "bm90LWEtY3Vyc29y", "MSxub3QtdXVpZA"} {
		if _, err := DecodeWorkloadCursor(broken); !errors.Is(err, ErrInvalidCursor) {
			test.Errorf("%q は ErrInvalidCursor のはずが %v でした", broken, err)
		}
	}
	specCursor, err := DecodeSpecCursor(SpecCursor{Version: 7}.Encode())
	if err != nil || specCursor.Version != 7 {
		test.Errorf("版の cursor が戻りません: %+v、%v", specCursor, err)
	}
	for _, version := range []string{"2147483647", "2147483648", "99999999999999999999", "-5"} {
		raw := base64.RawURLEncoding.EncodeToString([]byte("v" + version))
		_, err := DecodeSpecCursor(raw)
		if wantValid := version == "2147483647"; (err == nil) != wantValid {
			test.Errorf("版 %s の cursor が通るかが %v のはずが %v でした", version, wantValid, err)
		}
	}
	for _, broken := range []string{"", "***", "eDE", "djA", "dmFi"} {
		if _, err := DecodeSpecCursor(broken); !errors.Is(err, ErrInvalidCursor) {
			test.Errorf("%q は ErrInvalidCursor のはずが %v でした", broken, err)
		}
	}
}

// TestWorkloadID_Parse は、UUID の形でない ID が「無い」扱いになることを確かめる。
func TestWorkloadID_Parse(test *testing.T) {
	if _, err := ParseWorkloadID("abc"); !errors.Is(err, ErrWorkloadNotFound) {
		test.Errorf("ErrWorkloadNotFound のはずが %v でした", err)
	}
	id, err := NewWorkloadID()
	if err != nil {
		test.Fatal(err)
	}
	if _, err := ParseWorkloadID(id.String()); err != nil || len(id) != 36 || !strings.Contains(id.String(), "-7") {
		test.Errorf("発行した ID は UUID v7 のはずが %s、%v でした", id, err)
	}
}

// TestTenant_AdmitWorkload は、Workload の数の上限と、削除中の Tenant への拒否を確かめる。
func TestTenant_AdmitWorkload(test *testing.T) {
	deleted := testNow()
	cases := []struct {
		name     string
		record   TenantRecord
		existing int
		want     error
	}{
		{"上限の手前なら作れる", TenantRecord{Quota: sharedmodel.Quota{Workloads: 3}}, 2, nil},
		{"上限ちょうどなら断る", TenantRecord{Quota: sharedmodel.Quota{Workloads: 3}}, 3, ErrQuotaExceeded},
		{"上限が 0 ならどれも断る", TenantRecord{Quota: sharedmodel.Quota{Workloads: 0}}, 0, ErrQuotaExceeded},
		{"削除中の Tenant には作れない", TenantRecord{Quota: sharedmodel.Quota{Workloads: 3}, DeleteRequestedAt: &deleted}, 0, ErrTenantDeleting},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if err := RestoreTenant(testCase.record).AdmitWorkload(testCase.existing); !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
		})
	}
}
