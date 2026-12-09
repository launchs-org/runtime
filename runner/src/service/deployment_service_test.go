package service

// 各テストで使う偽物をまとめたファイル。テスト本体は操作ごとのファイルにある。

import (
	"context"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// fakeStore はテスト用のメモリ上の保存先。コミットされたかを記録する。
type fakeStore struct {
	committed bool             // 登録や変更が確定したか
	existing  model.Deployment // 保存済みの Deployment
}

// CreateInTransaction は apply が成功した場合だけ確定したことにする。
func (store *fakeStore) CreateInTransaction(_ context.Context, _ *model.Deployment, apply func() error) error {
	if err := apply(); err != nil {
		return err
	}
	store.committed = true
	return nil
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
