package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/launchs-org/logger/model"
)

// fakeManager は、PartitionManager の偽物。
type fakeManager struct {
	ensured    [][]model.Day
	listed     []model.Day
	listErr    error
	dropped    []string
	dropResult map[string]bool // 日の名前 -> 捨てられたか(無ければ true)
	dropErr    error
	orphanIDs  []string // OrphanedTenants が返す Tenant
	orphans    []int64  // 呼ばれた順に返す、消した行の数
	orphanCall int
	orphanErr  error
	deletedFor []string      // 消すよう頼まれた Tenant(呼んだ順)
	dbTime     time.Time     // DatabaseTime が返す時刻(ゼロなら testNow)
	dbTimeErr  error         // DatabaseTime が返すエラー
	blockOn    chan struct{} // 閉じるまで DeleteTenantLogs を待たせる(時間の上限のテスト)
}

// TableName は、表の名前を返す。
func (fake *fakeManager) TableName() string { return "logs" }

// EnsurePartitions は、頼まれた日を記録する。
func (fake *fakeManager) EnsurePartitions(_ context.Context, days []model.Day) error {
	fake.ensured = append(fake.ensured, days)
	return nil
}

// ListPartitions は、決めた日を返す。
func (fake *fakeManager) ListPartitions(context.Context) ([]model.Day, error) {
	return fake.listed, fake.listErr
}

// DropPartition は、捨てるよう頼まれた日を記録する。
func (fake *fakeManager) DropPartition(_ context.Context, day model.Day) (bool, error) {
	if fake.dropErr != nil {
		return false, fake.dropErr
	}
	result, set := fake.dropResult[day.PartitionName("logs")]
	if set && !result {
		return false, nil
	}
	fake.dropped = append(fake.dropped, day.PartitionName("logs"))
	return true, nil
}

// OrphanedTenants は、決めた Tenant を返す。
func (fake *fakeManager) OrphanedTenants(context.Context) ([]string, error) {
	return fake.orphanIDs, fake.orphanErr
}

// DeleteTenantLogs は、決めた数を順に返す。時間の上限のテストでは、context が終わるまで待つ。
func (fake *fakeManager) DeleteTenantLogs(ctx context.Context, tenantID string, _ int) (int64, error) {
	fake.deletedFor = append(fake.deletedFor, tenantID)
	if fake.blockOn != nil {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	deleted := int64(0)
	if fake.orphanCall < len(fake.orphans) {
		deleted = fake.orphans[fake.orphanCall]
	}
	fake.orphanCall++
	return deleted, nil
}

// DatabaseTime は、決めた時刻(無ければ testNow)を返す。
func (fake *fakeManager) DatabaseTime(context.Context) (time.Time, error) {
	if fake.dbTime.IsZero() {
		return testNow(), fake.dbTimeErr
	}
	return fake.dbTime, fake.dbTimeErr
}

// TestPartitionStep_Run は、今日から 2 日先までを作るよう頼むことを確かめる。
func TestPartitionStep_Run(test *testing.T) {
	manager := &fakeManager{}
	if err := NewPartitionStep(manager, testNow).Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	if len(manager.ensured) != 1 || len(manager.ensured[0]) != 3 {
		test.Fatalf("3 日分を 1 回で頼むはずが %v でした", manager.ensured)
	}
	want := []string{"logs_20261222", "logs_20261223", "logs_20261224"}
	for index, day := range manager.ensured[0] {
		if day.PartitionName("logs") != want[index] {
			test.Errorf("%d 番目は %s のはずが %s でした", index, want[index], day.PartitionName("logs"))
		}
	}
}

// TestExpireStep_Run は、保存期間を過ぎた日だけを捨て、今日と先の日は捨てないことを確かめる。
func TestExpireStep_Run(test *testing.T) {
	retention, err := model.NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	today := model.NewDay(testNow())
	manager := &fakeManager{listed: []model.Day{today.AddDays(-10), today.AddDays(-8), today.AddDays(-7), today.AddDays(-1), today, today.AddDays(2)}}
	if err := NewExpireStep(manager, retention, testNow).Run(test.Context()); err != nil {
		test.Fatal(err)
	}
	want := []string{"logs_20261212", "logs_20261214"}
	if len(manager.dropped) != len(want) || manager.dropped[0] != want[0] || manager.dropped[1] != want[1] {
		test.Errorf("捨てるのは %v のはずが %v でした", want, manager.dropped)
	}
}

// TestExpireStep_RunSkipsLockedAndFails は、ロックを取れない日を次の回に回し、DB のエラーは返すことを確かめる。
func TestExpireStep_RunSkipsLockedAndFails(test *testing.T) {
	retention, err := model.NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	old := model.NewDay(testNow()).AddDays(-10)
	older := old.AddDays(-1)
	manager := &fakeManager{listed: []model.Day{older, old}, dropResult: map[string]bool{older.PartitionName("logs"): false}}
	if err := NewExpireStep(manager, retention, testNow).Run(test.Context()); err != nil {
		test.Fatalf("ロックを取れなくてもエラーにしないはずが %v でした", err)
	}
	if len(manager.dropped) != 1 || manager.dropped[0] != old.PartitionName("logs") {
		test.Errorf("取れなかった日を飛ばして、次の日を捨てるはずが %v でした", manager.dropped)
	}

	errDatabase := errors.New("DB が落ちています")
	for _, failing := range []*fakeManager{{listErr: errDatabase}, {listed: []model.Day{old}, dropErr: errDatabase}} {
		if err := NewExpireStep(failing, retention, testNow).Run(test.Context()); !errors.Is(err, errDatabase) {
			test.Errorf("DB のエラーが返るはずが %v でした", err)
		}
	}
}

// TestOrphanStep_Run は、Tenant ごとに、上限に満たなくなるまで消し、全部の Tenant を消し終えるまで続けることを確かめる。
func TestOrphanStep_Run(test *testing.T) {
	cases := []struct {
		name       string
		ids        []string
		orphans    []int64
		wantCalls  int
		wantTenant []string
	}{
		{name: "消す Tenant が無ければ、消さない", wantCalls: 0},
		{name: "上限に満たなくなるまで続ける", ids: []string{"a"}, orphans: []int64{orphanBatchSize, orphanBatchSize, 5}, wantCalls: 3, wantTenant: []string{"a", "a", "a"}},
		{name: "残っている間は、次の Tenant に進んで続ける(1 回の呼び出しの回数に上限を設けない)", ids: []string{"a", "b"},
			orphans: append(repeat(orphanBatchSize, 150), 0, 7), wantCalls: 152, wantTenant: nil},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			manager := &fakeManager{orphanIDs: testCase.ids, orphans: testCase.orphans}
			if err := NewOrphanStep(manager, time.Minute).Run(test.Context()); err != nil {
				test.Fatal(err)
			}
			if manager.orphanCall != testCase.wantCalls {
				test.Errorf("%d 回呼ぶはずが %d 回でした", testCase.wantCalls, manager.orphanCall)
			}
			if testCase.wantTenant != nil && !slices.Equal(manager.deletedFor, testCase.wantTenant) {
				test.Errorf("消す Tenant の順は %v のはずが %v でした", testCase.wantTenant, manager.deletedFor)
			}
		})
	}
	errDatabase := errors.New("DB が落ちています")
	if err := NewOrphanStep(&fakeManager{orphanErr: errDatabase}, time.Minute).Run(test.Context()); !errors.Is(err, errDatabase) {
		test.Errorf("DB のエラーが返るはずが %v でした", err)
	}
}

// repeat は、value を count 個並べた列を返す。
func repeat(value int64, count int) []int64 {
	values := make([]int64, count)
	for index := range values {
		values[index] = value
	}
	return values
}

// TestOrphanStep_Budget は、時間の上限になったら、エラーにせず止まり、次の回に回すことを確かめる。
func TestOrphanStep_Budget(test *testing.T) {
	manager := &fakeManager{orphanIDs: []string{"a", "b"}, blockOn: make(chan struct{})}
	if err := NewOrphanStep(manager, 20*time.Millisecond).Run(test.Context()); err != nil {
		test.Fatalf("時間の上限はエラーにしないはずが %v でした", err)
	}
	if len(manager.deletedFor) != 1 {
		test.Errorf("上限で止まり、次の Tenant には進まないはずが %v でした", manager.deletedFor)
	}
}

// TestExpireStep_ClockSkew は、DB の時計と 5 分より違うときは、古くても捨てずに終わり、近ければ捨てることを確かめる。
func TestExpireStep_ClockSkew(test *testing.T) {
	retention, err := model.NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	old := model.NewDay(testNow()).AddDays(-10)
	for _, testCase := range []struct {
		name string
		skew time.Duration
		want int
	}{
		{name: "4 分違いなら捨てる", skew: 4 * time.Minute, want: 1},
		{name: "6 分進んでいたら捨てない", skew: 6 * time.Minute, want: 0},
		{name: "6 分遅れていても捨てない", skew: -6 * time.Minute, want: 0},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			manager := &fakeManager{listed: []model.Day{old}, dbTime: testNow().Add(testCase.skew)}
			if err := NewExpireStep(manager, retention, testNow).Run(test.Context()); err != nil {
				test.Fatal(err)
			}
			if len(manager.dropped) != testCase.want {
				test.Errorf("%d 個捨てるはずが %v でした", testCase.want, manager.dropped)
			}
		})
	}
	failing := &fakeManager{listed: []model.Day{old}, dbTimeErr: errors.New("DB が落ちています")}
	if err := NewExpireStep(failing, retention, testNow).Run(test.Context()); err == nil || len(failing.dropped) != 0 {
		test.Errorf("時計を読めなければ、捨てずにエラーのはずが %v、%v でした", err, failing.dropped)
	}
}

// TestSteps_Names は、仕事の名前が、トレースとログで区別できる決まった名前であることを確かめる。
func TestSteps_Names(test *testing.T) {
	if NewPartitionStep(nil, nil).Name() != "partitions" || NewExpireStep(nil, model.Retention{}, nil).Name() != "expire" || NewOrphanStep(nil, 0).Name() != "orphans" {
		test.Error("仕事の名前が違います")
	}
}
