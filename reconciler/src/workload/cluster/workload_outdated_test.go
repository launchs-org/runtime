package cluster

import (
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
)

// TestClient_Outdated は、注釈のハッシュが違うときだけ、置き換えが要ると返し、入れ替えが終わったかを Deployment の様子で返すことを確かめる。
func TestClient_Outdated(test *testing.T) {
	client, clientset := newWorkloadClient()
	workload := testWorkload()
	api := clientset.AppsV1().Deployments(workload.Namespace())
	expect := func(name string, wantOutdated, wantRolledOut bool) {
		test.Helper()
		outdated, err := client.Outdated(test.Context(), workload)
		if err != nil || outdated != wantOutdated {
			test.Errorf("%s: 置き換えが要るかは %v のはずが %v、%v でした", name, wantOutdated, outdated, err)
		}
		rolledOut, err := client.RolledOut(test.Context(), workload)
		if err != nil || rolledOut != wantRolledOut {
			test.Errorf("%s: 入れ替えが終わったかは %v のはずが %v、%v でした", name, wantRolledOut, rolledOut, err)
		}
	}
	expect("Deployment が無い", false, false)
	if err := client.ApplyWorkload(test.Context(), workload, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	expect("作った直後(controller がまだ見ていない)", true, false)

	deployment, err := api.Get(test.Context(), workload.Name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	count := int32(workload.Count)
	deployment.Status.ObservedGeneration = deployment.Generation
	deployment.Status.Replicas, deployment.Status.UpdatedReplicas, deployment.Status.AvailableReplicas = count, count, count
	update := func() {
		test.Helper()
		if err := clientset.Tracker().Update(appsGVR(), deployment, workload.Namespace()); err != nil {
			test.Fatal(err)
		}
	}
	update()
	expect("全台が使える", false, true)
	deployment.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Reason: "ReplicaSetUpdated"}}
	deployment.Status.AvailableReplicas = 0
	update()
	expect("置き換えた後の、入れ替えの途中", true, false)
	deployment.Status.Conditions[0].Reason = "NewReplicaSetAvailable"
	update()
	expect("入れ替えの後に、Pod が落ちているだけ", false, false)
	deployment.Generation = deployment.Status.ObservedGeneration + 1
	update()
	expect("controller が、まだ置き換えを見ていない", true, false)
	deployment.Generation, deployment.Status.AvailableReplicas = deployment.Status.ObservedGeneration, count
	deployment.Annotations[sharedmodel.AnnotationManifestHash] = "old"
	update()
	expect("前の作り方", true, false)
	delete(deployment.Annotations, sharedmodel.AnnotationManifestHash)
	update()
	expect("作っている途中(ハッシュが無い)", false, false)
	deployment.Labels[sharedmodel.LabelWorkloadID] = "other"
	update()
	if _, err := client.Outdated(test.Context(), workload); !errors.Is(err, ErrNotOwned) {
		test.Errorf("別の Workload のものなら ErrNotOwned のはずが %v でした", err)
	}
}
