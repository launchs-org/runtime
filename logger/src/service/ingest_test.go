package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/logger/model"
)

func testNow() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }

const (
	testTenant   = "0192f3a0-0000-7000-8000-000000000001"
	testWorkload = "0192f3a0-0000-7000-8000-000000000002"
)

// fakeWriter は、受け取った行と、作るよう頼まれた日を記録する、LogWriter の偽物。
type fakeWriter struct {
	inserts       [][]model.Entry
	insertErrs    []error // 呼ばれた順に返すエラー(尽きたら nil)
	ensured       [][]model.Day
	ensureErr     error
	insertAttempt int
}

// Insert は、受け取った行を記録し、決めたエラーを順に返す。
func (fake *fakeWriter) Insert(_ context.Context, entries []model.Entry) error {
	fake.inserts = append(fake.inserts, entries)
	var err error
	if fake.insertAttempt < len(fake.insertErrs) {
		err = fake.insertErrs[fake.insertAttempt]
	}
	fake.insertAttempt++
	return err
}

// EnsurePartitions は、頼まれた日を記録する。
func (fake *fakeWriter) EnsurePartitions(_ context.Context, days []model.Day) error {
	fake.ensured = append(fake.ensured, days)
	return fake.ensureErr
}

// fakeObserver は、数えた値を記録する、IngestObserver の偽物。
type fakeObserver struct {
	received  int
	dropped   map[string]int
	truncated int
	failures  int
	written   int
	lag       time.Duration
}

// Received は、受け取った件数を足す。
func (fake *fakeObserver) Received(count int) { fake.received += count }

// Dropped は、捨てた件数を理由ごとに足す。
func (fake *fakeObserver) Dropped(reason string, count int) {
	if fake.dropped == nil {
		fake.dropped = map[string]int{}
	}
	fake.dropped[reason] += count
}

// Truncated は、切った件数を足す。
func (fake *fakeObserver) Truncated(count int) { fake.truncated += count }

// WriteFailed は、失敗の回数を足す。
func (fake *fakeObserver) WriteFailed() { fake.failures++ }

// Written は、書けた回数と遅れを記録する。
func (fake *fakeObserver) Written(_, lag time.Duration) {
	fake.written++
	fake.lag = lag
}

// newTestService は、行の上限 10 バイト、保存期間 7 日のサービスを作る。
func newTestService(test *testing.T, writer *fakeWriter, observer *fakeObserver) *IngestService {
	test.Helper()
	retention, err := model.NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	policy, err := model.NewEntryPolicy(10, retention)
	if err != nil {
		test.Fatal(err)
	}
	return NewIngestService(writer, policy, retention, testNow, observer)
}

// rawAt は、時刻と本文を指定した、検証を通る1件を返す。
func rawAt(moment, message string) model.RawEntry {
	return model.RawEntry{
		Time: moment, Stream: "stderr", Message: message, Instance: "pod-1",
		ManagedBy: "runner", TenantID: testTenant, WorkloadID: testWorkload, SpecVersion: "2",
	}
}

// TestIngestService_Ingest は、検証を通った行だけが1回で書かれ、捨てた理由と切った数が数えられることを確かめる。
func TestIngestService_Ingest(test *testing.T) {
	writer, observer := &fakeWriter{}, &fakeObserver{}
	svc := newTestService(test, writer, observer)
	invalid := rawAt("2026-12-22T11:00:00Z", "x")
	invalid.ManagedBy = "someone-else"
	raws := []model.RawEntry{
		rawAt("2026-12-22T11:00:00Z", "ok"),
		invalid,
		rawAt("2026-12-01T11:00:00Z", "old"),
		rawAt("2026-12-22T11:00:01Z", "0123456789ABC"),
	}

	result, err := svc.Ingest(test.Context(), raws, 2)
	if err != nil {
		test.Fatal(err)
	}
	if result.Accepted != 2 || result.Dropped != 4-2+2 {
		test.Errorf("結果が違います: %+v", result)
	}
	if len(writer.inserts) != 1 || len(writer.inserts[0]) != 2 {
		test.Fatalf("検証を通った 2 行を 1 回で書くはずが %v でした", writer.inserts)
	}
	if writer.inserts[0][1].Message != "0123456789…(切り詰めました)" {
		test.Errorf("長い行が切られていません: %q", writer.inserts[0][1].Message)
	}
	if observer.received != 6 || observer.truncated != 1 || observer.dropped["invalid_labels"] != 1 || observer.dropped["too_old"] != 1 || observer.dropped["malformed"] != 2 {
		test.Errorf("数えた値が違います: %+v", observer)
	}
	if observer.written != 1 || observer.lag != time.Hour {
		test.Errorf("書けた回数と遅れが違います: %+v", observer)
	}
}

// TestIngestService_IngestAllDropped は、書ける行が1つも無ければ、DB に触れずに成功することを確かめる。
func TestIngestService_IngestAllDropped(test *testing.T) {
	writer, observer := &fakeWriter{}, &fakeObserver{}
	invalid := rawAt("2026-12-22T11:00:00Z", "x")
	invalid.TenantID = "bad"
	result, err := newTestService(test, writer, observer).Ingest(test.Context(), []model.RawEntry{invalid}, 0)
	if err != nil || result.Accepted != 0 || result.Dropped != 1 {
		test.Fatalf("結果が違います: %+v %v", result, err)
	}
	if len(writer.inserts) != 0 {
		test.Error("書く行が無いのに DB に書こうとしました")
	}
}

// TestIngestService_IngestCreatesMissingPartition は、パーティションが無ければ、保存期間の中の日だけを作って書き直すことを確かめる。
func TestIngestService_IngestCreatesMissingPartition(test *testing.T) {
	writer := &fakeWriter{insertErrs: []error{model.ErrPartitionMissing}}
	observer := &fakeObserver{}
	raws := []model.RawEntry{
		rawAt("2026-12-22T01:00:00Z", "a"), rawAt("2026-12-22T02:00:00Z", "b"), rawAt("2026-12-21T02:00:00Z", "c"),
		// 受け取った時刻より 1 日以内の先(明日)も作ってよい
		rawAt("2026-12-23T11:00:00Z", "d"),
	}
	if _, err := newTestService(test, writer, observer).Ingest(test.Context(), raws, 0); err != nil {
		test.Fatal(err)
	}
	if len(writer.ensured) != 1 {
		test.Fatalf("パーティションを 1 回作るはずが %d 回でした", len(writer.ensured))
	}
	var names []string
	for _, day := range writer.ensured[0] {
		names = append(names, day.Name())
	}
	want := []string{"logs_20261222", "logs_20261221", "logs_20261223"}
	if len(names) != len(want) {
		test.Fatalf("作る日は %v のはずが %v でした", want, names)
	}
	for index := range want {
		if names[index] != want[index] {
			test.Fatalf("作る日は %v のはずが %v でした", want, names)
		}
	}
	if len(writer.inserts) != 2 || observer.written != 1 || observer.failures != 0 {
		test.Errorf("作った後に書き直して成功するはずです: inserts=%d %+v", len(writer.inserts), observer)
	}
}

// TestIngestService_IngestFailures は、書けないときにエラーを返し、失敗を数えることを確かめる(Fluent Bit が送り直す)。
func TestIngestService_IngestFailures(test *testing.T) {
	errDatabase := errors.New("DB が落ちています")
	cases := []struct {
		name   string
		writer *fakeWriter
	}{
		{name: "書き込みに失敗する", writer: &fakeWriter{insertErrs: []error{errDatabase}}},
		{name: "パーティションを作れない", writer: &fakeWriter{insertErrs: []error{model.ErrPartitionMissing}, ensureErr: errDatabase}},
		{name: "作った後の書き直しに失敗する", writer: &fakeWriter{insertErrs: []error{model.ErrPartitionMissing, errDatabase}}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			observer := &fakeObserver{}
			_, err := newTestService(test, testCase.writer, observer).Ingest(test.Context(), []model.RawEntry{rawAt("2026-12-22T11:00:00Z", "a")}, 0)
			if !errors.Is(err, errDatabase) {
				test.Fatalf("エラーが返るはずが %v でした", err)
			}
			if observer.failures != 1 || observer.written != 0 {
				test.Errorf("失敗が数えられていません: %+v", observer)
			}
		})
	}
}

// TestIngestService_MissingDays は、作る日が、保存期間の中の日だけで、重複が無いことを確かめる。
// 期間を過ぎた日を作ると、捨てたはずのパーティションが戻ってしまうため(検証は通った行でも、書くまでの間に期間が過ぎる場合に備える)。
func TestIngestService_MissingDays(test *testing.T) {
	svc := newTestService(test, &fakeWriter{}, &fakeObserver{})
	at := func(day string) model.Entry {
		moment, err := time.Parse(time.RFC3339, day)
		if err != nil {
			test.Fatal(err)
		}
		return model.Entry{Time: moment}
	}
	days := svc.missingDays([]model.Entry{
		at("2026-12-22T01:00:00Z"), at("2026-12-22T23:00:00Z"), at("2026-12-10T12:00:00Z"), at("2026-12-25T00:00:00Z"),
	}, testNow())
	if len(days) != 1 || days[0].Name() != "logs_20261222" {
		test.Errorf("今日だけを 1 回作るはずが %v でした", days)
	}
}
