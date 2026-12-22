package e2e

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// healScript は、env を出して、動き続ける sh のスクリプト。作り直した Deployment の中身(env)が正しいかを、ログで確かめる。
const healScript = `echo "PLAIN=$PLAIN"; echo "HIDDEN=$HIDDEN"; echo MARK; sleep 3600`

// TestWorkload_SelfHeal は、Deployment を手で消されても(Background で消す。Pod は後から消える)、
// reconciler が同じ中身で作り直し、running に戻ることを確かめる。
// 作り直した Deployment は UID が違うので、ConfigMap と Secret の名前も新しくなり、古いものとぶつからない。
func TestWorkload_SelfHeal(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-heal", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("heal", 1, map[string]any{
		"command": []string{"sh"}, "args": []string{"-c", healScript},
		"env": []map[string]any{{"name": "PLAIN", "value": "plain-heal"}, {"name": "HIDDEN", "value": "hidden-heal", "secret": true}},
	}))
	waitRunning(test, created.ID, 1)
	namespace := "t-" + tenantRow.ID
	before, err := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), "heal", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	oldPods := map[string]bool{}
	for _, pod := range podsOf(test, tenantRow.ID, created.ID) {
		oldPods[pod.Name] = true
	}

	background := metav1.DeletePropagationBackground
	if err := env.kube.AppsV1().Deployments(namespace).Delete(test.Context(), "heal", metav1.DeleteOptions{PropagationPolicy: &background}); err != nil {
		test.Fatal(err)
	}
	// 新しい Deployment(UID が違う)ができ、その中身(env)で、新しい Pod が動く
	eventually(test, 120*time.Second, "別の UID の Deployment で、新しい Pod が env どおりに動くこと", func() (bool, string, error) {
		after, err := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), "heal", metav1.GetOptions{})
		if err == nil && after.UID != before.UID {
			return newPodRunsWithEnv(test, tenantRow.ID, created.ID, oldPods), "新しい Pod のログに env がまだありません", nil
		}
		return false, "Deployment がまだ作り直されていません", nil
	})
	waitRunning(test, created.ID, 1)
}

// newPodRunsWithEnv は、前からあった Pod 以外の、動いている Pod のログに、env の値と MARK があるかを返す。
func newPodRunsWithEnv(test *testing.T, tenantID, workloadID string, oldPods map[string]bool) bool {
	test.Helper()
	for _, pod := range podsOf(test, tenantID, workloadID) {
		if oldPods[pod.Name] || pod.DeletionTimestamp != nil || pod.Status.Phase != corev1.PodRunning {
			continue
		}
		logs, err := podLogs(test.Context(), tenantID, pod.Name)
		if err == nil && strings.Contains(logs, "PLAIN=plain-heal") && strings.Contains(logs, "HIDDEN=hidden-heal") && strings.Contains(logs, "MARK") {
			return true
		}
	}
	return false
}

// evictScript は、一時的なディスクの上限(下の Workload では 64MiB)を超えて書いて、動き続ける sh のスクリプト。
const evictScript = `echo START; dd if=/dev/zero of=/tmp/big bs=1M count=300 2>/dev/null; sleep 3600`

// TestWorkload_Eviction は、一時的なディスクの上限を超えた Pod が追い出され(Failed の Pod が残る)ても、
// count を 0 にすれば、残った Failed の Pod を数えずに stopped になることを確かめる。
func TestWorkload_Eviction(test *testing.T) {
	test.Parallel()
	tenantRow := createReadyTenant(test, "e2e-wl-evict", nil)
	created := createWorkload(test, tenantRow.ID, workloadBody("evict", 1, map[string]any{
		"command":   []string{"sh"},
		"args":      []string{"-c", evictScript},
		"resources": map[string]any{"ephemeral_storage_mib": 64},
	}))
	eventually(test, 240*time.Second, "上限を超えた Pod が追い出されること(Failed の Pod が残る)", func() (bool, string, error) {
		for _, pod := range podsOf(test, tenantRow.ID, created.ID) {
			if pod.Status.Phase == corev1.PodFailed && pod.Status.Reason == "Evicted" {
				return true, "", nil
			}
		}
		return false, "追い出された Pod がまだありません", nil
	})
	scaleWorkload(test, created.ID, 0)
	stopped := waitWorkload(test, created.ID, "追い出された Pod が残っていても、stopped になること", 120*time.Second, func(current workload) bool {
		return current.Status == "stopped"
	})
	if stopped.ReadyCount != 0 {
		test.Errorf("stopped のときの ready_count は 0 のはずが %d でした", stopped.ReadyCount)
	}
}
