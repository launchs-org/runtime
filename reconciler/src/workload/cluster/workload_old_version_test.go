package cluster

import (
	"errors"
	"slices"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
)

// TestClient_DeleteOldVersion は、反映で作ったのと同じ名前のものを消すことと、Deployment が無いときと別のもののときを確かめる。
func TestClient_DeleteOldVersion(test *testing.T) {
	client, clientset := newWorkloadClient()
	workload := withKey(testWorkload(), nil)
	old := model.OldVersion{Ref: workload.Ref(), Version: workload.Spec.Version, Fingerprint: workload.Spec.Fingerprint}
	if err := client.DeleteOldVersion(test.Context(), old); err != nil || slices.Contains(fixture.ActionNames(clientset), "delete secrets") {
		test.Errorf("Deployment が無ければ何もしないはずが %v、%v でした", fixture.ActionNames(clientset), err)
	}
	if err := client.ApplyWorkload(test.Context(), workload, testCipher().Open, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	count := func() (secrets, configMaps int) {
		secretList, err := clientset.CoreV1().Secrets(workload.Namespace()).List(test.Context(), metav1.ListOptions{})
		if err != nil {
			test.Fatal(err)
		}
		configList, err := clientset.CoreV1().ConfigMaps(workload.Namespace()).List(test.Context(), metav1.ListOptions{})
		if err != nil {
			test.Fatal(err)
		}
		return len(secretList.Items), len(configList.Items)
	}
	key := old
	key.KeyID = workload.Spec.APIKey.ID
	for _, step := range []struct {
		target              model.OldVersion
		secrets, configMaps int
	}{{key, 1, 1}, {old, 0, 0}, {old, 0, 0}} {
		if err := client.DeleteOldVersion(test.Context(), step.target); err != nil {
			test.Fatal(err)
		}
		if secrets, configMaps := count(); secrets != step.secrets || configMaps != step.configMaps {
			test.Errorf("残りは %d、%d のはずが %d、%d でした", step.secrets, step.configMaps, secrets, configMaps)
		}
	}
	old.Ref.ID = "0190a1b2-0000-7000-8000-0000000000ff"
	if err := client.DeleteOldVersion(test.Context(), old); !errors.Is(err, ErrNotOwned) {
		test.Errorf("別の Workload のものには触らないはずが %v でした", err)
	}
}
