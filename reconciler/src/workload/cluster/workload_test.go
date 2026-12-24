package cluster

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
)

// newWorkloadClient は、本物の API サーバーに近い動きをする偽物につないだ Client を返す。
// 本物は、作るときに UID と resourceVersion を付け、更新のとき resourceVersion が古ければ Conflict にし、
// spec が変わると世代(generation)を進める。偽物は何もしないので、置き換えが resourceVersion を守っているかを
// 確かめられるよう、同じ動きを足す。
func newWorkloadClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	client, clientset := newTestClient(objects...)
	clientset.PrependReactor("create", "deployments", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if deployment, ok := action.(clienttesting.CreateAction).GetObject().(*appsv1.Deployment); ok {
			deployment.UID = testUID
			deployment.ResourceVersion = "1"
		}
		return false, nil, nil
	})
	clientset.PrependReactor("update", "deployments", func(action clienttesting.Action) (bool, runtime.Object, error) {
		updated := action.(clienttesting.UpdateAction).GetObject().(*appsv1.Deployment)
		stored, err := clientset.Tracker().Get(action.GetResource(), updated.Namespace, updated.Name)
		if err != nil {
			return true, nil, err
		}
		current := stored.(*appsv1.Deployment)
		if current.ResourceVersion != updated.ResourceVersion {
			return true, nil, apierrors.NewConflict(schema.GroupResource{Group: "apps", Resource: "deployments"}, updated.Name, errors.New("resourceVersion が古いです"))
		}
		updated.ResourceVersion = nextVersion(current.ResourceVersion)
		updated.Generation = current.Generation
		if !equality.Semantic.DeepEqual(current.Spec, updated.Spec) {
			updated.Generation++
		}
		return false, nil, nil
	})
	return client, clientset
}

// nextVersion は、resourceVersion を 1 進めた値を返す。
func nextVersion(version string) string {
	number, _ := strconv.Atoi(version) // 偽物が付けた数字だけなので、失敗しない
	return strconv.Itoa(number + 1)
}

// changeStatus は、controller が status を書いたときのように、spec を変えずに resourceVersion だけを進める。
// 本物の Deployment は、Pod が準備できるたびに status が更新され、そのたびに resourceVersion が進む。
func changeStatus(test *testing.T, clientset *fake.Clientset, name string, available int32) {
	test.Helper()
	deployment := trackedDeployment(test, clientset, name)
	deployment.Status.AvailableReplicas = available
	// 入れ替えが済んだ姿にする(更新済みも全体も同じ数。世代も見た)。Available だけを変えると、入れ替えの途中になってしまう
	deployment.Status.UpdatedReplicas, deployment.Status.Replicas = available, available
	deployment.Status.ObservedGeneration = deployment.Generation
	deployment.ResourceVersion = nextVersion(deployment.ResourceVersion)
	if err := clientset.Tracker().Update(appsGVR(), deployment, deployment.Namespace); err != nil {
		test.Fatal(err)
	}
}

// recordFinished は、入れ替えが終わった状態で 1 回反映して、終わった版のポートの注釈を記録させ、記録した操作を消す。
// 以降の回で、書き込みが起きるかどうかを、手で変えた内容だけの違いとして確かめるため。
func recordFinished(test *testing.T, client *Client, clientset *fake.Clientset) {
	test.Helper()
	if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	clientset.ClearActions()
}

// trackedDeployment は、偽物の保管庫から、Deployment を直接読む。
// 偽物の reactor の中から clientset を呼ぶと、偽物の中の鍵で止まるので、reactor の中ではこちらを使う。
func trackedDeployment(test *testing.T, clientset *fake.Clientset, name string) *appsv1.Deployment {
	test.Helper()
	stored, err := clientset.Tracker().Get(appsGVR(), fixture.TenantID.Namespace(), name)
	if err != nil {
		test.Fatal(err)
	}
	return stored.(*appsv1.Deployment).DeepCopy()
}

// appsGVR は、Deployment の GroupVersionResource。
func appsGVR() schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
}

// assertNoForbidden は、ConfigMap と Secret を読まず(get、list、watch)、どのものにも patch を使っていないことを確かめる。
// 読む権限を与えない決まりと、更新は update だけの決まり(dev-docs/rbac.md)を守っているかを見る。
func assertNoForbidden(test *testing.T, clientset *fake.Clientset) {
	test.Helper()
	for _, action := range clientset.Actions() {
		resource, verb := action.GetResource().Resource, action.GetVerb()
		if verb == "patch" {
			test.Errorf("patch は使わない決まりです: %s", resource)
		}
		if (resource == "configmaps" || resource == "secrets") && verb != "create" && verb != "delete" {
			test.Errorf("%s は %s しない決まりです(作るか消すだけ)", resource, verb)
		}
	}
}

// writes は、書き込みの操作を「動詞 種類」の並びで返す(actionNames と同じ。比べやすいよう1つの文字列にする)。
func writes(clientset *fake.Clientset) string {
	return strings.Join(fixture.ActionNames(clientset), ",")
}

// getDeployment は、偽物にある Deployment を読む。
func getDeployment(test *testing.T, clientset *fake.Clientset, name string) *appsv1.Deployment {
	test.Helper()
	deployment, err := clientset.AppsV1().Deployments(fixture.TenantID.Namespace()).Get(test.Context(), name, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return deployment
}

// TestClient_ApplyWorkloadCreate は、何も無いところから、作る順番(replicas 0 の Deployment、ConfigMap と Secret、Service、置き換え)になることを確かめる。
func TestClient_ApplyWorkloadCreate(test *testing.T) {
	client, clientset := newWorkloadClient()
	workload := testWorkload()
	if err := client.ApplyWorkload(test.Context(), workload, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	want := "create deployments,create configmaps,create secrets,create services,update deployments"
	if got := writes(clientset); got != want {
		test.Fatalf("作る順番が %s のはずが %s でした", want, got)
	}
	assertNoForbidden(test, clientset)

	// 最初に作った Deployment は replicas 0 で、ハッシュの注釈が無い(途中で落ちたと分かる印)
	first := clientset.Actions()[1].(clienttesting.CreateAction).GetObject().(*appsv1.Deployment)
	if *first.Spec.Replicas != 0 || first.Annotations[sharedmodel.AnnotationManifestHash] != "" {
		test.Errorf("replicas 0 でハッシュ無しのはずが %d、%v でした", *first.Spec.Replicas, first.Annotations)
	}
	// ConfigMap と Secret の持ち主は、作った Deployment(UID 付き)
	configMap, err := clientset.CoreV1().ConfigMaps(workload.Namespace()).Get(test.Context(), "web-v1-deadbeef-0f1e2d3c", metav1.GetOptions{})
	if err != nil || len(configMap.OwnerReferences) != 1 || configMap.OwnerReferences[0].UID != testUID || !*configMap.OwnerReferences[0].BlockOwnerDeletion {
		test.Errorf("Deployment を持ち主にするはずが %+v、%v でした", configMap.OwnerReferences, err)
	}
	// 最後は、あるべき姿(count 台、ハッシュ付き)
	final := getDeployment(test, clientset, "web")
	if *final.Spec.Replicas != 2 || final.Annotations[sharedmodel.AnnotationManifestHash] == "" {
		test.Errorf("replicas 2 でハッシュ付きのはずが %d、%v でした", *final.Spec.Replicas, final.Annotations)
	}
}

// TestClient_ApplyWorkloadIdempotent は、同じ入力なら2回目は何も書かない(ConfigMap と Secret を作り直そうとしない)ことを確かめる。
func TestClient_ApplyWorkloadIdempotent(test *testing.T) {
	client, clientset := newWorkloadClient()
	for range 3 {
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		// Pod が準備できて、台数がそろった状態にする(そろうまでは、ConfigMap と Secret を毎回作ろうとする)
		changeStatus(test, clientset, "web", 2)
	}
	// 最初の 5 つに、入れ替えが終わったのを見たときの注釈の更新が 1 回だけ(その後は何も書かない)
	if got := writes(clientset); got != "create deployments,create configmaps,create secrets,create services,update deployments,update deployments" {
		test.Errorf("書き込みは最初の 5 つと注釈の更新 1 回だけのはずが %v でした", fixture.ActionNames(clientset))
	}
	assertNoForbidden(test, clientset)
}

// TestClient_ApplyWorkloadResume は、途中で落ちた後(replicas 0、ハッシュ無しの Deployment だけがある)の次の回で、続きができることを確かめる。
func TestClient_ApplyWorkloadResume(test *testing.T) {
	workload := testWorkload()
	half := deploymentManifest(workload, "", 0, "")
	half.UID = testUID
	client, clientset := newWorkloadClient(half)

	if err := client.ApplyWorkload(test.Context(), workload, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	// Deployment は作り直さず、続きの ConfigMap と Secret と Service と置き換えをする
	want := "create configmaps,create secrets,create services,update deployments"
	if got := writes(clientset); got != want {
		test.Errorf("続きから %s のはずが %s でした", want, got)
	}
	if final := getDeployment(test, clientset, "web"); *final.Spec.Replicas != 2 || final.Annotations[sharedmodel.AnnotationManifestHash] == "" {
		test.Errorf("あるべき姿に置き換わるはずが %d、%v でした", *final.Spec.Replicas, final.Annotations)
	}
}

// TestClient_ApplyWorkloadResumeStopped は、count 0 の Workload でも、ハッシュが無い Deployment を完成させる(replicas が同じでも、反映済みとみなさない)ことを確かめる。
func TestClient_ApplyWorkloadResumeStopped(test *testing.T) {
	workload := testWorkload()
	workload.Count = 0
	half := deploymentManifest(workload, "", 0, "")
	half.UID = testUID
	client, clientset := newWorkloadClient(half)

	if err := client.ApplyWorkload(test.Context(), workload, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if got := writes(clientset); got != "create services,update deployments" {
		test.Errorf("0 台なので ConfigMap と Secret は作らず(復号もせず)、Service を作ってハッシュ付きに置き換えるはずが %s でした", got)
	}
	if getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationManifestHash] == "" {
		test.Error("ハッシュの注釈が付くはずです")
	}
}

// TestClient_ApplyWorkloadReplace は、台数とハッシュが違うとき(台数の変更と、手で変えられた replicas)に、置き換えて元に戻すことを確かめる。
func TestClient_ApplyWorkloadReplace(test *testing.T) {
	test.Run("count が変わると、先に ConfigMap と Secret を作ってから置き換える(同じ版なら AlreadyExists で続く)", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		scaled := testWorkload()
		scaled.Count = 5
		if err := client.ApplyWorkload(test.Context(), scaled, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if got := writes(clientset); got != "create configmaps,create secrets,update deployments" {
			test.Errorf("ConfigMap と Secret の作成の後に置き換えるはずが %s でした", got)
		}
		if *getDeployment(test, clientset, "web").Spec.Replicas != 5 {
			test.Error("replicas が 5 になるはずです")
		}
		assertNoForbidden(test, clientset)
	})
	test.Run("kubectl scale で replicas を変えられても、戻す", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		tampered := getDeployment(test, clientset, "web")
		five := int32(5)
		tampered.Spec.Replicas = &five // ハッシュの注釈はそのまま
		if _, err := clientset.AppsV1().Deployments(tampered.Namespace).Update(test.Context(), tampered, metav1.UpdateOptions{}); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if *getDeployment(test, clientset, "web").Spec.Replicas != 2 {
			test.Error("replicas が 2 に戻るはずです")
		}
	})
}

// TestClient_ApplyWorkloadErrors は、失敗の扱い(Conflict、AlreadyExists、作る前の確認、持ち主の違うもの)を確かめる。
func TestClient_ApplyWorkloadErrors(test *testing.T) {
	test.Run("置き換えが Conflict で失敗したら、上書きせずにエラーを返す(次の回でやり直す)", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		clientset.PrependReactor("update", "deployments", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "deployments"}, "web", errors.New("古い版です"))
		})
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); !apierrors.IsConflict(err) {
			test.Fatalf("Conflict を返すはずが %v でした", err)
		}
		updates := 0
		for _, name := range fixture.ActionNames(clientset) {
			if name == "update deployments" {
				updates++
			}
		}
		if updates != 1 {
			test.Errorf("やり直さず update は 1 回だけのはずが %d 回でした", updates)
		}
	})
	test.Run("ConfigMap と Secret が AlreadyExists でも、続けて置き換える", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		for _, resource := range []string{"configmaps", "secrets"} {
			clientset.PrependReactor("create", resource, func(clienttesting.Action) (bool, runtime.Object, error) {
				return true, nil, apierrors.NewAlreadyExists(schema.GroupResource{Resource: resource}, "web-v1-deadbeef-0f1e2d3c")
			})
		}
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatalf("AlreadyExists は作ってあるとみなすはずが %v でした", err)
		}
		if final := getDeployment(test, clientset, "web"); *final.Spec.Replicas != 2 {
			test.Error("続けて置き換えるはずです")
		}
	})
	test.Run("作る前の確認が false なら、何も作らない。失敗なら、作らずにエラー", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.Guard(false, nil))
		if err != nil || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("何も作らないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
		err = client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.Guard(true, errors.New("DB に届きません")))
		if err == nil || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("エラーで何も作らないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
}

// TestClient_ApplyWorkloadReplaceGuard は、置き換える直前に、判断に使った行のままかを確かめることを確かめる。
func TestClient_ApplyWorkloadReplaceGuard(test *testing.T) {
	test.Run("既にある Deployment は、置き換える直前に確認し、false なら置き換えず(失敗でもなく)終える", func(test *testing.T) {
		existing := deploymentManifest(testWorkload(), "", 0, "")
		client, clientset := newWorkloadClient(existing)
		calls := 0
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, func(context.Context) (bool, error) { calls++; return false, nil })
		if err != nil || calls != 1 || slices.Contains(fixture.ActionNames(clientset), "update deployments") {
			test.Errorf("1回確認して置き換えないはずが %v、%d 回、%v でした", err, calls, fixture.ActionNames(clientset))
		}
	})
	test.Run("置き換える直前の確認が失敗したら、置き換えずにエラー", func(test *testing.T) {
		existing := deploymentManifest(testWorkload(), "", 0, "")
		client, clientset := newWorkloadClient(existing)
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.Guard(true, errors.New("DB に届きません")))
		if err == nil || slices.Contains(fixture.ActionNames(clientset), "update deployments") {
			test.Errorf("エラーで置き換えないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
}

// TestClient_ApplyWorkloadForeign は、同じ名前でも workload-id の違うものには触らず、失敗を返すことを確かめる。
func TestClient_ApplyWorkloadForeign(test *testing.T) {
	foreignLabels := map[string]string{sharedmodel.LabelManagedBy: "runner", sharedmodel.LabelWorkloadID: "someone-else"}
	test.Run("Deployment", func(test *testing.T) {
		foreign := deploymentManifest(testWorkload(), "", 1, "")
		foreign.Labels = foreignLabels
		client, clientset := newWorkloadClient(foreign)
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); !errors.Is(err, ErrNotOwned) || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("ErrNotOwned で何も書かないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
	test.Run("Service", func(test *testing.T) {
		foreign := serviceManifest(testWorkload(), testOwner())
		foreign.Labels = foreignLabels
		client, clientset := newWorkloadClient(foreign)
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted)
		if !errors.Is(err, ErrNotOwned) {
			test.Fatalf("ErrNotOwned のはずが %v でした", err)
		}
		if slices.Contains(fixture.ActionNames(clientset), "update services") || slices.Contains(fixture.ActionNames(clientset), "update deployments") {
			test.Errorf("Service に触れず、Deployment も置き換えないはずが %v でした", fixture.ActionNames(clientset))
		}
	})
	test.Run("消している途中の Deployment には作り直さずエラー", func(test *testing.T) {
		terminating := deploymentManifest(testWorkload(), "", 0, "")
		now := metav1.Now()
		terminating.DeletionTimestamp = &now
		client, clientset := newWorkloadClient(terminating)
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); !errors.Is(err, ErrWorkloadTerminating) || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("ErrWorkloadTerminating で何も書かないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
}

// TestClient_ApplyWorkloadService は、Service の中身が違えば update で直し、Kubernetes が埋める項目では更新しないことを確かめる。
func TestClient_ApplyWorkloadService(test *testing.T) {
	test.Run("ポートが違えば update で直す", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		changeStatus(test, clientset, "web", 2)
		recordFinished(test, client, clientset)
		api := clientset.CoreV1().Services(fixture.TenantID.Namespace())
		service, err := api.Get(test.Context(), "web", metav1.GetOptions{})
		if err != nil {
			test.Fatal(err)
		}
		service.Spec.Ports[0].Port = 8080
		if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if got := writes(clientset); got != "update services" {
			test.Fatalf("Service の update だけのはずが %s でした", got)
		}
		if fixed, _ := api.Get(test.Context(), "web", metav1.GetOptions{}); fixed.Spec.Ports[0].Port != 80 {
			test.Error("ポートが 80 に戻るはずです")
		}
	})
	test.Run("Kubernetes が埋める項目(clusterIP など)があっても、更新しない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		changeStatus(test, clientset, "web", 2)
		recordFinished(test, client, clientset)
		api := clientset.CoreV1().Services(fixture.TenantID.Namespace())
		service, _ := api.Get(test.Context(), "web", metav1.GetOptions{})
		service.Spec.ClusterIP, service.Spec.ClusterIPs = "10.43.1.2", []string{"10.43.1.2"}
		service.Spec.SessionAffinity = corev1.ServiceAffinityNone
		if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if got := writes(clientset); got != "" {
			test.Errorf("何も書かないはずが %s でした", got)
		}
	})
	test.Run("ポートが無ければ Service を作らない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		workload := testWorkload()
		workload.Spec.Ports = nil
		if err := client.ApplyWorkload(test.Context(), workload, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if slices.Contains(fixture.ActionNames(clientset), "create services") {
			test.Error("Service を作らないはずです")
		}
	})
}

// TestClient_DeleteWorkload は、Foreground で、UID を条件に消すことと、無ければ何もしないこと、持ち主が違えば消さないことを確かめる。
func TestClient_DeleteWorkload(test *testing.T) {
	ref := testWorkload().Ref()
	test.Run("Foreground で、読んだ UID を条件にして消す", func(test *testing.T) {
		existing := deploymentManifest(testWorkload(), "", 2, "")
		existing.UID = testUID
		client, clientset := newWorkloadClient(existing)
		if err := client.DeleteWorkload(test.Context(), ref); err != nil {
			test.Fatal(err)
		}
		var options metav1.DeleteOptions
		for _, action := range clientset.Actions() {
			if deletion, ok := action.(clienttesting.DeleteAction); ok {
				options = deletion.GetDeleteOptions()
			}
		}
		if options.PropagationPolicy == nil || *options.PropagationPolicy != metav1.DeletePropagationForeground ||
			options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != testUID {
			test.Errorf("Foreground で UID を条件にするはずが %+v でした", options)
		}
		assertNoForbidden(test, clientset)
	})
	test.Run("無ければ何もしない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.DeleteWorkload(test.Context(), ref); err != nil || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("何もしないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
	test.Run("消している途中なら、もう一度消さない", func(test *testing.T) {
		terminating := deploymentManifest(testWorkload(), "", 2, "")
		now := metav1.Now()
		terminating.DeletionTimestamp = &now
		client, clientset := newWorkloadClient(terminating)
		if err := client.DeleteWorkload(test.Context(), ref); err != nil || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("何もしないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
	test.Run("workload-id が違うものは消さない", func(test *testing.T) {
		foreign := deploymentManifest(testWorkload(), "", 2, "")
		foreign.Labels[sharedmodel.LabelWorkloadID] = "someone-else"
		client, clientset := newWorkloadClient(foreign)
		if err := client.DeleteWorkload(test.Context(), ref); !errors.Is(err, ErrNotOwned) || len(fixture.ActionNames(clientset)) != 0 {
			test.Errorf("ErrNotOwned で何も消さないはずが %v、%v でした", err, fixture.ActionNames(clientset))
		}
	})
}

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return NewClient(kube.NewClientFromClientset(clientset, "https://test"), ""), clientset
}
