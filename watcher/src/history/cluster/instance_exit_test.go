package cluster

import (
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/history/model"
)

// exitBase は、テストの基準の時刻を返す。
func exitBase() time.Time { return time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC) }

// fakeExitSink は、受け取った終了を、同じものは1つにまとめて持つ偽物(service の ExitQueue と同じ)。
type fakeExitSink struct{ exits []model.InstanceExit }

// Add は、終了を足す。
func (fake *fakeExitSink) Add(exit model.InstanceExit) {
	if !slices.ContainsFunc(fake.exits, func(known model.InstanceExit) bool { return known.Key() == exit.Key() }) {
		fake.exits = append(fake.exits, exit)
	}
}

// take は、受け取った終了を取り出して、空にする。
func (fake *fakeExitSink) take() []model.InstanceExit {
	exits := fake.exits
	fake.exits = nil
	return exits
}

// disruptedAt は、seconds 秒後に、基盤の都合で消されることが決まった Pod にする(drain など)。
func disruptedAt(pod *corev1.Pod, seconds int) {
	deleteAt(pod, seconds)
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.DisruptionTarget, Status: corev1.ConditionTrue, Reason: "EvictionByEvictionAPI", LastTransitionTime: metav1.NewTime(exitBase().Add(time.Duration(seconds) * time.Second))}}
}

// exitPod は、決めた状態のコンテナを1つ持つ Pod を作る。
func exitPod(change func(pod *corev1.Pod, status *corev1.ContainerStatus)) *corev1.Pod {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web-1", CreationTimestamp: metav1.NewTime(exitBase()), Labels: map[string]string{
			sharedmodel.LabelWorkloadID: "0190a1b2-0000-7000-8000-000000000001", sharedmodel.LabelSpecVersion: "3"}},
		Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "main"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Name: "main"}}},
	}
	change(pod, &pod.Status.ContainerStatuses[0])
	return pod
}

// terminatedAt は、seconds 秒後に終わったコンテナの状態を作る。
func terminatedAt(seconds int, code int32, reason string) *corev1.ContainerStateTerminated {
	return &corev1.ContainerStateTerminated{ExitCode: code, Reason: reason, StartedAt: metav1.NewTime(exitBase()), FinishedAt: metav1.NewTime(exitBase().Add(time.Duration(seconds) * time.Second))}
}

// deleteAt は、seconds 秒後に、猶予 30 秒で削除を求められた Pod にする。
func deleteAt(pod *corev1.Pod, seconds int) {
	grace, at := int64(30), metav1.NewTime(exitBase().Add(time.Duration(seconds+30)*time.Second))
	pod.DeletionTimestamp, pod.DeletionGracePeriodSeconds = &at, &grace
}

// TestExitCollector_Reason は、終わり方ごとの理由を確かめる。
func TestExitCollector_Reason(test *testing.T) {
	cases := []struct {
		name   string
		change func(pod *corev1.Pod, status *corev1.ContainerStatus)
		want   model.ExitReason
	}{
		{"0 で終わる", func(_ *corev1.Pod, status *corev1.ContainerStatus) {
			status.State.Terminated = terminatedAt(5, 0, "Completed")
		}, model.ExitCompleted},
		{"0 以外で終わって再起動した", func(_ *corev1.Pod, status *corev1.ContainerStatus) {
			status.LastTerminationState.Terminated = terminatedAt(5, 1, "Error")
		}, model.ExitFailed},
		{"メモリの上限", func(_ *corev1.Pod, status *corev1.ContainerStatus) {
			status.State.Terminated = terminatedAt(5, 137, "OOMKilled")
		}, model.ExitOOMKilled},
		{"OOMKilled と報告しないランタイム", func(_ *corev1.Pod, status *corev1.ContainerStatus) {
			status.State.Terminated = terminatedAt(5, 137, "Error")
		}, model.ExitOOMKilled},
		{"止められて 137 になる", func(pod *corev1.Pod, status *corev1.ContainerStatus) {
			deleteAt(pod, 3)
			status.State.Terminated = terminatedAt(33, 137, "Error")
		}, model.ExitStopped},
		{"削除を求められる前に落ちていた", func(pod *corev1.Pod, status *corev1.ContainerStatus) {
			deleteAt(pod, 10)
			status.State.Terminated = terminatedAt(5, 1, "Error")
		}, model.ExitFailed},
		{"追い出された", func(pod *corev1.Pod, status *corev1.ContainerStatus) {
			pod.Status.Phase, pod.Status.Reason = corev1.PodFailed, "Evicted"
			status.State.Terminated = terminatedAt(5, 137, "Error")
		}, model.ExitEvicted},
		{"ノードの入れ替えなどで消された", func(pod *corev1.Pod, status *corev1.ContainerStatus) {
			disruptedAt(pod, 3)
			status.State.Terminated = terminatedAt(4, 0, "Completed")
		}, model.ExitEvicted},
		{"消されることが決まる前に落ちていた", func(pod *corev1.Pod, status *corev1.ContainerStatus) {
			disruptedAt(pod, 10)
			status.LastTerminationState.Terminated = terminatedAt(5, 1, "Error")
		}, model.ExitFailed},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			sink := &fakeExitSink{}
			collector := NewExitCollector(exitBase, sink)
			collector.PodChanged(nil, exitPod(testCase.change))
			exits := sink.take()
			if len(exits) != 1 || exits[0].Reason != testCase.want || exits[0].ExitCode == nil || exits[0].Instance != "web-1" || exits[0].SpecVersion != 3 {
				test.Errorf("%s の 1 件のはずが %+v でした", testCase.want, exits)
			}
		})
	}
}

// TestExitCollector_Changes は、同じ終了を何度も足さず、消えた Pod と、コンテナの記録が無い失敗も残すことを確かめる。
func TestExitCollector_Changes(test *testing.T) {
	now := exitBase().Add(time.Minute)
	sink := &fakeExitSink{}
	collector := NewExitCollector(func() time.Time { return now }, sink)
	crashed := exitPod(func(_ *corev1.Pod, status *corev1.ContainerStatus) {
		status.LastTerminationState.Terminated = terminatedAt(5, 1, "Error")
		status.State.Running = &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(exitBase().Add(6 * time.Second))}
	})
	collector.PodChanged(nil, crashed)
	sink.take()
	collector.PodChanged(crashed, crashed)
	if exits := sink.take(); len(exits) != 0 {
		test.Fatalf("前にもあった終了は足さないはずが %+v でした", exits)
	}

	// 動いているまま消えた: 前回の終了(DB で1行になる)と、終了コードの分からない終了
	collector.PodGone(crashed)
	unknown := 0
	for _, exit := range sink.take() {
		if exit.Reason == model.ExitUnknown && exit.ExitCode == nil && exit.FinishedAt.Equal(now) && exit.StartedAt != nil {
			unknown++
		}
	}
	if unknown != 1 {
		test.Errorf("終わり方の分からない終了が 1 件のはずが %d 件でした", unknown)
	}

	evictedPod := exitPod(func(pod *corev1.Pod, _ *corev1.ContainerStatus) {
		pod.Status.Phase, pod.Status.Reason, pod.Status.ContainerStatuses = corev1.PodFailed, "Evicted", nil
	})
	collector.PodChanged(crashed, evictedPod)
	collector.PodChanged(evictedPod, evictedPod)
	collector.PodGone(evictedPod)
	if exits := sink.take(); len(exits) != 1 || exits[0].Reason != model.ExitEvicted || exits[0].ExitCode != nil {
		test.Errorf("コンテナの記録の無い追い出しが 1 件のはずが %+v でした", exits)
	}

	stranger := exitPod(func(pod *corev1.Pod, status *corev1.ContainerStatus) {
		pod.Labels, status.State.Terminated = nil, terminatedAt(9, 0, "Completed")
	})
	collector.PodChanged(nil, stranger)
	if len(sink.take()) != 0 {
		test.Error("Workload の ID の無い Pod は残さないはずです")
	}
}

// TestExitCollector_LostAfterRestart は、前に再起動した Instance が、動いていると記録されたまま失敗になっても、
// 古い終了とは別に、終わりが残ることを確かめる(ノードが消えたときなど)。
func TestExitCollector_LostAfterRestart(test *testing.T) {
	sink := &fakeExitSink{}
	collector := NewExitCollector(exitBase, sink)
	restarted := exitPod(func(_ *corev1.Pod, status *corev1.ContainerStatus) {
		status.LastTerminationState.Terminated = terminatedAt(5, 1, "Error")
		status.State.Running = &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(exitBase().Add(6 * time.Second))}
	})
	lost := restarted.DeepCopy()
	lost.Status.Phase = corev1.PodFailed
	lost.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, LastTransitionTime: metav1.NewTime(exitBase().Add(time.Minute))}}
	collector.PodChanged(restarted, lost)
	collector.PodGone(lost)
	var unknown []model.InstanceExit
	for _, exit := range sink.take() {
		if exit.Reason == model.ExitUnknown {
			unknown = append(unknown, exit)
		}
	}
	if len(unknown) != 1 || unknown[0].ExitCode != nil || unknown[0].StartedAt == nil || !unknown[0].FinishedAt.Equal(exitBase().Add(time.Minute)) {
		test.Errorf("終わり方の分からない終了が 1 件のはずが %+v でした", unknown)
	}
}
