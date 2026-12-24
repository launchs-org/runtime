package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/launchs-org/reconciler/cleanup/model"
)

// fakeCleanup は、CleanupStore、CleanupCluster、VersionCleaner の偽物。呼ばれた順番を記録する。
type fakeCleanup struct {
	objects  []model.ManagedObject
	existing model.ExistingIDs
	calls    []string
	failOn   string // この呼び出しを失敗させる
}

// call は記録し、failOn なら失敗する。
func (fake *fakeCleanup) call(name string) error {
	fake.calls = append(fake.calls, name)
	if name == fake.failOn {
		return errors.New(name + " の失敗")
	}
	return nil
}

func (fake *fakeCleanup) ListManaged(context.Context) ([]model.ManagedObject, error) {
	return fake.objects, fake.call("list cluster")
}

func (fake *fakeCleanup) ExistingIDs(context.Context) (model.ExistingIDs, error) {
	return fake.existing, fake.call("list db")
}

func (fake *fakeCleanup) DeleteManaged(_ context.Context, object model.ManagedObject) error {
	return fake.call("delete " + object.Name)
}

// Clean は記録する。
func (fake *fakeCleanup) Clean(context.Context) error {
	return fake.call("versions")
}

// newCleanupStep は、時計を渡して CleanupStep を作る。
func newCleanupStep(fake *fakeCleanup, now func() time.Time) *CleanupStep {
	return NewCleanupStep(fake, fake, fake, time.Minute, now)
}

// TestCleanupStep_Orphans は、クラスタを先に読むこと、行の無いものだけを消すこと、ID の無いものと読めないときは消さないこと、どの失敗でも古い版の片付けに進むことを確かめる。
func TestCleanupStep_Orphans(test *testing.T) {
	const alive, gone = "0190a1b2-0000-7000-8000-0000000000a1", "0190a1b2-0000-7000-8000-0000000000a2"
	objects := []model.ManagedObject{
		{Kind: model.ManagedLongRunning, Name: "alive", OwnerID: alive}, {Kind: model.ManagedVolume, Name: "gone", OwnerID: gone},
		{Kind: model.ManagedTenant, Name: "handmade"}, {Kind: model.ManagedRoute, Name: "next", OwnerID: gone},
	}
	cases := []struct {
		name, failOn string
		want         []string
	}{
		{name: "行の無いものだけを消す", want: []string{"list cluster", "list db", "delete gone", "delete next", "versions"}},
		{name: "1つの失敗で止まらない", failOn: "delete gone", want: []string{"list cluster", "list db", "delete gone", "delete next", "versions"}},
		{name: "クラスタを読めなければ消さない", failOn: "list cluster", want: []string{"list cluster", "versions"}},
		{name: "DB を読めなければ消さない", failOn: "list db", want: []string{"list cluster", "list db", "versions"}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeCleanup{objects: objects, existing: model.ExistingIDs{Workloads: map[string]bool{alive: true}}, failOn: testCase.failOn}
			err := newCleanupStep(fake, func() time.Time { return time.Unix(0, 0) }).Run(test.Context())
			if (err != nil) != (testCase.failOn != "") || !slices.Equal(fake.calls, testCase.want) {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, fake.calls, err)
			}
		})
	}
}

// TestCleanupStep_Interval は、間隔が過ぎるまで何もしないことを確かめる。
func TestCleanupStep_Interval(test *testing.T) {
	now := time.Unix(0, 0)
	fake := &fakeCleanup{}
	step := newCleanupStep(fake, func() time.Time { return now })
	for index, advance := range []time.Duration{0, 59 * time.Second, time.Second} {
		now = now.Add(advance)
		if err := step.Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if want := []int{3, 3, 6}[index]; len(fake.calls) != want {
			test.Errorf("%d 回目までに %d 回呼ぶはずが %v でした", index+1, want, fake.calls)
		}
	}
	if step.Name() != "cleanup" {
		test.Errorf("名前が違います: %s", step.Name())
	}
}
