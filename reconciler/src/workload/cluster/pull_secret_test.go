package cluster

import (
	"encoding/base64"
	"slices"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
	"github.com/launchs-org/shared/secret"
)

// withPullAuth は、Workload に、暗号化したイメージの認証情報を付ける。
func withPullAuth(workload model.Workload) model.Workload {
	workload.Spec.PullAuth = &model.PullAuth{Username: "user", Sealed: testSealed(secret.SlotImagePullAuth, "user", "pull-pass")}
	return workload
}

// TestPullSecretManifest_Pod は、指定のある版の Pod にだけ、認証の Secret と Always が付くことを確かめる。
func TestPullSecretManifest_Pod(test *testing.T) {
	plain := deploymentManifest(testWorkload(), "", 1, "web-v1").Spec.Template.Spec
	if plain.ImagePullSecrets != nil || plain.Containers[0].ImagePullPolicy != "" {
		test.Error("指定が無ければ、今までの manifest と同じはずです")
	}
	for name, pod := range map[string]corev1.PodSpec{
		"long_running": deploymentManifest(withPullAuth(testWorkload()), "", 1, "web-v1").Spec.Template.Spec,
		"job":          jobManifest(withPullAuth(testJob()), "").Spec.Template.Spec,
	} {
		if len(pod.ImagePullSecrets) != 1 || pod.Containers[0].ImagePullPolicy != corev1.PullAlways {
			test.Errorf("%s: imagePullSecrets と Always が付くはずが %+v でした", name, pod.ImagePullSecrets)
		}
	}
}

// TestRegistryAuthKey_Hosts は、Docker Hub だけ、決まったキーになることを確かめる。
func TestRegistryAuthKey_Hosts(test *testing.T) {
	for image, want := range map[string]string{
		"docker.io/library/nginx@sha256:a": "https://index.docker.io/v1/",
		"ghcr.io/org/app@sha256:a":         "ghcr.io",
		"localhost:30501/a/b@sha256:a":     "localhost:30501",
	} {
		if got := registryAuthKey(image); got != want {
			test.Errorf("%s は %s のはずが %s でした", image, want, got)
		}
	}
}

// TestClient_ApplyWorkloadPullSecret は、認証の Secret を作り、版の片付けで消すことを確かめる。
func TestClient_ApplyWorkloadPullSecret(test *testing.T) {
	client, clientset := newWorkloadClient()
	workload := withPullAuth(testWorkload())
	if err := client.ApplyWorkload(test.Context(), workload, testCipher().Open, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	config := configName(workload, testOwner())
	stored, err := clientset.CoreV1().Secrets(workload.Namespace()).Get(test.Context(), config+"-pull", metav1.GetOptions{})
	if err != nil || stored.Type != corev1.SecretTypeDockerConfigJson || !*stored.Immutable || len(stored.OwnerReferences) != 1 {
		test.Fatalf("認証の Secret が違います: %v", err)
	}
	want := `{"auths":{"https://index.docker.io/v1/":{"username":"user","password":"pull-pass","auth":"` +
		base64.StdEncoding.EncodeToString([]byte("user:pull-pass")) + `"}}}`
	if string(stored.Data[corev1.DockerConfigJsonKey]) != want {
		test.Error("dockerconfigjson の中身が違います")
	}
	actions := fixture.ActionNames(clientset)
	if slices.Index(actions, "update deployments") < slices.Index(actions, "create secrets") {
		test.Errorf("Secret を先に作るはずが %v でした", actions)
	}
	if err := client.deleteConfigNamed(test.Context(), workload.Namespace(), config); err != nil {
		test.Fatal(err)
	}
	if _, err := clientset.CoreV1().Secrets(workload.Namespace()).Get(test.Context(), config+"-pull", metav1.GetOptions{}); err == nil {
		test.Error("版の片付けで、認証の Secret も消すはずです")
	}
}

// TestSpecDrifted_PullSecrets は、手で足された imagePullSecrets を違いとして見つけることを確かめる。
func TestSpecDrifted_PullSecrets(test *testing.T) {
	desired := deploymentManifest(testWorkload(), "", 1, "web-v1")
	existing := desired.DeepCopy()
	if specDrifted(existing, desired) {
		test.Fatal("同じなら違いは無いはずです")
	}
	existing.Spec.Template.Spec.ImagePullSecrets = []corev1.LocalObjectReference{{Name: "added"}}
	if !specDrifted(existing, desired) {
		test.Error("足された imagePullSecrets を見つけるはずです")
	}
}
