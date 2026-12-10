package model

import (
	"testing"
	"time"
)

// TestObservePods はクラスタの情報から状態を正しく決めることを確認する。
func TestObservePods(test *testing.T) {
	// テストケースの一覧
	testCases := []struct {
		name        string         // ケース名
		replicas    int32          // 指定したレプリカ数
		observation PodObservation // クラスタで見た情報
		wantState   string         // 期待する状態
		wantReason  string         // 期待する理由
	}{
		{name: "全部準備できた", replicas: 2, observation: PodObservation{Found: true, Ready: 2, Total: 2}, wantState: PodStateRunning},
		{name: "減らした直後", replicas: 1, observation: PodObservation{Found: true, Ready: 2, Total: 2}, wantState: PodStateRunning},
		{name: "起動中", replicas: 2, observation: PodObservation{Found: true, Ready: 1, Total: 2}, wantState: PodStateStarting},
		{name: "失敗を優先", replicas: 2, observation: PodObservation{Found: true, Ready: 1, Total: 2, FailureReason: "ImagePullBackOff"}, wantState: PodStateFailed, wantReason: "ImagePullBackOff"},
		{name: "停止中", replicas: 0, observation: PodObservation{Found: true, Total: 1}, wantState: PodStateStopping},
		{name: "停止済み", replicas: 0, observation: PodObservation{Found: true}, wantState: PodStateStopped},
		{name: "Deployment が無い", replicas: 2, observation: PodObservation{Ready: 2}, wantState: PodStateMissing, wantReason: "DeploymentNotFound"},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			deployment := Deployment{Replicas: testCase.replicas}
			checkedAt := time.Now()

			deployment.ObservePods(testCase.observation, checkedAt)

			pods := deployment.Pods
			if pods.State != testCase.wantState || pods.Reason != testCase.wantReason || pods.CheckedAt == nil || !pods.CheckedAt.Equal(checkedAt) {
				subTest.Fatalf("pods = %+v", pods)
			}
		})
	}
}

// TestNewDeploymentPods は作成直後は未確認になることを確認する。
func TestNewDeploymentPods(test *testing.T) {
	deployment, err := NewDeployment("web", "default", "nginx", 1, 10)
	if err != nil {
		test.Fatal(err)
	}
	if deployment.Pods.State != PodStateUnknown || deployment.Pods.CheckedAt != nil {
		test.Fatalf("pods = %+v", deployment.Pods)
	}
}

// TestPodStatusSameAs は記録した日時を除いて比べることを確認する。
func TestPodStatusSameAs(test *testing.T) {
	earlier, later := time.Now(), time.Now().Add(time.Minute)
	base := PodStatus{Ready: 1, State: PodStateFailed, Reason: "ErrImagePull", CheckedAt: &earlier}

	if !base.SameAs(PodStatus{Ready: 1, State: PodStateFailed, Reason: "ErrImagePull", CheckedAt: &later}) {
		test.Fatal("日時だけ違うものは同じとみなす")
	}
	if base.SameAs(PodStatus{Ready: 1, State: PodStateFailed, Reason: "ImagePullBackOff", CheckedAt: &earlier}) {
		test.Fatal("理由が違うものは違うとみなす")
	}
}
