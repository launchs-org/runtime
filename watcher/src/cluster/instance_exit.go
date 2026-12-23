package cluster

import (
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// maxPendingExits は、DB に書けない間に溜めておく終了の数の上限。超えた分は捨てる(メモリを使い切らないため)。
const maxPendingExits = 10000

// ExitCollector は、watch で受け取った Pod の変化から、コンテナの終了を集める(shared/kube の PodHandler)。
//
// 数秒ごとの読み直しではなく変化の通知から集めるのは、止められた Pod は、終了コードが付いた直後に消えるので、
// 読み直しではほとんど見られないため。同じ終了を何度渡しても、DB で1行になる。
type ExitCollector struct {
	now     func() time.Time // 終わった時刻が分からないまま消えたときに使う
	mutex   sync.Mutex
	pending map[model.InstanceExitKey]model.InstanceExit
}

// NewExitCollector は ExitCollector を作る。
func NewExitCollector(now func() time.Time) *ExitCollector {
	return &ExitCollector{now: now, pending: map[model.InstanceExitKey]model.InstanceExit{}}
}

// PodChanged は、Pod が増えたか変わったときに呼ばれる。増えたときの before は nil。前には無かった終了だけを足す。
func (collector *ExitCollector) PodChanged(before, after *corev1.Pod) {
	known := map[model.InstanceExitKey]bool{}
	wasFailed := false
	if before != nil {
		wasFailed = before.Status.Phase == corev1.PodFailed
		for _, exit := range containerExits(before) {
			known[exit.Key()] = true
		}
	}
	exits := containerExits(after)
	if after.Status.Phase == corev1.PodFailed && !wasFailed && !currentExitKnown(after) {
		// 今のコンテナの終わりが記録されないまま失敗になった(追い出された、ノードが消えたなど)。終了コードは分からない
		exits = append(exits, exitWithoutCode(after, lastTransition(after)))
	}
	for _, exit := range exits {
		if !known[exit.Key()] {
			collector.add(exit)
		}
	}
}

// PodGone は、Pod が消えたときに、最後に見た姿を受け取る。動いていたまま消えていれば、終了コードの分からない終了として残す。
func (collector *ExitCollector) PodGone(pod *corev1.Pod) {
	for _, exit := range containerExits(pod) {
		collector.add(exit)
	}
	// Failed の Pod の終わりは、Failed になったときに残してある
	if runningSince(pod) != nil && pod.Status.Phase != corev1.PodFailed {
		collector.add(exitWithoutCode(pod, collector.now()))
	}
}

// currentExitKnown は、今のコンテナ(前回のものではない)の終わりが、時刻つきで記録されているかを返す。
func currentExitKnown(pod *corev1.Pod) bool {
	for index := range pod.Status.ContainerStatuses {
		if terminated := pod.Status.ContainerStatuses[index].State.Terminated; terminated != nil && !terminated.FinishedAt.IsZero() {
			return true
		}
	}
	return false
}

// runningSince は、動いていると記録されているコンテナの、始まりの時刻を返す。動いていなければ nil。
func runningSince(pod *corev1.Pod) *time.Time {
	for index := range pod.Status.ContainerStatuses {
		if running := pod.Status.ContainerStatuses[index].State.Running; running != nil {
			startedAt := running.StartedAt.Time
			return &startedAt
		}
	}
	return nil
}

// add は、終了を1つ溜める。Workload の ID が読めないものは、どの Workload のものか分からないので捨てる。
func (collector *ExitCollector) add(exit model.InstanceExit) {
	if _, err := uuid.Parse(exit.WorkloadID.String()); err != nil {
		return
	}
	collector.mutex.Lock()
	defer collector.mutex.Unlock()
	if len(collector.pending) >= maxPendingExits {
		slog.Warn("終わった Instance の記録が溜まりすぎたので捨てます", "workload_id", exit.WorkloadID.String(), "instance", exit.Instance)
		return
	}
	collector.pending[exit.Key()] = exit
}

// Pending は、まだ DB に書いていない終了を、limit 件まで返す。書けたものは Done で除く。
func (collector *ExitCollector) Pending(limit int) []model.InstanceExit {
	collector.mutex.Lock()
	defer collector.mutex.Unlock()
	exits := make([]model.InstanceExit, 0, min(limit, len(collector.pending)))
	for _, exit := range collector.pending {
		if len(exits) == limit {
			break
		}
		exits = append(exits, exit)
	}
	return exits
}

// Done は、DB に書けた終了を除く。
func (collector *ExitCollector) Done(exit model.InstanceExit) {
	collector.mutex.Lock()
	defer collector.mutex.Unlock()
	delete(collector.pending, exit.Key())
}

// containerExits は、Pod に残っている、前回と今のコンテナの終了を返す。終わった時刻の無いものは、見分けられないので入れない。
func containerExits(pod *corev1.Pod) []model.InstanceExit {
	var exits []model.InstanceExit
	for index := range pod.Status.ContainerStatuses {
		status := &pod.Status.ContainerStatuses[index]
		for _, terminated := range []*corev1.ContainerStateTerminated{status.LastTerminationState.Terminated, status.State.Terminated} {
			if terminated == nil || terminated.FinishedAt.IsZero() {
				continue
			}
			code := int(terminated.ExitCode)
			exit := newExit(pod, terminated.FinishedAt.Time, exitReason(pod, status.Name, terminated))
			exit.StartedAt, exit.ExitCode = knownTime(terminated.StartedAt.Time), &code
			exits = append(exits, exit)
		}
	}
	return exits
}

// exitReason は、コンテナが終わった理由を決める。
func exitReason(pod *corev1.Pod, containerName string, terminated *corev1.ContainerStateTerminated) model.ExitReason {
	switch {
	case terminated.Reason == "OOMKilled",
		terminated.ExitCode == 137 && terminated.Reason == "Error" && killedMeansOOM(pod, containerName):
		return model.ExitOOMKilled
	case evicted(pod):
		return model.ExitEvicted
	case stoppedBy(pod, terminated.FinishedAt.Time):
		return model.ExitStopped
	case terminated.ExitCode == 0:
		return model.ExitCompleted
	default:
		return model.ExitFailed
	}
}

// exitWithoutCode は、終了コードが分からない終了を作る。
func exitWithoutCode(pod *corev1.Pod, finishedAt time.Time) model.InstanceExit {
	reason := model.ExitUnknown
	switch {
	case evicted(pod):
		reason = model.ExitEvicted
	case pod.DeletionTimestamp != nil:
		reason = model.ExitStopped
	}
	exit := newExit(pod, finishedAt, reason)
	if startedAt := runningSince(pod); startedAt != nil {
		exit.StartedAt = knownTime(*startedAt)
	}
	return exit
}

// newExit は、Pod のラベルから、どの Workload のどの版かを入れた終了を作る。
func newExit(pod *corev1.Pod, finishedAt time.Time, reason model.ExitReason) model.InstanceExit {
	// 読めなければ 0(どの版でもない)
	version, _ := strconv.Atoi(pod.Labels[sharedmodel.LabelSpecVersion])
	return model.InstanceExit{
		WorkloadID: sharedmodel.WorkloadID(pod.Labels[sharedmodel.LabelWorkloadID]), Instance: pod.Name, SpecVersion: version,
		FinishedAt: finishedAt, Reason: reason,
	}
}

// evicted は、ノードから追い出されたか、ノードの停止で終わった Pod かを返す。
func evicted(pod *corev1.Pod) bool {
	switch pod.Status.Reason {
	case "Evicted", "Terminated", "NodeShutdown", "Shutdown", "Preempting":
		return true
	default:
		return false
	}
}

// stoppedBy は、finishedAt の終了が、Pod の削除を求められた後のものかを返す。
// 削除を求められる前に落ちた終了を、止められたものと取り違えないため。deletionTimestamp は、猶予の秒数を足した時刻なので引く。
func stoppedBy(pod *corev1.Pod, finishedAt time.Time) bool {
	if pod.DeletionTimestamp == nil {
		return false
	}
	requested := pod.DeletionTimestamp.Time
	if grace := pod.DeletionGracePeriodSeconds; grace != nil {
		requested = requested.Add(-time.Duration(*grace) * time.Second)
	}
	return !finishedAt.Before(requested)
}

// knownTime は、分かっている時刻だけをポインターにする。ゼロ値(分からない)なら nil。
func knownTime(at time.Time) *time.Time {
	if at.IsZero() || at.Unix() <= 0 {
		return nil
	}
	return &at
}
