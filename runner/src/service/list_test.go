package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/launchs-org/shared/model"
)

// TestServiceList は runner の namespace で一覧を取得することを確認する。
func TestServiceList(test *testing.T) {
	store := &fakeStore{existing: model.Deployment{Name: "web", Namespace: "default"}}
	svc := NewDeploymentService(store, fakeCluster{}, "default", 10)

	deployments, err := svc.List(context.Background())

	if err != nil || len(deployments) != 1 || store.namespace != "default" {
		test.Fatalf("err = %v, deployments = %v, namespace = %q", err, deployments, store.namespace)
	}
}

// TestServiceGet は詳細の取得と、無い場合のエラーを確認する。
func TestServiceGet(test *testing.T) {
	existingID := uuid.New()

	// テストケースの一覧
	testCases := []struct {
		name    string    // ケース名
		id      uuid.UUID // 取得する ID
		wantErr error     // 期待するエラー
	}{
		{name: "ある", id: existingID},
		{name: "無い", id: uuid.New(), wantErr: model.ErrNotFound},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			store := &fakeStore{existing: model.Deployment{ID: existingID, Namespace: "default"}}
			svc := NewDeploymentService(store, fakeCluster{}, "default", 10)

			deployment, err := svc.Get(context.Background(), testCase.id)

			if !errors.Is(err, testCase.wantErr) || (err == nil && deployment.ID != existingID) || store.namespace != "default" {
				subTest.Fatalf("err = %v, id = %v, namespace = %q", err, deployment.ID, store.namespace)
			}
		})
	}
}
