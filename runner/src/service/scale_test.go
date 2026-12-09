package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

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
