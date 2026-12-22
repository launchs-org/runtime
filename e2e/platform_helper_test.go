package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// platformNamespace は、実行基盤のサービスを置く namespace(deploy/base/system)。
const platformNamespace = "launchs-system"

// servicePods は、実行基盤のサービスの Pod を返す。
func servicePods(test *testing.T, service string) []corev1.Pod {
	test.Helper()
	// 片付けからも呼ぶので、テストが終わった後でも読めるようにする
	pods, err := env.kube.CoreV1().Pods(platformNamespace).List(context.WithoutCancel(test.Context()), metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=" + service})
	if err != nil {
		test.Fatal(err)
	}
	return pods.Items
}

// serviceLogs は、実行基盤のサービスの、今ある Pod のログをつなげて返す。
func serviceLogs(test *testing.T, service string) string {
	test.Helper()
	var logs strings.Builder
	for _, pod := range servicePods(test, service) {
		text, err := env.kube.CoreV1().Pods(platformNamespace).GetLogs(pod.Name, &corev1.PodLogOptions{}).DoRaw(test.Context())
		if err != nil {
			test.Fatal(err)
		}
		logs.Write(text)
	}
	return logs.String()
}

// scaleService は、実行基盤のサービスの台数を変え、その数の Pod が使えるようになる(0 なら全部消える)まで待つ。
func scaleService(test *testing.T, service string, replicas int32) {
	test.Helper()
	ctx, deployments := context.WithoutCancel(test.Context()), env.kube.AppsV1().Deployments(platformNamespace)
	eventually(test, time.Minute, service+" の台数を変えること", func() (bool, string, error) {
		scale, err := deployments.GetScale(ctx, service, metav1.GetOptions{})
		if err != nil {
			return false, "", err
		}
		scale.Spec.Replicas = replicas
		if _, err := deployments.UpdateScale(ctx, service, scale, metav1.UpdateOptions{}); apierrors.IsConflict(err) {
			return false, "ほかの更新と重なりました", nil
		} else if err != nil {
			return false, "", err
		}
		return true, "", nil
	})
	eventually(test, 90*time.Second, service+" の台数がそろうこと", func() (bool, string, error) {
		ready := 0
		pods := servicePods(test, service)
		for _, pod := range pods {
			for _, condition := range pod.Status.Conditions {
				if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue && pod.DeletionTimestamp == nil {
					ready++
				}
			}
		}
		return len(pods) == int(replicas) && ready == int(replicas), "まだそろいません", nil
	})
}

// stopUntilCleanup は、サービスを止める。どこで失敗しても、テストの終わりに戻す(ほかのテストに影響させないため)。
func stopUntilCleanup(test *testing.T, service string) {
	test.Helper()
	test.Cleanup(func() { scaleService(test, service, 1) })
	scaleService(test, service, 0)
}

// rerunJob は、終わった Job を、同じ中身で作り直して、成功するまで待つ(Job は、もう一度動かすことができないため)。
func rerunJob(test *testing.T, name string) {
	test.Helper()
	jobs := env.kube.BatchV1().Jobs(platformNamespace)
	old, err := jobs.Get(test.Context(), name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	background := metav1.DeletePropagationBackground
	if err := jobs.Delete(test.Context(), name, metav1.DeleteOptions{PropagationPolicy: &background}); err != nil {
		test.Fatal(err)
	}
	fresh := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: old.Labels}, Spec: *old.Spec.DeepCopy()}
	// Kubernetes が前の Job のために付けたものを外す(残すと、作るのを断られる)
	fresh.Spec.Selector = nil
	for _, key := range []string{"controller-uid", "job-name", batchv1.ControllerUidLabel, batchv1.JobNameLabel} {
		delete(fresh.Spec.Template.Labels, key)
	}
	eventually(test, 30*time.Second, "Job "+name+" を作り直すこと", func() (bool, string, error) {
		_, err := jobs.Create(test.Context(), fresh, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			return false, "前の Job がまだ消えていません", nil
		}
		return err == nil, "", err
	})
	eventually(test, 3*time.Minute, "Job "+name+" が成功すること", func() (bool, string, error) {
		job, err := jobs.Get(test.Context(), name, metav1.GetOptions{})
		if err != nil {
			return false, "", err
		}
		return job.Status.Succeeded == 1, "まだ終わりません", nil
	})
}
