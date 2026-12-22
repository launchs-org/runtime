package cluster

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"

	sharedmodel "github.com/launchs-org/shared/model"
)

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
	claims := map[string]string{}
	for _, volume := range pod.Volumes {
		if volume.PersistentVolumeClaim != nil {
			claims[volume.Name] = volume.PersistentVolumeClaim.ClaimName
		}
	}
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
	workload.Spec.Mounts[2].Shared = false
	if got := deploymentManifest(workload, "", 1, "c").Spec.Strategy.Type; got != appsv1.RecreateDeploymentStrategyType {
		test.Errorf("専有があれば Recreate のはずが %q でした", got)
	}
}
