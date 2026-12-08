package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/launchs-org/runner/model"
)

// fakeStore はテスト用のメモリ上の保存先。コミットされたかを記録する。
type fakeStore struct {
	committed bool             // 登録や変更が確定したか
	existing  model.Deployment // 保存済みの Deployment
}

// UpdateInTransaction は change と apply が成功した場合だけ確定したことにする。
func (store *fakeStore) UpdateInTransaction(
	_ context.Context,
	_ uuid.UUID,
	_ string,
	change func(*model.Deployment) error,
	apply func(*model.Deployment) error,
) (model.Deployment, error) {
	// 取り消しを再現するために、コピーを変更する
	deployment := store.existing
	if err := change(&deployment); err != nil {
		return model.Deployment{}, err
	}
	if err := apply(&deployment); err != nil {
		return model.Deployment{}, err
	}
	store.existing = deployment
	store.committed = true
	return deployment, nil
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

// UpdateDeployment は何も変更せず、設定されたエラーを返す。
func (cluster fakeCluster) UpdateDeployment(context.Context, *model.Deployment) error {
	return cluster.err
}

// DeleteDeployment は何も削除せず、設定されたエラーを返す。
func (cluster fakeCluster) DeleteDeployment(context.Context, *model.Deployment) error {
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

// TestServiceScale は Scale の正常系と異常系を確認する。
func TestServiceScale(test *testing.T) {
	clusterErr := errors.New("cluster error")

	// テストケースの一覧
	testCases := []struct {
		name         string // ケース名
		replicas     *int32 // 指定するレプリカ数(nil は未指定)
		clusterErr   error  // クラスタに返させるエラー
		wantErr      error  // 期待するエラー
		wantReplicas int32  // 保存されているレプリカ数
	}{
		{name: "成功", replicas: new(int32(4)), wantReplicas: 4},
		{name: "0で停止", replicas: new(int32(0)), wantReplicas: 0},
		{name: "未指定は変えない", wantErr: model.ErrInvalidInput, wantReplicas: 2},
		{name: "入力が不正なら変えない", replicas: new(int32(11)), wantErr: model.ErrInvalidInput, wantReplicas: 2},
		{name: "クラスタ失敗時は変えない", replicas: new(int32(4)), clusterErr: clusterErr, wantErr: clusterErr, wantReplicas: 2},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			store := &fakeStore{existing: model.Deployment{Replicas: 2}}
			svc := NewDeploymentService(store, fakeCluster{err: testCase.clusterErr}, "default", 10)

			_, err := svc.Scale(context.Background(), uuid.New(), model.ScaleDeploymentRequest{Replicas: testCase.replicas})

			if !errors.Is(err, testCase.wantErr) || store.existing.Replicas != testCase.wantReplicas {
				subTest.Fatalf("err = %v, replicas = %d", err, store.existing.Replicas)
			}
		})
	}
}

// TestServiceDelete は Delete の正常系と異常系を確認する。
func TestServiceDelete(test *testing.T) {
	clusterErr := errors.New("cluster error")

	// テストケースの一覧
	testCases := []struct {
		name       string // ケース名
		clusterErr error  // クラスタに返させるエラー
		wantStatus string // 保存されている状態
	}{
		{name: "削除中になる", wantStatus: model.StatusDeleting},
		{name: "クラスタ失敗時は変えない", clusterErr: clusterErr, wantStatus: model.StatusCreated},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			store := &fakeStore{existing: model.Deployment{Status: model.StatusCreated}}
			svc := NewDeploymentService(store, fakeCluster{err: testCase.clusterErr}, "default", 10)

			_, err := svc.Delete(context.Background(), uuid.New())

			if !errors.Is(err, testCase.clusterErr) || store.existing.Status != testCase.wantStatus {
				subTest.Fatalf("err = %v, status = %q", err, store.existing.Status)
			}
		})
	}
}
