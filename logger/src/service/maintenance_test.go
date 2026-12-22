package service

import (
	"context"
	"errors"
	"testing"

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
	orphans    []int64 // 呼ばれた順に返す、消した行の数
	orphanCall int
	orphanErr  error
}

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
	result, set := fake.dropResult[day.Name()]
	if set && !result {
		return false, nil
	}
	fake.dropped = append(fake.dropped, day.Name())
	return true, nil
}

// DeleteOrphanedTenantLogs は、決めた数を順に返す。
func (fake *fakeManager) DeleteOrphanedTenantLogs(context.Context, int) (int64, error) {
	if fake.orphanErr != nil {
		return 0, fake.orphanErr
	}
	deleted := int64(0)
	if fake.orphanCall < len(fake.orphans) {
		deleted = fake.orphans[fake.orphanCall]
	}
	fake.orphanCall++
	return deleted, nil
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
		if day.Name() != want[index] {
			test.Errorf("%d 番目は %s のはずが %s でした", index, want[index], day.Name())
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
	manager := &fakeManager{listed: []model.Day{older, old}, dropResult: map[string]bool{older.Name(): false}}
	if err := NewExpireStep(manager, retention, testNow).Run(test.Context()); err != nil {
		test.Fatalf("ロックを取れなくてもエラーにしないはずが %v でした", err)
	}
	if len(manager.dropped) != 1 || manager.dropped[0] != old.Name() {
		test.Errorf("取れなかった日を飛ばして、次の日を捨てるはずが %v でした", manager.dropped)
	}

	errDatabase := errors.New("DB が落ちています")
	for _, failing := range []*fakeManager{{listErr: errDatabase}, {listed: []model.Day{old}, dropErr: errDatabase}} {
		if err := NewExpireStep(failing, retention, testNow).Run(test.Context()); !errors.Is(err, errDatabase) {
			test.Errorf("DB のエラーが返るはずが %v でした", err)
		}
	}
}

// TestOrphanStep_Run は、消した行が 1 回の上限に満たなくなるまで繰り返し、上限の回数で止まることを確かめる。
func TestOrphanStep_Run(test *testing.T) {
	cases := []struct {
		name      string
		orphans   []int64
		wantCalls int
	}{
		{name: "無ければ 1 回で終わる", orphans: []int64{0}, wantCalls: 1},
		{name: "上限に満たなくなるまで続ける", orphans: []int64{orphanBatchSize, orphanBatchSize, 5}, wantCalls: 3},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			manager := &fakeManager{orphans: testCase.orphans}
			if err := NewOrphanStep(manager).Run(test.Context()); err != nil {
				test.Fatal(err)
			}
			if manager.orphanCall != testCase.wantCalls {
				test.Errorf("%d 回呼ぶはずが %d 回でした", testCase.wantCalls, manager.orphanCall)
			}
		})
	}

	all := make([]int64, orphanMaxBatches+10)
	for index := range all {
		all[index] = orphanBatchSize
	}
	manager := &fakeManager{orphans: all}
	if err := NewOrphanStep(manager).Run(test.Context()); err != nil || manager.orphanCall != orphanMaxBatches {
		test.Errorf("1 回の仕事は %d 回までで止まるはずが %d 回でした(%v)", orphanMaxBatches, manager.orphanCall, err)
	}
	errDatabase := errors.New("DB が落ちています")
	if err := NewOrphanStep(&fakeManager{orphanErr: errDatabase}).Run(test.Context()); !errors.Is(err, errDatabase) {
		test.Errorf("DB のエラーが返るはずが %v でした", err)
	}
}

// TestSteps_Names は、仕事の名前が、トレースとログで区別できる決まった名前であることを確かめる。
func TestSteps_Names(test *testing.T) {
	if NewPartitionStep(nil, nil).Name() != "partitions" || NewExpireStep(nil, model.Retention{}, nil).Name() != "expire" || NewOrphanStep(nil).Name() != "orphans" {
		test.Error("仕事の名前が違います")
	}
}
