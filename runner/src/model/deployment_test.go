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
