package cluster

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"

	sharedmodel "github.com/launchs-org/shared/model"
)

// claimNames は、Pod のボリュームの名前と、指している PVC の名前を返す。
func claimNames(pod corev1.PodSpec) map[string]string {
	claims := map[string]string{}
	for _, volume := range pod.Volumes {
		if volume.PersistentVolumeClaim != nil {
			claims[volume.Name] = volume.PersistentVolumeClaim.ClaimName
		}
	}
	return claims
}

// TestDeploymentManifest_Mounts は、PVC のマウントと、専有のときだけ Recreate になることを確かめる。
func TestDeploymentManifest_Mounts(test *testing.T) {
	workload := testWorkload()
	if manifest := deploymentManifest(workload, "", 1, "c"); manifest.Spec.Strategy.Type != "" {
		test.Errorf("Volume が無ければ指定しないはずが %s でした", manifest.Spec.Strategy.Type)
	}
	workload.Spec.Mounts = []sharedmodel.MountRecord{
		{Volume: "data", Path: "/data", Shared: true}, {Volume: "data", Path: "/copy", ReadOnly: true, Shared: true}, {Volume: "logs", Path: "/logs", Shared: true},
	}
	manifest := deploymentManifest(workload, "", 1, "c")
	pod := manifest.Spec.Template.Spec
	claims := claimNames(pod)
	if manifest.Spec.Strategy.Type != "" || len(claims) != 2 || claims["vol-0"] != "data" || claims["vol-1"] != "logs" {
		test.Fatalf("共有だけならローリング更新で、PVC は2つのはずが %s、%v でした", manifest.Spec.Strategy.Type, claims)
	}
	mounted := map[string]bool{}
	for _, mount := range pod.Containers[0].VolumeMounts {
		if claims[mount.Name] != "" {
			mounted[mount.MountPath] = mount.ReadOnly
		}
	}
	if len(mounted) != 3 || !mounted["/copy"] || mounted["/data"] {
		test.Errorf("3か所にマウントし、/copy は読み取り専用のはずが %v でした", mounted)
	}
	if security := manifest.Spec.Template.Spec.SecurityContext; security.FSGroup == nil || *security.FSGroup != volumeGroup {
		test.Errorf("fsGroup を付けるはずが %+v でした", security)
	}
	workload.Spec.Mounts[2].Shared = false
	if got := deploymentManifest(workload, "", 1, "c").Spec.Strategy.Type; got != appsv1.RecreateDeploymentStrategyType {
		test.Errorf("専有があれば Recreate のはずが %q でした", got)
	}
}

// TestDeploymentManifest_KeepExclusive は、Volume を使っていた版からの置き換えだけを Recreate にすることを確かめる。
func TestDeploymentManifest_KeepExclusive(test *testing.T) {
	workload := testWorkload()
	workload.Spec.Mounts = []sharedmodel.MountRecord{{Volume: "data", Path: "/data", Shared: true}}
	mounting := deploymentManifest(workload, "", 1, "c")
	cases := []struct {
		name     string
		existing *appsv1.Deployment
		want     appsv1.DeploymentStrategyType
	}{
		{"Volume を使っていた", mounting, appsv1.RecreateDeploymentStrategyType},
		{"使っていない", deploymentManifest(testWorkload(), "", 1, "c"), ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			desired := deploymentManifest(testWorkload(), "", 1, "c")
			keepExclusive(testCase.existing, desired)
			if desired.Spec.Strategy.Type != testCase.want || desired.Spec.Template.Spec.SecurityContext.FSGroup != nil {
				test.Errorf("%q のはずが %q でした", testCase.want, desired.Spec.Strategy.Type)
			}
		})
	}
}
