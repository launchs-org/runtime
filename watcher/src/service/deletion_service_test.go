package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// fakeStore は削除中のデプロイを 1 件持つテスト用の保存先。
type fakeStore struct {
	removed bool // 行が消されたか
}

// FindDeleting は削除中のデプロイを 1 件返す。
func (store *fakeStore) FindDeleting(context.Context) ([]model.Deployment, error) {
	return []model.Deployment{{Name: "web", Status: model.StatusDeleting}}, nil
}

// Remove は消されたことを記録する。
func (store *fakeStore) Remove(context.Context, uuid.UUID) error {
	store.removed = true
	return nil
}

// fakeCluster は指定した結果を返すテスト用のクラスタ。
type fakeCluster struct {
	exists bool  // まだ残っているか
	err    error // 確認時のエラー
}

// Exists は設定された結果を返す。
func (cluster fakeCluster) Exists(context.Context, model.Deployment) (bool, error) {
	return cluster.exists, cluster.err
}

// TestCompleteDeletions は消え終わった場合だけ行を消すことを確認する。
func TestCompleteDeletions(test *testing.T) {
	clusterErr := errors.New("cluster error")

	// テストケースの一覧
	testCases := []struct {
		name        string      // ケース名
		cluster     fakeCluster // クラスタの状態
		wantRemoved bool        // 行が消されるか
	}{
		{name: "消え終わった", wantRemoved: true},
		{name: "まだ残っている", cluster: fakeCluster{exists: true}},
		{name: "確認できない場合は消さない", cluster: fakeCluster{err: clusterErr}},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			store := &fakeStore{}
			svc := NewDeletionService(store, testCase.cluster)

			err := svc.CompleteDeletions(context.Background())

			if !errors.Is(err, testCase.cluster.err) || store.removed != testCase.wantRemoved {
				subTest.Fatalf("err = %v, removed = %v", err, store.removed)
			}
		})
	}
}
