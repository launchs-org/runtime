package cluster

import (
	"errors"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"

	sharedmodel "github.com/launchs-org/shared/model"
)

// onceBefore は、指定した書き込みの直前に、1回だけ処理を挟む(読んだ後に他から変えられる場面を作る)。
func onceBefore(clientset interface {
	PrependReactor(verb, resource string, reaction clienttesting.ReactionFunc)
}, verb, resource string, hook func()) {
	done := false
	clientset.PrependReactor(verb, resource, func(clienttesting.Action) (bool, runtime.Object, error) {
		if !done {
			done = true
			hook()
		}
		return false, nil, nil
	})
}

// TestClient_ApplyWorkloadReplaceVersion は、置き換えが読み直した resourceVersion を持ち、他の変更と競ったときの扱いを確かめる。
func TestClient_ApplyWorkloadReplaceVersion(test *testing.T) {
	test.Run("置き換えには、読み直した resourceVersion が付く", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		var sent string
		for _, action := range clientset.Actions() {
			if update, ok := action.(clienttesting.UpdateAction); ok && update.GetResource().Resource == "deployments" {
				sent = update.GetObject().(*appsv1.Deployment).ResourceVersion
			}
		}
		if sent != "1" {
			test.Errorf("読んだ resourceVersion(1)のはずが %q でした", sent)
		}
	})
	test.Run("status だけの更新で resourceVersion が進んでも、同じ回で置き換えられる", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		// ConfigMap と Secret と Service を作る間に、controller が status を書く
		onceBefore(clientset, "create", "services", func() { changeStatus(test, clientset, "web", 0) })
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatalf("読み直すので成功するはずが %v でした", err)
		}
		if final := getDeployment(test, clientset, "web"); *final.Spec.Replicas != 2 || final.Annotations[sharedmodel.AnnotationManifestHash] == "" {
			test.Error("置き換わっているはずです")
		}
	})
	test.Run("読み直した後に他から変えられたら、Conflict で失敗し、上書きしない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		onceBefore(clientset, "update", "deployments", func() { changeStatus(test, clientset, "web", 0) })
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted)
		if !apierrors.IsConflict(err) {
			test.Fatalf("Conflict のはずが %v でした", err)
		}
		if getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationManifestHash] != "" {
			test.Error("上書きされていないはずです")
		}
	})
}

// TestClient_ApplyWorkloadReplaceIdentity は、判断の後で Deployment が作り直された、または spec を変えられたとき、置き換えないことを確かめる。
func TestClient_ApplyWorkloadReplaceIdentity(test *testing.T) {
	test.Run("判断の後に spec が変えられたら(世代が違う)置き換えない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		onceBefore(clientset, "create", "services", func() {
			deployment := trackedDeployment(test, clientset, "web")
			count := int32(7)
			deployment.Spec.Replicas = &count
			deployment.Generation++
			deployment.ResourceVersion = nextVersion(deployment.ResourceVersion)
			if err := clientset.Tracker().Update(appsGVR(), deployment, deployment.Namespace); err != nil {
				test.Fatal(err)
			}
		})
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted)
		if !errors.Is(err, ErrDeploymentChanged) {
			test.Fatalf("ErrDeploymentChanged のはずが %v でした", err)
		}
		if *getDeployment(test, clientset, "web").Spec.Replicas != 7 {
			test.Error("他から変えられた内容を上書きしないはずです")
		}
	})
	test.Run("判断の後に Deployment が作り直されたら(UID が違う)置き換えない", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		onceBefore(clientset, "create", "services", func() {
			deployment := trackedDeployment(test, clientset, "web")
			deployment.UID = "11111111-0000-4000-8000-000000000000"
			deployment.ResourceVersion = nextVersion(deployment.ResourceVersion)
			if err := clientset.Tracker().Update(appsGVR(), deployment, deployment.Namespace); err != nil {
				test.Fatal(err)
			}
		})
		err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted)
		if !errors.Is(err, ErrDeploymentChanged) || getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationManifestHash] != "" {
			test.Errorf("置き換えずに ErrDeploymentChanged のはずが %v でした", err)
		}
	})
	test.Run("作った直後の置き換えは、作成の応答の UID と世代で確かめる(同じ回で通る)", func(test *testing.T) {
		client, _ := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
	})
}

// TestClient_ApplyWorkloadConfigFailure は、ConfigMap か Secret の作成に失敗したら、置き換えずに止まり、次の回で完了することを確かめる。
func TestClient_ApplyWorkloadConfigFailure(test *testing.T) {
	for _, resource := range []string{"configmaps", "secrets"} {
		test.Run(resource+"の作成に失敗したら置き換えず、次の回で完了する", func(test *testing.T) {
			client, clientset := newWorkloadClient()
			failing := true
			clientset.PrependReactor("create", resource, func(clienttesting.Action) (bool, runtime.Object, error) {
				if failing {
					return true, nil, apierrors.NewInternalError(errors.New("一時的な失敗"))
				}
				return false, nil, nil
			})
			if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err == nil {
				test.Fatal("失敗するはずです")
			}
			if hash := getDeployment(test, clientset, "web").Annotations[sharedmodel.AnnotationManifestHash]; hash != "" {
				test.Fatalf("置き換えないはずが、ハッシュ %s が付いています", hash)
			}
			failing = false
			if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
				test.Fatalf("次の回で完了するはずが %v でした", err)
			}
			if final := getDeployment(test, clientset, "web"); *final.Spec.Replicas != 2 || final.Annotations[sharedmodel.AnnotationManifestHash] == "" {
				test.Error("あるべき姿になるはずです")
			}
		})
	}
}

// TestClient_ApplyWorkloadRuntimeClass は、Client に渡した RuntimeClass が、作る Deployment と置き換える Deployment の両方に入ることを確かめる。
func TestClient_ApplyWorkloadRuntimeClass(test *testing.T) {
	client, clientset := newWorkloadClient()
	client.runtimeClass = "gvisor"
	if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	for _, action := range clientset.Actions() {
		if action.GetResource().Resource != "deployments" || (action.GetVerb() != "create" && action.GetVerb() != "update") {
			continue
		}
		// 作成と更新は、どちらも対象の物を GetObject で返す
		deployment := action.(clienttesting.CreateAction).GetObject().(*appsv1.Deployment)
		if class := deployment.Spec.Template.Spec.RuntimeClassName; class == nil || *class != "gvisor" {
			test.Errorf("%s の RuntimeClass が gvisor のはずが %v でした", action.GetVerb(), class)
		}
	}
}

// TestClient_ApplyWorkloadReplaceTemplate は、置き換えが Pod のひな形と Service の selector を、あるべき姿にすることを確かめる。
func TestClient_ApplyWorkloadReplaceTemplate(test *testing.T) {
	client, clientset := appliedWorkload(test)
	next := testWorkloadVersion(2)
	next.Spec.ImageDigest = "docker.io/library/nginx@sha256:0000000000000000000000000000000000000000000000000000000000000002"
	if err := client.ApplyWorkload(test.Context(), next, testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	pod := getDeployment(test, clientset, "web").Spec.Template
	if pod.Spec.Containers[0].Image != next.Spec.ImageDigest || pod.Labels[sharedmodel.LabelSpecVersion] != "2" {
		test.Errorf("新しい版のひな形になるはずが %s、%v でした", pod.Spec.Containers[0].Image, pod.Labels)
	}
	if pod.Spec.Containers[0].Env[0].ValueFrom.ConfigMapKeyRef.Name != "web-v2-deadbeef-0f1e2d32" {
		test.Errorf("新しい版の ConfigMap を指すはずが %v でした", pod.Spec.Containers[0].Env[0].ValueFrom)
	}
	if _, err := clientset.CoreV1().ConfigMaps(fixture.TenantID.Namespace()).Get(test.Context(), "web-v2-deadbeef-0f1e2d32", metav1.GetOptions{}); err != nil {
		test.Errorf("新しい版の ConfigMap が作られるはずが %v でした", err)
	}
}

// TestClient_ApplyWorkloadSelectorKept は、置き換えで selector を変えない(変えると Kubernetes が拒むため)ことを確かめる。
func TestClient_ApplyWorkloadSelectorKept(test *testing.T) {
	client, clientset := appliedWorkload(test)
	tamperDeployment(test, clientset, func(deployment *appsv1.Deployment) { deployment.Spec.Paused = true })
	before := getDeployment(test, clientset, "web").Spec.Selector.DeepCopy()
	if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	after := getDeployment(test, clientset, "web").Spec.Selector
	if len(after.MatchLabels) != len(before.MatchLabels) || after.MatchLabels[sharedmodel.LabelWorkloadID] != testWorkloadID() {
		test.Errorf("selector が変わらないはずが %v でした", after)
	}
}

// TestClient_ApplyWorkloadAlreadyExists は、作ろうとした瞬間に同じ名前のものが作られていたとき、持ち主を確かめることを確かめる。
func TestClient_ApplyWorkloadAlreadyExists(test *testing.T) {
	cases := []struct {
		name    string
		labels  map[string]string
		wantErr error
	}{
		{"自分のものなら続ける", nil, nil},
		{"他のものならエラー", map[string]string{sharedmodel.LabelManagedBy: "runner", sharedmodel.LabelWorkloadID: "someone-else"}, ErrNotOwned},
		{"managed-by が無ければエラー", map[string]string{sharedmodel.LabelWorkloadID: testWorkloadID()}, ErrNotOwned},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			client, clientset := newWorkloadClient()
			// 最初の Get では無いと答え、作ろうとすると既にあるものを作ってしまった場面にする
			gets := 0
			clientset.PrependReactor("get", "deployments", func(clienttesting.Action) (bool, runtime.Object, error) {
				gets++
				if gets == 1 {
					return true, nil, apierrors.NewNotFound(appsGVR().GroupResource(), "web")
				}
				return false, nil, nil
			})
			racing := deploymentManifest(testWorkload(), "", 0, "")
			racing.UID, racing.ResourceVersion = testUID, "1"
			if testCase.labels != nil {
				racing.Labels = testCase.labels
			}
			if err := clientset.Tracker().Add(racing); err != nil {
				test.Fatal(err)
			}
			clientset.PrependReactor("create", "deployments", func(clienttesting.Action) (bool, runtime.Object, error) {
				return true, nil, apierrors.NewAlreadyExists(appsGVR().GroupResource(), "web")
			})
			err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted)
			if !errors.Is(err, testCase.wantErr) {
				test.Errorf("%v のはずが %v でした", testCase.wantErr, err)
			}
		})
	}
}
