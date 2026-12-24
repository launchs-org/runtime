package service

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/launchs-org/reconciler/workload/model"
)

// fakeVersions は、VersionCleanupStore と VersionCleanupCluster の偽物。呼ばれた順番を記録する。
type fakeVersions struct {
	versions []model.OldVersion
	keys     []model.OldVersion
	pages    int   // 2 以上なら、同じ版の一覧を、この数のページに見せる
	listed   []int // 読んだページ(続きの位置の版)
	reused   int   // この版は、一覧の後に今の版へ戻った
	calls    []string
	failOn   string // この呼び出しを失敗させる
}

// call は記録し、failOn なら失敗する。
func (fake *fakeVersions) call(name string) error {
	fake.calls = append(fake.calls, name)
	if name == fake.failOn {
		return errors.New(name + " の失敗")
	}
	return nil
}

func (fake *fakeVersions) ListOldVersions(_ context.Context, _ int, after model.CleanupCursor) (model.CleanupPage, error) {
	fake.listed = append(fake.listed, after.Version)
	page := model.CleanupPage{Items: fake.versions}
	if after.Version+1 < fake.pages {
		page.Next.Version = after.Version + 1
	}
	return page, nil
}

func (fake *fakeVersions) Prunable(_ context.Context, old model.OldVersion, _ int) (bool, error) {
	return old.Version != fake.reused, nil
}

func (fake *fakeVersions) ListRevokedKeys(context.Context, model.CleanupCursor) (model.CleanupPage, error) {
	return model.CleanupPage{Items: fake.keys}, nil
}

func (fake *fakeVersions) DeleteOldVersion(_ context.Context, old model.OldVersion) error {
	return fake.call("config " + old.KeyID + strconv.Itoa(old.Version))
}

func (fake *fakeVersions) DeleteRevokedKey(_ context.Context, keyID string) error {
	return fake.call("key row " + keyID)
}

// fakeVersionStore は、同じ名前で引数の違う DeleteOldVersion を、DB の側として持つ。
type fakeVersionStore struct{ *fakeVersions }

func (fake fakeVersionStore) DeleteOldVersion(_ context.Context, old model.OldVersion, keep int) (bool, error) {
	return true, fake.call("row " + strconv.Itoa(old.Version) + " keep " + strconv.Itoa(keep))
}

// newVersionCleanup は、10 版を残す VersionCleanup を作る。
func newVersionCleanup(fake *fakeVersions) *VersionCleanup {
	return NewVersionCleanup(fakeVersionStore{fake}, fake, 10)
}

// TestVersionCleanup_OldVersions は、Kubernetes のものを先に消し、消せなければ行を残すことを確かめる。
func TestVersionCleanup_OldVersions(test *testing.T) {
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
			fake := &fakeVersions{failOn: testCase.failOn, versions: []model.OldVersion{{Version: 2}, {Version: 3}}, keys: []model.OldVersion{{Version: 1, KeyID: "k"}}}
			err := newVersionCleanup(fake).Clean(test.Context())
			if got := fake.calls; (err != nil) != (testCase.failOn != "") || !slices.Equal(got, testCase.want) {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, got, err)
			}
		})
	}
}

// TestVersionCleanup_Pages は、失敗するものがあっても後ろのページへ進み、1回に見る数を超えた分は、次の回に続きから見ることを確かめる。
func TestVersionCleanup_Pages(test *testing.T) {
	fake := &fakeVersions{pages: cleanupPages + 2, versions: []model.OldVersion{{Version: 2}}, failOn: "config 2"}
	step := newVersionCleanup(fake)
	for _, want := range [][]int{{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, {10, 11}, {0, 1, 2, 3, 4, 5, 6, 7, 8, 9}} {
		fake.listed = nil
		if err := step.Clean(test.Context()); err == nil || !slices.Equal(fake.listed, want) {
			test.Errorf("%v を見て、失敗を返すはずが %v、%v でした", want, fake.listed, err)
		}
	}
}

// TestVersionCleanup_Reused は、一覧の後に今の版へ戻った版の ConfigMap を消さないことを確かめる。
func TestVersionCleanup_Reused(test *testing.T) {
	fake := &fakeVersions{reused: 2, versions: []model.OldVersion{{Version: 2}, {Version: 3}}}
	err := newVersionCleanup(fake).Clean(test.Context())
	if want := []string{"config 3", "row 3 keep 10"}; err != nil || !slices.Equal(fake.calls, want) {
		test.Errorf("%v のはずが %v、%v でした", want, fake.calls, err)
	}
}
