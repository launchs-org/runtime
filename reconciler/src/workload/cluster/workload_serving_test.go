package cluster

import (
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// servingAnnotation は、Deployment の、古い版のポートの注釈を返す。
func servingAnnotation(test *testing.T, clientset *fake.Clientset) string {
	test.Helper()
	return getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationServingPorts]
}

// failRollout は、新しい版の入れ替えが終わっていない(台数がそろわない)状態にする。
func failRollout(test *testing.T, clientset *fake.Clientset) {
	test.Helper()
	changeStatus(test, clientset, "web", 1)
}

// applyAll は、Workload を順に反映する(失敗はテストの失敗にする)。
func applyAll(test *testing.T, client *Client, workloads ...model.Workload) {
	test.Helper()
	for _, workload := range workloads {
		if err := client.ApplyWorkload(test.Context(), workload, testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
	}
}

// TestClient_ApplyWorkloadServingPorts は、失敗が続いても、最後に入れ替えが終わった版のポートを注釈に持ち続けることを確かめる。
func TestClient_ApplyWorkloadServingPorts(test *testing.T) {
	second := withPorts(model.Port{Name: "web", Number: 8080, Protocol: "http"})
	third := testWorkloadVersion(3)
	third.Spec.Ports = []model.Port{{Name: "web", Number: 9090, Protocol: "http"}}
	fourth := testWorkloadVersion(4)
	fourth.Spec.Ports = []model.Port{{Name: "web", Number: 7070, Protocol: "http"}}
	test.Run("最初に作るときは、注釈は付けず、新しい版のポートだけ", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, testWorkload())
		if got := servingAnnotation(test, clientset); got != "" {
			test.Errorf("古い版が無いので注釈は無いはずが %q でした", got)
		}
		if targets := serviceTargets(test, clientset); len(targets) != 2 {
			test.Errorf("80 と 53 だけのはずが %v でした", targets)
		}
	})
	test.Run("終わった版のポートを注釈に書き、失敗が続いても、その版のポートが残る", func(test *testing.T) {
		client, clientset := rolledOut(test)
		applyAll(test, client, second)
		if got := servingAnnotation(test, clientset); got != "t80,u53" {
			test.Fatalf("終わった版 1 のポートのはずが %q でした", got)
		}
		failRollout(test, clientset) // 版 2 は失敗したまま
		applyAll(test, client, third)
		failRollout(test, clientset) // 版 3 も失敗
		applyAll(test, client, fourth)
		if got := servingAnnotation(test, clientset); got != "t80,u53" {
			test.Errorf("終わっていない版のポートは入れず、版 1 のままのはずが %q でした", got)
		}
		targets := serviceTargets(test, clientset)
		if len(targets) != 3 || targets[7070] != "t7070" || targets[80] != "t80" || targets[53] != "u53" {
			test.Errorf("新しい 7070 と、版 1 の 80 と 53 だけのはずが %v でした", targets)
		}
	})
	test.Run("失敗している間に Service が消えても、新しい版にポートが無くても、終わった版のポートで作り直す", func(test *testing.T) {
		client, clientset := rolledOut(test)
		applyAll(test, client, second)
		failRollout(test, clientset)
		if err := clientset.CoreV1().Services(fixture.TenantID.Namespace()).Delete(test.Context(), "web", metav1.DeleteOptions{}); err != nil {
			test.Fatal(err)
		}
		applyAll(test, client, withPorts())
		targets := serviceTargets(test, clientset)
		if len(targets) != 2 || targets[80] != "t80" || targets[53] != "u53" {
			test.Errorf("版 1 の 80 と 53 で作り直すはずが %v でした", targets)
		}
	})
}

// TestClient_ApplyWorkloadServingCarry は、入れ替えが終わった後、台数だけの変更、壊れた注釈、0 台のときの注釈の扱いを確かめる。
func TestClient_ApplyWorkloadServingCarry(test *testing.T) {
	second := withPorts(model.Port{Name: "web", Number: 8080, Protocol: "http"})
	third := testWorkloadVersion(3)
	third.Spec.Ports = []model.Port{{Name: "web", Number: 9090, Protocol: "http"}}
	test.Run("入れ替えが終わったら、新しい版のポートだけにし、次の置き換えでは、その版のポートを注釈に書く", func(test *testing.T) {
		client, clientset := rolledOut(test)
		applyAll(test, client, second)
		changeStatus(test, clientset, "web", 2)
		applyAll(test, client, second)
		if targets := serviceTargets(test, clientset); len(targets) != 1 || targets[8080] != "t8080" {
			test.Errorf("終わったら 8080 だけのはずが %v でした", targets)
		}
		applyAll(test, client, third)
		if got := servingAnnotation(test, clientset); got != "t8080" {
			test.Errorf("終わった版 2 のポートのはずが %q でした", got)
		}
	})
	test.Run("台数だけを変えても、注釈は変わらない", func(test *testing.T) {
		client, clientset := rolledOut(test)
		applyAll(test, client, second)
		failRollout(test, clientset)
		applyAll(test, client, withCount(second, 1))
		if got := servingAnnotation(test, clientset); got != "t80,u53" {
			test.Errorf("注釈は引き継ぐはずが %q でした", got)
		}
	})
	test.Run("壊れた注釈は無視し、新しい版のポートだけにする", func(test *testing.T) {
		client, clientset := rolledOut(test)
		applyAll(test, client, second)
		failRollout(test, clientset)
		tamperDeployment(test, clientset, func(deployment *appsv1.Deployment) {
			deployment.Annotations[sharedmodel.AnnotationServingPorts] = "t80,x53,t0,t99999,u"
		})
		failRollout(test, clientset)
		applyAll(test, client, withCount(second, 1))
		if targets := serviceTargets(test, clientset); len(targets) != 1 || targets[8080] != "t8080" {
			test.Errorf("壊れた注釈は無視するはずが %v でした", targets)
		}
		if got := servingAnnotation(test, clientset); got != "" {
			test.Errorf("壊れた注釈は書き戻さないはずが %q でした", got)
		}
	})
	test.Run("0 台のまま、ポートを変えるデプロイをしても、古い版のポートは入れ替えが終わった扱いで残る", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, withCount(testWorkload(), 0))
		changeStatus(test, clientset, "web", 0) // controller が 0 台の姿を見た
		applyAll(test, client, withCount(second, 0))
		if got := servingAnnotation(test, clientset); got != "t80,u53" {
			test.Errorf("0 台でも、今の版は終わっているので、そのポートを書くはずが %q でした", got)
		}
		changeStatus(test, clientset, "web", 0)
		applyAll(test, client, withCount(second, 0))
		if targets := serviceTargets(test, clientset); len(targets) != 1 || targets[8080] != "t8080" {
			test.Errorf("0 台は終わっているので、次の回で新しい版だけのはずが %v でした", targets)
		}
	})
}

// TestClient_ApplyWorkloadScaleUpFromZero は、0 台から増やす前に、ConfigMap と Secret を作り、作れなければ台数を増やさないことを確かめる。
func TestClient_ApplyWorkloadScaleUpFromZero(test *testing.T) {
	stopped := withCount(testWorkload(), 0)
	test.Run("0 台で作ってから増やすとき、増やす前に ConfigMap と Secret を作る", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, stopped)
		changeStatus(test, clientset, "web", 0) // controller が 0 台の姿を見た(入れ替えは終わっている)
		if _, err := clientset.CoreV1().ConfigMaps(fixture.TenantID.Namespace()).Get(test.Context(), "web-v1-deadbeef-0f1e2d3c", metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			test.Fatalf("0 台の間は作らないはずが %v でした", err)
		}
		clientset.ClearActions()
		applyAll(test, client, withCount(testWorkload(), 2))
		if got := writes(clientset); got != "create configmaps,create secrets,update deployments" {
			test.Errorf("設定を作ってから台数を増やすはずが %s でした", got)
		}
	})
	test.Run("作れなければ、台数を増やさず、失敗を返す", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, stopped)
		changeStatus(test, clientset, "web", 0)
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), withCount(testWorkload(), 2), failingOpen, fixture.AlwaysWanted); err == nil {
			test.Error("復号の失敗が返るはずです")
		}
		if got := *getDeployment(test, clientset, "web").Spec.Replicas; got != 0 {
			test.Errorf("台数は 0 のままのはずが %d でした", got)
		}
	})
	test.Run("0 台でデプロイしてから増やしても、同じ", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, stopped, withCount(testWorkloadVersion(2), 0))
		changeStatus(test, clientset, "web", 0)
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), withCount(testWorkloadVersion(2), 2), failingOpen, fixture.AlwaysWanted); err == nil {
			test.Error("復号の失敗が返るはずです")
		}
		if got := *getDeployment(test, clientset, "web").Spec.Replicas; got != 0 {
			test.Errorf("台数は 0 のままのはずが %d でした", got)
		}
		applyAll(test, client, withCount(testWorkloadVersion(2), 2))
		if got := *getDeployment(test, clientset, "web").Spec.Replicas; got != 2 {
			test.Errorf("作れたら 2 になるはずが %d でした", got)
		}
	})
}

// TestClient_ApplyWorkloadRecordsServing は、入れ替えが終わったのを見た回に、その版のポートを注釈に、1 版につき 1 回だけ記録することを確かめる。
func TestClient_ApplyWorkloadRecordsServing(test *testing.T) {
	second := withPorts(model.Port{Name: "web", Number: 8080, Protocol: "http"})
	test.Run("終わったのを見たら記録し、spec は変えず(世代は増えず)、次の回からは何も書かない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, testWorkload())
		changeStatus(test, clientset, "web", 2)
		before := getDeployment(test, clientset, "web").Generation
		clientset.ClearActions()
		applyAll(test, client, testWorkload())
		if got := writes(clientset); got != "update deployments" {
			test.Fatalf("注釈の更新 1 回のはずが %s でした", got)
		}
		deployment := getDeployment(test, clientset, "web")
		if deployment.Annotations[sharedmodel.AnnotationServingPorts] != "t80,u53" || deployment.Generation != before {
			test.Errorf("注釈が書かれ、世代は変わらないはずが %v、世代 %d でした", deployment.Annotations, deployment.Generation)
		}
		clientset.ClearActions()
		applyAll(test, client, testWorkload())
		if got := writes(clientset); got != "" {
			test.Errorf("2 回目は何も書かないはずが %s でした", got)
		}
	})
	test.Run("終わった後に、Pod が 1 つ足りなくなっても、Service も注釈も書き換えない", func(test *testing.T) {
		client, clientset := rolledOut(test)
		failRollout(test, clientset)
		clientset.ClearActions()
		applyAll(test, client, testWorkload())
		// 設定を作り直そうとする(作ってあれば AlreadyExists)ことはあるが、Service と Deployment は書き換えない
		if got := writes(clientset); got != "create configmaps,create secrets" {
			test.Errorf("Service と Deployment は書かないはずが %s でした", got)
		}
	})
	test.Run("終わった版の後、Pod が足りない間に次の版が来ても、動いている版のポートが残る", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, testWorkload())
		changeStatus(test, clientset, "web", 2)
		applyAll(test, client, testWorkload()) // 終わったのを見て記録
		failRollout(test, clientset)
		applyAll(test, client, second)
		if targets := serviceTargets(test, clientset); len(targets) != 3 || targets[80] != "t80" || targets[53] != "u53" {
			test.Errorf("記録した版 1 のポートが残るはずが %v でした", targets)
		}
	})
}

// TestClient_ApplyWorkloadRecordsEmptyServing は、ポートの無い版が終わったら、空の注釈で記録することを確かめる。
func TestClient_ApplyWorkloadRecordsEmptyServing(test *testing.T) {
	test.Run("ポートの無い版が終わったら、空の注釈で記録し、前の版のポートを引き継がない", func(test *testing.T) {
		client, clientset := rolledOut(test)
		applyAll(test, client, withPorts())
		changeStatus(test, clientset, "web", 2)
		applyAll(test, client, withPorts())
		value, found := getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationServingPorts]
		if !found || value != "" {
			test.Fatalf("空の値の注釈があるはずが %q、%v でした", value, found)
		}
		third := testWorkloadVersion(3)
		third.Spec.Ports = []model.Port{{Name: "web", Number: 9090, Protocol: "http"}}
		applyAll(test, client, third) // ポートの無い版 2 が終わっている間に、次の版が来る
		value, found = getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationServingPorts]
		if !found || value != "" {
			test.Fatalf("置き換えでも、空の注釈で残るはずが %q、%v でした", value, found)
		}
		failRollout(test, clientset)
		fourth := testWorkloadVersion(4)
		fourth.Spec.Ports = []model.Port{{Name: "web", Number: 7070, Protocol: "http"}}
		applyAll(test, client, fourth)
		if targets := serviceTargets(test, clientset); len(targets) != 1 || targets[7070] != "t7070" {
			test.Errorf("版 2 がポートの無い版なので、7070 だけ(版 1 のポートは出ない)のはずが %v でした", targets)
		}
	})
}

// TestClient_ApplyWorkloadRecordsConflict は、注釈の更新が Conflict でも失敗にしないことを確かめる。
func TestClient_ApplyWorkloadRecordsConflict(test *testing.T) {
	test.Run("注釈の更新が Conflict なら、失敗にせず、次の回にもう一度記録する", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		applyAll(test, client, testWorkload())
		changeStatus(test, clientset, "web", 2)
		clientset.PrependReactor("update", "deployments", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewConflict(schema.GroupResource{Group: "apps", Resource: "deployments"}, "web", errors.New("競合"))
		})
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatalf("Conflict は失敗にしないはずが %v でした", err)
		}
		if got := servingAnnotation(test, clientset); got != "" {
			test.Fatalf("まだ記録されていないはずが %q でした", got)
		}
		clientset.ReactionChain = clientset.ReactionChain[1:]
		applyAll(test, client, testWorkload())
		if got := servingAnnotation(test, clientset); got != "t80,u53" {
			test.Errorf("次の回に記録されるはずが %q でした", got)
		}
	})
}
