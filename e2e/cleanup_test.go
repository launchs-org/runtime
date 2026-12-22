package e2e

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// orphanID は、DB に行の無い ID。
const orphanID = "0190a1b2-0000-7000-8000-00000000dead"

// orphanMeta は、ID のラベルを持つ、手で作るものの ObjectMeta。marked なら、実行基盤の印も付ける。
func orphanMeta(name, label string, marked bool) metav1.ObjectMeta {
	labels := map[string]string{"launchs.org/" + label: orphanID}
	if marked {
		labels["app.kubernetes.io/managed-by"] = "runner"
	}
	return metav1.ObjectMeta{Name: name, Labels: labels}
}

// createOrphans は、Deployment、PVC、Ingress を手で作る。名前は prefix で始まる。
func createOrphans(test *testing.T, namespace, prefix string, marked bool) {
	test.Helper()
	replicas, pathType := int32(0), networkingv1.PathTypePrefix
	selector := map[string]string{"app": prefix}
	_, err := env.kube.AppsV1().Deployments(namespace).Create(test.Context(), &appsv1.Deployment{
		ObjectMeta: orphanMeta(prefix, "workload-id", marked),
		Spec: appsv1.DeploymentSpec{Replicas: &replicas, Selector: &metav1.LabelSelector{MatchLabels: selector}, Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: selector}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: e2eImage}}},
		}},
	}, metav1.CreateOptions{})
	if err != nil {
		test.Fatal(err)
	}
	_, err = env.kube.CoreV1().PersistentVolumeClaims(namespace).Create(test.Context(), &corev1.PersistentVolumeClaim{
		ObjectMeta: orphanMeta(prefix, "volume-id", marked),
		Spec: corev1.PersistentVolumeClaimSpec{AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}}},
	}, metav1.CreateOptions{})
	if err != nil {
		test.Fatal(err)
	}
	_, err = env.kube.NetworkingV1().Ingresses(namespace).Create(test.Context(), &networkingv1.Ingress{
		ObjectMeta: orphanMeta(prefix, "route-id", marked),
		Spec: networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{{Host: prefix + ".example.com", IngressRuleValue: networkingv1.IngressRuleValue{
			HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{Path: "/", PathType: &pathType,
				Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: prefix, Port: networkingv1.ServiceBackendPort{Number: 80}}}}}},
		}}}},
	}, metav1.CreateOptions{})
	if err != nil {
		test.Fatal(err)
	}
}

// countOrphans は、手で作ったもののうち、残っている数を返す。
func countOrphans(test *testing.T, namespace, name string) int {
	test.Helper()
	left := 0
	_, deploymentErr := env.kube.AppsV1().Deployments(namespace).Get(test.Context(), name, metav1.GetOptions{})
	_, claimErr := env.kube.CoreV1().PersistentVolumeClaims(namespace).Get(test.Context(), name, metav1.GetOptions{})
	_, ingressErr := env.kube.NetworkingV1().Ingresses(namespace).Get(test.Context(), name, metav1.GetOptions{})
	for _, err := range []error{deploymentErr, claimErr, ingressErr} {
		if err == nil {
			left++
		} else if !apierrors.IsNotFound(err) {
			test.Fatal(err)
		}
	}
	return left
}

// TestCleanup_Orphans は、DB に行の無い、印の付いたものが消え、印の無いものと、行のあるものは残ることを確かめる。
func TestCleanup_Orphans(test *testing.T) {
	test.Parallel()
	owner := createReadyTenant(test, "e2e-orphans", nil)
	kept := createWorkload(test, owner.ID, workloadBody("kept", 1, nil))
	waitRunning(test, kept.ID, 1)
	namespace := "t-" + owner.ID
	createOrphans(test, namespace, "marked", true)
	createOrphans(test, namespace, "unmarked", false)
	ghost := &corev1.Namespace{ObjectMeta: orphanMeta("e2e-ghost-"+owner.ID, "tenant-id", true)}
	if _, err := env.kube.CoreV1().Namespaces().Create(test.Context(), ghost, metav1.CreateOptions{}); err != nil {
		test.Fatal(err)
	}

	eventually(test, 90*time.Second, "印の付いたものが消えること", func() (bool, string, error) {
		_, err := env.kube.CoreV1().Namespaces().Get(test.Context(), ghost.Name, metav1.GetOptions{})
		left := countOrphans(test, namespace, "marked")
		return left == 0 && apierrors.IsNotFound(err), strconv.Itoa(left) + " 個と namespace が残っています", nil
	})
	if left := countOrphans(test, namespace, "unmarked"); left != 3 {
		test.Errorf("印の無いものは 3 つとも残るはずが %d でした", left)
	}
	if current := getWorkload(test, kept.ID); current.Status != "running" || current.ReadyCount != 1 {
		test.Errorf("行のある Workload は動き続けるはずが %+v でした", current)
	}
}

// TestCleanup_OldVersions は、残す数(検証用は 5)を超えた古い版の、行と ConfigMap が消え、今の版と巻き戻しが使えることを確かめる。
func TestCleanup_OldVersions(test *testing.T) {
	test.Parallel()
	owner := createReadyTenant(test, "e2e-history", nil)
	fields := func(version int) map[string]any {
		return map[string]any{"env": []map[string]any{{"name": "LABEL", "value": strconv.Itoa(version)}}}
	}
	target := createWorkload(test, owner.ID, workloadBody("web", 1, fields(1)))
	waitRunning(test, target.ID, 1)
	for version := 2; version <= 7; version++ {
		deploySpec(test, target.ID, fields(version))
	}
	waitDeployed(test, target.ID, 7, 1)

	specPath := func(version int) string {
		return "/api/v1/workloads/" + target.ID + "/specs/" + strconv.Itoa(version)
	}
	eventually(test, time.Minute, "版 1 と 2 が消えること", func() (bool, string, error) {
		first := send(test, request{method: http.MethodGet, path: specPath(1)})
		second := send(test, request{method: http.MethodGet, path: specPath(2)})
		return first.status == http.StatusNotFound && second.status == http.StatusNotFound, strconv.Itoa(first.status) + " " + strconv.Itoa(second.status), nil
	})
	expectStatus(test, send(test, request{method: http.MethodGet, path: specPath(3)}), http.StatusOK)
	configMaps, err := env.kube.CoreV1().ConfigMaps("t-"+owner.ID).List(test.Context(), metav1.ListOptions{LabelSelector: "launchs.org/spec-version=1"})
	if err != nil || len(configMaps.Items) != 0 {
		test.Errorf("版 1 の ConfigMap は消えるはずが %d 個、%v でした", len(configMaps.Items), err)
	}
	expectStatus(test, send(test, request{method: http.MethodPost, path: "/api/v1/workloads/" + target.ID + "/rollback", body: map[string]any{"version": 1}}), http.StatusNotFound)
	rollbackTo(test, target.ID, 3)
	waitDeployed(test, target.ID, 3, 1)
}
