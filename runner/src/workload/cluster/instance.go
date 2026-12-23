// Package cluster は、Workload の機能が使う Kubernetes の操作を持つ。読むだけ(dev-docs/rbac.md)。
package cluster

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/runner/workload/model"
	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
)

// InstanceCluster は、Kubernetes の Pod から Instance を読む。読むだけで、書き込みはしない(dev-docs/rbac.md)。
type InstanceCluster struct {
	client *kube.Client
}

// NewInstanceCluster は InstanceCluster を作る。
func NewInstanceCluster(client *kube.Client) *InstanceCluster {
	return &InstanceCluster{client: client}
}

// List は、Workload の Pod を Instance にして、名前の順に返す。
// Pod は、Tenant の namespace の中で、Workload の ID のラベルで探す(同じ Tenant の別の Workload の Pod は入らない)。
// Kubernetes に問い合わせられなければ、model.ErrClusterUnavailable。理由はログに出すだけで、応答には出さない。
func (cluster *InstanceCluster) List(ctx context.Context, tenantID sharedmodel.TenantID, workloadID sharedmodel.WorkloadID) ([]model.Instance, error) {
	selector := fmt.Sprintf("%s=%s,%s=%s", sharedmodel.LabelManagedBy, sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID, workloadID)
	pods, err := cluster.client.Clientset().CoreV1().Pods(tenantID.Namespace()).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, fmt.Errorf("%w: Pod の一覧の取得: %w", model.ErrClusterUnavailable, err)
	}
	instances := make([]model.Instance, 0, len(pods.Items))
	for index := range pods.Items {
		pod := &pods.Items[index]
		// ラベルの選択は Kubernetes が行うが、他の Workload の Pod を返さないよう、手元でも確かめる
		if !workloadID.OwnedBy(pod.Labels) {
			continue
		}
		instances = append(instances, model.NewInstance(observe(pod)))
	}
	sort.Slice(instances, func(left, right int) bool { return instances[left].ID < instances[right].ID })
	return instances, nil
}

// observe は、Kubernetes の Pod から、状態の判断に使う事実だけを取り出す。
// 状態の判断は model が行う。Kubernetes の自由文(message)は、環境の情報が混ざるので読まない。
func observe(pod *corev1.Pod) model.InstanceObservation {
	observation := model.InstanceObservation{
		Name: pod.Name, Phase: translatePhase(pod.Status.Phase), Deleting: pod.DeletionTimestamp != nil,
		SpecVersion: parseSpecVersion(pod.Labels[sharedmodel.LabelSpecVersion]),
		StartedAt:   timePointer(pod.Status.StartTime),
	}
	// Workload の Pod のコンテナは1つ
	if len(pod.Status.ContainerStatuses) == 0 {
		return observation
	}
	status := pod.Status.ContainerStatuses[0]
	observation.Ready, observation.Restarts = status.Ready, int(status.RestartCount)
	switch {
	case status.State.Running != nil:
		observation.ContainerRunning = true
		observation.StartedAt = timePointer(&status.State.Running.StartedAt)
	case status.State.Waiting != nil:
		observation.WaitingReason = status.State.Waiting.Reason
	}
	// 今終わっているもの(State)が、前回のもの(LastTerminationState)より新しいので、先に見る
	for _, terminated := range []*corev1.ContainerStateTerminated{status.State.Terminated, status.LastTerminationState.Terminated} {
		if terminated != nil {
			observation.Termination = &model.Termination{Reason: terminated.Reason, ExitCode: int(terminated.ExitCode)}
			break
		}
	}
	return observation
}

// translatePhase は、Pod の phase を、model の言葉(InstancePhase)にする。知らない値は unknown。
func translatePhase(phase corev1.PodPhase) model.InstancePhase {
	switch phase {
	case corev1.PodPending:
		return model.PhasePending
	case corev1.PodRunning:
		return model.PhaseRunning
	case corev1.PodSucceeded:
		return model.PhaseSucceeded
	case corev1.PodFailed:
		return model.PhaseFailed
	default:
		return model.PhaseUnknown
	}
}

// parseSpecVersion は、Pod のラベルの Spec の版を読む。読めなければ 0(版が分からない)。
func parseSpecVersion(raw string) int {
	version, err := strconv.Atoi(raw)
	if err != nil || version < 0 {
		return 0
	}
	return version
}

// timePointer は、Kubernetes の時刻を UTC の時刻の指す先にする。無ければ nil。
func timePointer(value *metav1.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	utc := value.UTC()
	return &utc
}
