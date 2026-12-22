package service

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/launchs-org/reconciler/model"
)

// fakeCleanup は、CleanupStore と CleanupCluster の偽物。呼ばれた順番を記録する。
type fakeCleanup struct {
	objects  []model.ManagedObject
	existing model.ExistingIDs
	versions []model.OldVersion
	keys     []model.OldVersion
	pages    int   // 2 以上なら、同じ版の一覧を、この数のページに見せる
	listed   []int // 読んだページ(続きの位置の版)
	reused   int   // この版は、一覧の後に今の版へ戻った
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

func (fake *fakeCleanup) ListOldVersions(_ context.Context, _ int, after model.CleanupCursor) (model.CleanupPage, error) {
	fake.listed = append(fake.listed, after.Version)
	page := model.CleanupPage{Items: fake.versions}
	if after.Version+1 < fake.pages {
		page.Next.Version = after.Version + 1
	}
	return page, nil
}

func (fake *fakeCleanup) Prunable(_ context.Context, old model.OldVersion, _ int) (bool, error) {
	return old.Version != fake.reused, nil
}

func (fake *fakeCleanup) ListRevokedKeys(context.Context, model.CleanupCursor) (model.CleanupPage, error) {
	return model.CleanupPage{Items: fake.keys}, nil
}

func (fake *fakeCleanup) DeleteOldVersion(_ context.Context, old model.OldVersion) error {
	return fake.call("config " + old.KeyID + strconv.Itoa(old.Version))
}

func (fake *fakeCleanup) DeleteRevokedKey(_ context.Context, keyID string) error {
	return fake.call("key row " + keyID)
}

// fakeCleanupStore は、同じ名前で引数の違う DeleteOldVersion を、DB の側として持つ。
type fakeCleanupStore struct{ *fakeCleanup }

func (fake fakeCleanupStore) DeleteOldVersion(_ context.Context, old model.OldVersion, keep int) (bool, error) {
	return true, fake.call("row " + strconv.Itoa(old.Version) + " keep " + strconv.Itoa(keep))
}

// newCleanupStep は、時計が動かない CleanupStep を作る。
func newCleanupStep(fake *fakeCleanup, now func() time.Time) *CleanupStep {
	return NewCleanupStep(fakeCleanupStore{fake}, fake, CleanupSettings{Interval: time.Minute, Keep: 10}, now)
}

// TestCleanupStep_Orphans は、クラスタを先に読むこと、行の無いものだけを消すこと、ID の無いものと読めないときは消さないことを確かめる。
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
		{name: "行の無いものだけを消す", want: []string{"list cluster", "list db", "delete gone", "delete next"}},
		{name: "1つの失敗で止まらない", failOn: "delete gone", want: []string{"list cluster", "list db", "delete gone", "delete next"}},
		{name: "クラスタを読めなければ消さない", failOn: "list cluster", want: []string{"list cluster"}},
		{name: "DB を読めなければ消さない", failOn: "list db", want: []string{"list cluster", "list db"}},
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

// TestCleanupStep_OldVersions は、Kubernetes のものを先に消し、消せなければ行を残すことを確かめる。
func TestCleanupStep_OldVersions(test *testing.T) {
	for _, testCase := range []struct {
		name, failOn string
		want         []string
	}{
		{"鍵、版の順に、Secret を消してから行を消す", "", []string{"config k1", "key row k", "config 2", "row 2 keep 10", "config 3", "row 3 keep 10"}},
		{"消せなければ行を残し、次へ進む", "config 2", []string{"config k1", "key row k", "config 2", "config 3", "row 3 keep 10"}},
		{"鍵の Secret を消せなければ、鍵の行を残す", "config k1", []string{"config k1", "config 2", "row 2 keep 10", "config 3", "row 3 keep 10"}},
		{"行を消せなくても次へ進む", "row 2 keep 10", []string{"config k1", "key row k", "config 2", "row 2 keep 10", "config 3", "row 3 keep 10"}},
	} {
		test.Run(testCase.name, func(test *testing.T) {
			fake := &fakeCleanup{failOn: testCase.failOn, versions: []model.OldVersion{{Version: 2}, {Version: 3}}, keys: []model.OldVersion{{Version: 1, KeyID: "k"}}}
			err := newCleanupStep(fake, func() time.Time { return time.Unix(0, 0) }).Run(test.Context())
			if got := fake.calls[2:]; (err != nil) != (testCase.failOn != "") || !slices.Equal(got, testCase.want) {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, got, err)
			}
		})
	}
}

// TestCleanupStep_Pages は、失敗するものがあっても後ろのページへ進み、1回に見る数を超えた分は、次の回に続きから見ることを確かめる。
func TestCleanupStep_Pages(test *testing.T) {
	now := time.Unix(0, 0)
	fake := &fakeCleanup{pages: cleanupPages + 2, versions: []model.OldVersion{{Version: 2}}, failOn: "config 2"}
	step := newCleanupStep(fake, func() time.Time { return now })
	for _, want := range [][]int{{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, {10, 11}, {0, 1, 2, 3, 4, 5, 6, 7, 8, 9}} {
		fake.listed = nil
		if err := step.Run(test.Context()); err == nil || !slices.Equal(fake.listed, want) {
			test.Errorf("%v を見て、失敗を返すはずが %v、%v でした", want, fake.listed, err)
		}
		now = now.Add(time.Minute)
	}
}

// TestCleanupStep_Reused は、一覧の後に今の版へ戻った版の ConfigMap を消さないことを確かめる。
func TestCleanupStep_Reused(test *testing.T) {
	fake := &fakeCleanup{reused: 2, versions: []model.OldVersion{{Version: 2}, {Version: 3}}}
	err := newCleanupStep(fake, func() time.Time { return time.Unix(0, 0) }).Run(test.Context())
	if want := []string{"config 3", "row 3 keep 10"}; err != nil || !slices.Equal(fake.calls[2:], want) {
		test.Errorf("%v のはずが %v、%v でした", want, fake.calls[2:], err)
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
		if want := []int{2, 2, 4}[index]; len(fake.calls) != want {
			test.Errorf("%d 回目までに %d 回読むはずが %v でした", index+1, want, fake.calls)
		}
	}
	if step.Name() != "cleanup" {
		test.Errorf("名前が違います: %s", step.Name())
	}
}
