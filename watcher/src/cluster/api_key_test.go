package cluster

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/model"
)

// TestClient_VersionRunning は、消えている途中の Pod も残っているとみなし、終わった Pod と別の版は数えないことを確かめる。
func TestClient_VersionRunning(test *testing.T) {
	cases := []struct {
		name        string
		version     string
		terminating bool
		phase       corev1.PodPhase
		want        bool
	}{
		{name: "その版が動いている", version: "1", want: true},
		{name: "その版が消えている途中", version: "1", terminating: true, want: true},
		{name: "別の版だけ", version: "2"},
		{name: "その版は終わっている", version: "1", phase: corev1.PodFailed},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			instance := pod("a", "w-1", true, testCase.terminating)
			instance.Labels[sharedmodel.LabelSpecVersion] = testCase.version
			instance.Status.Phase = testCase.phase
			client, _ := newTestClient(instance)
			got, err := client.VersionRunning(test.Context(), model.StaleKey{WorkloadID: "w-1", TenantID: "abc", SpecVersion: 1})
			if err != nil || got != testCase.want {
				test.Errorf("%v のはずが %v、%v でした", testCase.want, got, err)
			}
		})
	}
}
