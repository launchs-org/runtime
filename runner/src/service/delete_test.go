package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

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
