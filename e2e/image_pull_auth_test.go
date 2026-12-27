package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// pullPassword は、E2E で送る、実在しないレジストリの password。
const pullPassword = "e2e-pull-value" //nolint:gosec // E2E で送る、実在しないレジストリの値

// TestImagePullAuth_SecretAndPod は、image_pull_auth を指定した版の Pod に、認証の Secret と Always が付くことと、
// password が応答に出ないことと、指定の無い版に切り替えると付かないことを確かめる。
// 認証付きのレジストリは立てないので、実際に認証が通ることは確かめない(digest 指定なので、runner は問い合わせない)。
func TestImagePullAuth_SecretAndPod(test *testing.T) {
	test.Parallel()
	owner := createReadyTenant(test, "e2e-pull-auth", nil)
	created := createWorkload(test, owner.ID, workloadBody("app", 1, nil))
	waitDeployed(test, created.ID, 1, 1)
	pinned := getSpec(test, created.ID, 1).ImageDigest

	deploySpec(test, created.ID, map[string]any{"image": pinned, "image_pull_auth": map[string]any{"username": "puller", "password": pullPassword}})
	response := send(test, request{method: http.MethodGet, path: "/api/v1/workloads/" + created.ID + "/specs/2"})
	expectStatus(test, response, http.StatusOK)
	if strings.Contains(string(response.body), pullPassword) {
		test.Fatal("応答に password が出ています")
	}

	var pod corev1.Pod
	eventually(test, workloadReadyTimeout, "版 2 の Pod ができること", func() (bool, string, error) {
		for _, found := range activePods(test, owner.ID, created.ID) {
			if found.Labels["launchs.org/spec-version"] == "2" {
				pod = found
				return true, found.Name, nil
			}
		}
		return false, "無し", nil
	})
	if len(pod.Spec.ImagePullSecrets) != 1 || pod.Spec.Containers[0].ImagePullPolicy != corev1.PullAlways {
		test.Fatalf("imagePullSecrets と Always が付くはずが %+v、%s でした", pod.Spec.ImagePullSecrets, pod.Spec.Containers[0].ImagePullPolicy)
	}
	stored, err := env.kube.CoreV1().Secrets("t-"+owner.ID).Get(test.Context(), pod.Spec.ImagePullSecrets[0].Name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	var config struct {
		Auths map[string]struct {
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"auths"`
	}
	if err := json.Unmarshal(stored.Data[corev1.DockerConfigJsonKey], &config); err != nil {
		test.Fatal("dockerconfigjson を読めません")
	}
	entry := config.Auths["https://index.docker.io/v1/"]
	if stored.Type != corev1.SecretTypeDockerConfigJson || entry.Username != "puller" || entry.Password != pullPassword {
		test.Fatalf("認証の Secret が違います: type=%s username=%s", stored.Type, entry.Username)
	}

	// 指定の無い版に切り替えると、Pod には付かず、動く
	deploySpec(test, created.ID, map[string]any{"image": pinned})
	waitDeployed(test, created.ID, 3, 1)
	for _, found := range activePods(test, owner.ID, created.ID) {
		if len(found.Spec.ImagePullSecrets) != 0 {
			test.Errorf("指定の無い版の Pod に imagePullSecrets があります: %+v", found.Spec.ImagePullSecrets)
		}
	}
}
