package model

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestNewDeployment は NewDeployment の検証内容を確認する。
func TestNewDeployment(test *testing.T) {
	// テストケースの一覧
	testCases := []struct {
		name           string // ケース名
		deploymentName string // Deployment 名
		image          string // イメージ
		replicas       int32  // レプリカ数
		wantErr        error  // 期待するエラー
	}{
		{name: "正しい値", deploymentName: "web-1", image: "nginx:1.27", replicas: 2},
		{name: "名前が63文字", deploymentName: strings.Repeat("a", 63), image: "nginx", replicas: 1},
		{name: "名前が64文字", deploymentName: strings.Repeat("a", 64), image: "nginx", replicas: 1, wantErr: ErrInvalidInput},
		{name: "名前に大文字", deploymentName: "Web", image: "nginx", replicas: 1, wantErr: ErrInvalidInput},
		{name: "名前の先頭がハイフン", deploymentName: "-web", image: "nginx", replicas: 1, wantErr: ErrInvalidInput},
		{name: "名前が空", image: "nginx", replicas: 1, wantErr: ErrInvalidInput},
		{name: "イメージが空", deploymentName: "web", replicas: 1, wantErr: ErrInvalidInput},
		{name: "イメージに空白", deploymentName: "web", image: "ng inx", replicas: 1, wantErr: ErrInvalidInput},
		{name: "レプリカ数が0", deploymentName: "web", image: "nginx", wantErr: ErrInvalidInput},
		{name: "レプリカ数が上限", deploymentName: "web", image: "nginx", replicas: 10},
		{name: "レプリカ数が上限超え", deploymentName: "web", image: "nginx", replicas: 11, wantErr: ErrInvalidInput},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			_, err := NewDeployment(testCase.deploymentName, "default", testCase.image, testCase.replicas, 10)

			if !errors.Is(err, testCase.wantErr) {
				subTest.Fatalf("err = %v, want %v", err, testCase.wantErr)
			}
		})
	}
}

// TestNewDeploymentID は Deployment ごとに別の ID が発行されることを確認する。
func TestNewDeploymentID(test *testing.T) {
	first, err := NewDeployment("web", "default", "nginx", 1, 10)
	if err != nil {
		test.Fatal(err)
	}
	second, err := NewDeployment("web", "default", "nginx", 1, 10)
	if err != nil {
		test.Fatal(err)
	}

	if first.ID == uuid.Nil || first.ID == second.ID {
		test.Fatalf("first = %v, second = %v", first.ID, second.ID)
	}
}

// TestScale は Scale がレプリカ数を変更し、不正な値では変えないことを確認する。
func TestScale(test *testing.T) {
	// テストケースの一覧
	testCases := []struct {
		name         string // ケース名
		replicas     int32  // 変更後に指定する値
		wantReplicas int32  // 期待するレプリカ数
		wantErr      error  // 期待するエラー
	}{
		{name: "増やす", replicas: 5, wantReplicas: 5},
		{name: "上限", replicas: 10, wantReplicas: 10},
		{name: "0で停止", replicas: 0, wantReplicas: 0},
		{name: "負の数", replicas: -1, wantReplicas: 2, wantErr: ErrInvalidInput},
		{name: "上限超え", replicas: 11, wantReplicas: 2, wantErr: ErrInvalidInput},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			deployment := &Deployment{Replicas: 2}

			err := deployment.Scale(testCase.replicas, 10)

			if !errors.Is(err, testCase.wantErr) || deployment.Replicas != testCase.wantReplicas {
				subTest.Fatalf("err = %v, replicas = %d", err, deployment.Replicas)
			}
		})
	}
}

// TestScaleWhileDeleting は削除中の Deployment をスケーリングできないことを確認する。
func TestScaleWhileDeleting(test *testing.T) {
	deployment := &Deployment{Replicas: 2, Status: StatusCreated}
	deployment.MarkDeleting()

	err := deployment.Scale(3, 10)

	if !errors.Is(err, ErrDeleting) || deployment.Replicas != 2 {
		test.Fatalf("err = %v, replicas = %d", err, deployment.Replicas)
	}
}
