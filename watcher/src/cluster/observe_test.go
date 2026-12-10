package cluster

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/launchs-org/shared/model"
)

// TestObserve はキャッシュの Deployment と Pod から、判定に使う情報を正しく集めることを確認する。
func TestObserve(test *testing.T) {
	deployment := testDeployment(2)
	own := kubeDeployment(deployment, deployment.ID.String(), 1)
	now := metav1.Now()

	unschedulable := corev1.PodStatus{Conditions: []corev1.PodCondition{
		{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: corev1.PodReasonUnschedulable},
	}}
	terminatingFailed := kubePod(deployment, "old", waitingPod("CrashLoopBackOff"))
	terminatingFailed.DeletionTimestamp = &now

	// テストケースの一覧
	testCases := []struct {
		name string           // ケース名
		pods []runtime.Object // キャッシュにある Pod
		want model.PodObservation
	}{
		{
			name: "起動中は失敗ではない",
			pods: []runtime.Object{kubePod(deployment, "a", corev1.PodStatus{Phase: corev1.PodRunning}), kubePod(deployment, "b", waitingPod("ContainerCreating"))},
			want: model.PodObservation{Found: true, Ready: 1, Total: 2},
		},
		{
			name: "イメージを取得できない",
			pods: []runtime.Object{kubePod(deployment, "a", waitingPod("ImagePullBackOff"))},
			want: model.PodObservation{Found: true, Ready: 1, Total: 1, FailureReason: "ImagePullBackOff"},
		},
		{
			name: "起動してはすぐ落ちる",
			pods: []runtime.Object{kubePod(deployment, "a", waitingPod("CrashLoopBackOff"))},
			want: model.PodObservation{Found: true, Ready: 1, Total: 1, FailureReason: "CrashLoopBackOff"},
		},
		{
			name: "置けるノードが無い",
			pods: []runtime.Object{kubePod(deployment, "a", unschedulable)},
			want: model.PodObservation{Found: true, Ready: 1, Total: 1, FailureReason: "Unschedulable"},
		},
		{
			name: "終了中の Pod は数えるが、失敗の理由は見ない",
			pods: []runtime.Object{terminatingFailed},
			want: model.PodObservation{Found: true, Ready: 1, Total: 1},
		},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			cached := append([]runtime.Object{own}, testCase.pods...)
			client, clientset := testClient(subTest, cached, nil)

			observation, err := client.Observe(context.Background(), deployment)

			// キャッシュにあるので API は呼ばない
			if err != nil || observation != testCase.want || apiCalls(clientset) != 0 {
				subTest.Fatalf("err = %v, observation = %+v, apiCalls = %d", err, observation, apiCalls(clientset))
			}
		})
	}
}

// TestObserveOtherPods は、別のデプロイの Pod を数えないことを確認する。
func TestObserveOtherPods(test *testing.T) {
	deployment := testDeployment(1)
	another := testDeployment(1)
	another.Name = "another"
	cached := []runtime.Object{
		kubeDeployment(deployment, deployment.ID.String(), 0),
		kubePod(another, "x", waitingPod("CrashLoopBackOff")),
	}
	client, _ := testClient(test, cached, nil)

	observation, err := client.Observe(context.Background(), deployment)

	if err != nil || observation != (model.PodObservation{Found: true}) {
		test.Fatalf("err = %v, observation = %+v", err, observation)
	}
}

// TestObserveNotFound は Deployment がどこにも無い場合に Found が false になることを確認する。
func TestObserveNotFound(test *testing.T) {
	client, _ := testClient(test, nil, nil)

	observation, err := client.Observe(context.Background(), testDeployment(1))

	if err != nil || observation.Found {
		test.Fatalf("err = %v, observation = %+v", err, observation)
	}
}
