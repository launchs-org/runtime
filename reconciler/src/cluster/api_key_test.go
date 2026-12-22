package cluster

import (
	"errors"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// withKey は、Workload に API の鍵を付ける。
func withKey(workload model.Workload, keyErr error) model.Workload {
	workload.Spec.APIKey = &model.APIKey{ID: "key-1", Token: secret.NewValue("api-value"), URL: "http://172.28.0.60:8080", Err: keyErr}
	return workload
}

// TestAPIKeyManifest_Golden は、API への通信の許可の形を確かめる。
func TestAPIKeyManifest_Golden(test *testing.T) {
	assertGolden(test, "networkpolicy-api", apiPolicyManifest(testTenant(), testRules(test).API()))
	inCluster, err := model.NewClusterAPIAccess("http://runner.launchs-system.svc.cluster.local:8080", "launchs-system")
	if err != nil {
		test.Fatal(err)
	}
	assertGolden(test, "networkpolicy-api-cluster", apiPolicyManifest(testTenant(), inCluster))
}

// TestAPIKeyManifest_Pod は、鍵のある版の Pod にだけ、環境変数とラベルが付き、値は Secret の参照になることを確かめる。
func TestAPIKeyManifest_Pod(test *testing.T) {
	plain := deploymentManifest(testWorkload(), "", 1, "web-v1").Spec.Template
	if _, found := plain.Labels[sharedmodel.LabelAPIAccess]; found {
		test.Error("鍵が無ければラベルを付けないはずです")
	}
	manifest := deploymentManifest(withKey(testWorkload(), nil), "", 1, "web-v1")
	template := manifest.Spec.Template
	env := template.Spec.Containers[0].Env
	if len(env) != len(plain.Spec.Containers[0].Env)+2 || template.Labels[sharedmodel.LabelAPIAccess] != sharedmodel.APIAccessValue {
		test.Fatalf("環境変数2つとラベルが付くはずが %+v、%v でした", env, template.Labels)
	}
	token, url := env[len(env)-2], env[len(env)-1]
	if token.Name != "LAUNCHS_API_TOKEN" || token.Value != "" || token.ValueFrom.SecretKeyRef.Name != "web-v1-key-key-1" || token.ValueFrom.SecretKeyRef.Key != "token" {
		test.Errorf("鍵は Secret の参照のはずが %+v でした", token)
	}
	if url.Name != "LAUNCHS_API_URL" || url.Value != "http://172.28.0.60:8080" {
		test.Errorf("URL が違います: %+v", url)
	}
	if _, found := manifest.Spec.Selector.MatchLabels[sharedmodel.LabelAPIAccess]; found {
		test.Error("selector には入れないはずです(後から変えられないため)")
	}
	if job := jobManifest(withKey(testJob(), nil), "").Spec.Template; job.Labels[sharedmodel.LabelAPIAccess] == "" {
		test.Error("job にも付くはずです")
	}
}

// TestClient_ApplyWorkloadAPIKey は、鍵の Secret を Pod より先に作ることと、鍵を作り直せなければ台数を増やさないことを確かめる。
func TestClient_ApplyWorkloadAPIKey(test *testing.T) {
	client, clientset := newWorkloadClient()
	workload := withKey(testWorkload(), nil)
	if err := client.ApplyWorkload(test.Context(), workload, testCipher().Open, alwaysWanted); err != nil {
		test.Fatal(err)
	}
	name := configName(workload, testOwner()) + "-key-key-1"
	stored, err := clientset.CoreV1().Secrets(workload.Namespace()).Get(test.Context(), name, metav1.GetOptions{})
	if err != nil || string(stored.Data["token"]) != "api-value" || !*stored.Immutable || len(stored.OwnerReferences) != 1 {
		test.Fatalf("鍵の Secret が違います: %v", err)
	}
	actions := actionNames(clientset)
	if slices.Index(actions, "update deployments") < slices.Index(actions, "create secrets") {
		test.Errorf("Secret を先に作るはずが %v でした", actions)
	}

	client, clientset = newWorkloadClient()
	err = client.ApplyWorkload(test.Context(), withKey(testWorkload(), model.ErrAPIKeyMismatch), testCipher().Open, alwaysWanted)
	if !errors.Is(err, model.ErrAPIKeyMismatch) || slices.Contains(actionNames(clientset), "update deployments") {
		test.Errorf("鍵が無いまま動かさないはずが %v、%v でした", actionNames(clientset), err)
	}
}

// TestClient_DeleteConfigAPIKey は、job の片付けで、鍵の Secret も消すことを確かめる。
func TestClient_DeleteConfigAPIKey(test *testing.T) {
	client, clientset := newJobClient()
	if err := client.deleteConfig(test.Context(), withKey(testJob(), nil)); err != nil {
		test.Fatal(err)
	}
	deleted := 0
	for _, action := range actionNames(clientset) {
		if action == "delete secrets" {
			deleted++
		}
	}
	if deleted != 2 {
		test.Errorf("Secret を2つ消すはずが %d 個でした", deleted)
	}
}
