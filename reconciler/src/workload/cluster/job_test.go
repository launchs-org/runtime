package cluster

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"
	"github.com/launchs-org/reconciler/base/rule"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/launchs-org/reconciler/workload/model"
)

// testJob は、job の Workload(台数もポートも確認も無い)。
func testJob() model.Workload {
	workload := testWorkload()
	workload.Name, workload.Count, workload.RestartGeneration = "migrate", 0, 0
	workload.Spec.Ports, workload.Spec.Readiness, workload.Spec.Liveness = nil, nil, nil
	workload.Spec.DeployTimeoutSeconds, workload.Spec.Retries, workload.Spec.TimeoutSeconds = 0, 2, 600
	return workload
}

// newJobClient は、作った Job に UID を付ける偽物のクライアント。
func newJobClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	client, clientset := newTestClient(objects...)
	clientset.PrependReactor("create", "jobs", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if job, ok := action.(clienttesting.CreateAction).GetObject().(*batchv1.Job); ok {
			job.UID = testUID
		}
		return false, nil, nil
	})
	return client, clientset
}

// starting は、作る前は続けてよく、始めるときは start の答えを返す guards。
func starting(start rule.CreateGuard) model.JobGuards {
	return model.JobGuards{Wanted: fixture.AlwaysWanted, Start: start}
}

// getJob は、偽物の Job を読む。
func getJob(test *testing.T, clientset *fake.Clientset) *batchv1.Job {
	test.Helper()
	job, err := clientset.BatchV1().Jobs(testJob().Namespace()).Get(test.Context(), "migrate", metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return job
}

// TestJobManifest_Golden は、Job の形(止めた状態、やり直し、時間の上限、隔離の設定)を確かめる。
func TestJobManifest_Golden(test *testing.T) {
	manifest := jobManifest(testJob(), "gvisor")
	spec := manifest.Spec
	if !*spec.Suspend || *spec.BackoffLimit != 2 || *spec.ActiveDeadlineSeconds != 600 || *spec.Completions != 1 || *spec.Parallelism != 1 {
		test.Errorf("Job の形が違います: %+v", spec)
	}
	pod := spec.Template.Spec
	if pod.RestartPolicy != corev1.RestartPolicyNever || *pod.AutomountServiceAccountToken || *pod.RuntimeClassName != "gvisor" || len(pod.Containers[0].Ports) != 0 {
		test.Errorf("Pod のひな形が違います: %+v", pod)
	}
	fixture.AssertGolden(test, "job", manifest)
}

// TestClient_ApplyJob は、作る順番(止めて作る、設定、始めた記録、動かす)と、途中から続けることを確かめる。
func TestClient_ApplyJob(test *testing.T) {
	client, clientset := newJobClient()
	var order []string
	mark := func(context.Context) (bool, error) {
		order = fixture.ActionNames(clientset)
		return true, nil
	}
	if err := client.ApplyJob(test.Context(), testJob(), false, testOpen, starting(mark)); err != nil {
		test.Fatal(err)
	}
	// 同じ名前の残りを消してから作る
	want := []string{"create jobs", "delete configmaps", "delete secrets", "delete secrets", "create configmaps", "create secrets"}
	if !slices.Equal(order, want) {
		test.Fatalf("始めた記録の前に %v のはずが %v でした", want, order)
	}
	job := getJob(test, clientset)
	if *job.Spec.Suspend {
		test.Fatal("動かすはずが、止まったままです")
	}
	configMap, err := clientset.CoreV1().ConfigMaps(job.Namespace).Get(test.Context(), jobConfigName(testJob()), metav1.GetOptions{})
	if err != nil || configMap.OwnerReferences[0].Kind != "Job" || configMap.OwnerReferences[0].UID != testUID {
		test.Fatalf("Job を持ち主にした ConfigMap のはずが %+v、%v でした", configMap, err)
	}

	// 動いている Job には何もしない
	before := len(fixture.ActionNames(clientset))
	if err := client.ApplyJob(test.Context(), testJob(), true, testOpen, starting(fixture.Guard(false, errors.New("呼ばれないはず")))); err != nil || len(fixture.ActionNames(clientset)) != before {
		test.Errorf("何も書かないはずが %v、%v でした", fixture.ActionNames(clientset)[before:], err)
	}
}

// TestClient_ApplyJobGuards は、始めた後に Job が無い場合、始めてはいけない場合、他のものがある場合を確かめる。
func TestClient_ApplyJobGuards(test *testing.T) {
	client, clientset := newJobClient()
	if err := client.ApplyJob(test.Context(), testJob(), true, testOpen, starting(fixture.AlwaysWanted)); err != nil || len(fixture.ActionNames(clientset)) != 0 {
		test.Errorf("始めた後に Job が無ければ、作らないはずが %v、%v でした", fixture.ActionNames(clientset), err)
	}
	gone := model.JobGuards{Wanted: fixture.Guard(false, nil), Start: fixture.AlwaysWanted}
	if err := client.ApplyJob(test.Context(), testJob(), false, testOpen, gone); err != nil || len(fixture.ActionNames(clientset)) != 0 {
		test.Errorf("行が消えていれば、何も作らないはずが %v、%v でした", fixture.ActionNames(clientset), err)
	}
	failure := errors.New("DB の失敗")
	if err := client.ApplyJob(test.Context(), testJob(), false, testOpen, starting(fixture.Guard(false, failure))); !errors.Is(err, failure) || !*getJob(test, clientset).Spec.Suspend {
		test.Errorf("記録に失敗したら止めたままのはずが %v でした", err)
	}
	// 途中で落ちた所から続ける
	if err := client.ApplyJob(test.Context(), testJob(), true, testOpen, starting(fixture.AlwaysWanted)); err != nil || *getJob(test, clientset).Spec.Suspend {
		test.Errorf("止まっている Job は続きから動かすはずが %v でした", err)
	}

	// 始める直前に消されたら、作った Job を消す(行が無いと、誰も消さないため)
	client, clientset = newJobClient()
	if err := client.ApplyJob(test.Context(), testJob(), false, testOpen, starting(fixture.Guard(false, nil))); err != nil {
		test.Fatal(err)
	}
	if _, err := clientset.BatchV1().Jobs(testJob().Namespace()).Get(test.Context(), "migrate", metav1.GetOptions{}); err == nil {
		test.Error("Job が残っています")
	}

	foreign := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "migrate", Namespace: testJob().Namespace()}, Spec: batchv1.JobSpec{Suspend: ptr.To(true)}}
	client, clientset = newJobClient(foreign)
	if err := client.ApplyJob(test.Context(), testJob(), false, testOpen, starting(fixture.AlwaysWanted)); !errors.Is(err, ErrNotOwned) {
		test.Errorf("ErrNotOwned のはずが %v でした", err)
	}
	if gone, err := client.DeleteJob(test.Context(), testJob().Ref()); gone || !errors.Is(err, ErrNotOwned) || len(fixture.ActionNames(clientset)) != 0 {
		test.Errorf("他のものは消さないはずが %v、%v でした", gone, err)
	}
}

// TestClient_DeleteJob は、消すことと、もう無いときに true を返すことを確かめる。
func TestClient_DeleteJob(test *testing.T) {
	client, clientset := newJobClient()
	if gone, err := client.DeleteJob(test.Context(), testJob().Ref()); !gone || err != nil {
		test.Fatalf("無ければ true のはずが %v、%v でした", gone, err)
	}
	if err := client.ApplyJob(test.Context(), testJob(), false, testOpen, starting(fixture.AlwaysWanted)); err != nil {
		test.Fatal(err)
	}
	if gone, err := client.DeleteJob(test.Context(), testJob().Ref()); gone || err != nil {
		test.Fatalf("消す指示は false のはずが %v、%v でした", gone, err)
	}
	if _, err := clientset.BatchV1().Jobs(testJob().Namespace()).Get(test.Context(), "migrate", metav1.GetOptions{}); err == nil {
		test.Error("Job が残っています")
	}
}
