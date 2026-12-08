package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/runner/model"
)

// fakeStore はテスト用のメモリ上の保存先。コミットされたかを記録する。
type fakeStore struct {
	committed bool // 登録が確定したか
}

// CreateInTransaction は apply が成功した場合だけ確定したことにする。
func (store *fakeStore) CreateInTransaction(_ context.Context, _ *model.Deployment, apply func() error) error {
	if err := apply(); err != nil {
		return err
	}
	store.committed = true
	return nil
}

// fakeCluster は指定したエラーを返すテスト用のクラスタ。
type fakeCluster struct{ err error }

// CreateDeployment は何も作らず、設定されたエラーを返す。
func (cluster fakeCluster) CreateDeployment(context.Context, *model.Deployment) error {
	return cluster.err
}

// TestCreate は Create の正常系と異常系を確認する。
func TestCreate(test *testing.T) {
	valid := model.CreateDeploymentRequest{Name: "web", Image: "nginx:1.27", Replicas: 2}
	clusterErr := errors.New("cluster error")

	// テストケースの一覧
	testCases := []struct {
		name          string                        // ケース名
		req           model.CreateDeploymentRequest // 入力
		clusterErr    error                         // クラスタに返させるエラー
		wantErr       error                         // 期待するエラー
		wantCommitted bool                          // 登録が確定するか
	}{
		{name: "成功", req: valid, wantCommitted: true},
		{name: "入力が不正なら何もしない", req: model.CreateDeploymentRequest{Name: "web", Image: "nginx"}, wantErr: model.ErrInvalidInput},
		{name: "クラスタ失敗時は登録しない", req: valid, clusterErr: clusterErr, wantErr: clusterErr},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			// ケースごとに新しい偽物を用意する
			store := &fakeStore{}
			svc := NewDeploymentService(store, fakeCluster{err: testCase.clusterErr}, "default", 10)

			_, err := svc.Create(context.Background(), testCase.req)

			if !errors.Is(err, testCase.wantErr) {
				subTest.Fatalf("err = %v, want %v", err, testCase.wantErr)
			}
			if store.committed != testCase.wantCommitted {
				subTest.Fatalf("committed = %v", store.committed)
			}
		})
	}
}
