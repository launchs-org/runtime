package e2e

import (
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// getDeployment は、Tenant の namespace の Deployment を読む。
func getDeployment(test *testing.T, tenantID, name string) *appsv1.Deployment {
	test.Helper()
	deployment, err := env.kube.AppsV1().Deployments("t-"+tenantID).Get(test.Context(), name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return deployment
}

// stopUntilCleanup は、サービスを止める。どこで失敗しても、テストの終わりに戻す(ほかのテストに影響させないため)。
func stopUntilCleanup(test *testing.T, container string) {
	test.Helper()
	test.Cleanup(func() { dockerRun(test, "start", container) })
	dockerRun(test, "stop", container)
}

// TestDowntime_CatchesUp は、reconciler と watcher を止めている間に変わったものに、再開した後で追いつくことを確かめる。
// 実行基盤を止めるので、並べて動かさない。
func TestDowntime_CatchesUp(test *testing.T) {
	owner := createReadyTenant(test, "e2e-downtime", nil)
	existing := createWorkload(test, owner.ID, workloadBody("existing", 1, nil))
	waitRunning(test, existing.ID, 1)

	stopUntilCleanup(test, env.reconciler)
	created := createWorkload(test, owner.ID, workloadBody("created", 1, nil))
	if _, err := env.kube.AppsV1().Deployments("t-"+owner.ID).Get(test.Context(), "created", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		test.Errorf("reconciler が止まっている間は作られないはずが %v でした", err)
	}
	stopUntilCleanup(test, env.watcher)
	dockerRun(test, "start", env.reconciler)
	eventually(test, 90*time.Second, "再開した reconciler が Workload を作ること", func() (bool, string, error) {
		deployment, err := env.kube.AppsV1().Deployments("t-"+owner.ID).Get(test.Context(), "created", metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return false, "まだありません", nil
		}
		return err == nil && deployment.Status.AvailableReplicas == 1, "まだ使えません", err
	})
	if current := getWorkload(test, created.ID); current.Status == "running" {
		test.Error("watcher が止まっている間は、状態が running にならないはずです")
	}
	dockerRun(test, "start", env.watcher)
	waitRunning(test, created.ID, 1)
	waitRunning(test, existing.ID, 1)
}

// TestDowntime_ManifestMigration は、作り方の変わった(注釈のハッシュが違う)Workload だけが、移行で置き換わることを確かめる。
// 実行基盤を止めるので、並べて動かさない。
func TestDowntime_ManifestMigration(test *testing.T) {
	owner := createReadyTenant(test, "e2e-migration", nil)
	outdated := createWorkload(test, owner.ID, workloadBody("outdated", 1, nil))
	current := createWorkload(test, owner.ID, workloadBody("current", 1, nil))
	waitRunning(test, outdated.ID, 1)
	waitRunning(test, current.ID, 1)
	const hashKey, extraKey = "launchs.org/manifest-hash", "example.com/old-manifest"

	stopUntilCleanup(test, env.reconciler)
	stopUntilCleanup(test, env.watcher)
	before := getDeployment(test, owner.ID, "outdated")
	hash, untouched := before.Annotations[hashKey], getDeployment(test, owner.ID, "current").Generation
	// 前の作り方で作られたことにする(ハッシュが違い、Pod のひな形に、今は付けない注釈がある)
	before.Annotations[hashKey] = "old"
	before.Spec.Template.Annotations[extraKey] = "true"
	if _, err := env.kube.AppsV1().Deployments("t-"+owner.ID).Update(test.Context(), before, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	// 終わったコンテナをもう一度動かし、終わるまで待つ。失敗(終了コードが 0 でない)なら dockerRun が止める
	dockerRun(test, "start", "--attach", env.migration)

	after := getDeployment(test, owner.ID, "outdated")
	if _, left := after.Spec.Template.Annotations[extraKey]; left || after.Annotations[hashKey] != hash {
		test.Errorf("今の作り方に置き換わるはずが %v、%v でした", after.Annotations, after.Spec.Template.Annotations)
	}
	if after.Status.ObservedGeneration != after.Generation || after.Status.UpdatedReplicas != 1 || after.Status.Replicas != 1 || after.Status.AvailableReplicas != 1 {
		test.Errorf("入れ替えが終わるまで待つはずが %+v でした", after.Status)
	}
	if generation := getDeployment(test, owner.ID, "current").Generation; generation != untouched {
		test.Errorf("変わっていない Workload は置き換えないはずが、世代が %d から %d になりました", untouched, generation)
	}
}
