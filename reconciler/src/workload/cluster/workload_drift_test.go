package cluster

import (
	"errors"
	"strings"
	"testing"

	"github.com/launchs-org/reconciler/base/fixture"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// appliedWorkload は、Workload を1回反映し、Pod が準備できた状態(台数がそろった)にして返す。
// 以降の回で、書き込みが起きるかどうかを、手で変えた内容だけの違いとして確かめられる。
func appliedWorkload(test *testing.T) (*Client, *fake.Clientset) {
	test.Helper()
	client, clientset := newWorkloadClient()
	if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	changeStatus(test, clientset, "web", 2)
	recordFinished(test, client, clientset)
	return client, clientset
}

// tamperDeployment は、kubectl edit のように、Deployment を手で変える(注釈のハッシュはそのまま)。
func tamperDeployment(test *testing.T, clientset *fake.Clientset, mutate func(deployment *appsv1.Deployment)) {
	test.Helper()
	deployment := getDeployment(test, clientset, "web")
	mutate(deployment)
	if _, err := clientset.AppsV1().Deployments(deployment.Namespace).Update(test.Context(), deployment, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}
	// 手で変えると、世代が進む。Deployment の controller が、それを見た(入れ替えは終わっている)ことにする
	changeStatus(test, clientset, "web", 2)
	clientset.ClearActions()
}

// TestClient_ApplyWorkloadRestoresTamper は、手で変えられた項目を、注釈のハッシュが同じでも元に戻すことを確かめる。
func TestClient_ApplyWorkloadRestoresTamper(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(deployment *appsv1.Deployment)
		check  func(deployment *appsv1.Deployment) bool
	}{
		{"イメージ", func(deployment *appsv1.Deployment) { deployment.Spec.Template.Spec.Containers[0].Image = "evil:latest" },
			func(deployment *appsv1.Deployment) bool {
				return deployment.Spec.Template.Spec.Containers[0].Image == testWorkload().Spec.ImageDigest
			}},
		{"環境変数を足す", func(deployment *appsv1.Deployment) {
			container := &deployment.Spec.Template.Spec.Containers[0]
			container.Env = append(container.Env, corev1.EnvVar{Name: "EVIL", Value: "1"})
		}, func(deployment *appsv1.Deployment) bool {
			return len(deployment.Spec.Template.Spec.Containers[0].Env) == 3
		}},
		{"環境変数の中身を差し替える", func(deployment *appsv1.Deployment) {
			deployment.Spec.Template.Spec.Containers[0].Env[0] = corev1.EnvVar{Name: "PLAIN", Value: "evil"}
		}, func(deployment *appsv1.Deployment) bool {
			return deployment.Spec.Template.Spec.Containers[0].Env[0].ValueFrom != nil
		}},
		{"一時停止(paused)", func(deployment *appsv1.Deployment) { deployment.Spec.Paused = true },
			func(deployment *appsv1.Deployment) bool { return !deployment.Spec.Paused }},
		{"ServiceAccount のトークンを渡す", func(deployment *appsv1.Deployment) {
			enabled := true
			deployment.Spec.Template.Spec.AutomountServiceAccountToken = &enabled
		}, func(deployment *appsv1.Deployment) bool {
			return !*deployment.Spec.Template.Spec.AutomountServiceAccountToken
		}},
		{"ホストのネットワークを使う", func(deployment *appsv1.Deployment) { deployment.Spec.Template.Spec.HostNetwork = true },
			func(deployment *appsv1.Deployment) bool { return !deployment.Spec.Template.Spec.HostNetwork }},
		{"特権コンテナ", func(deployment *appsv1.Deployment) {
			privileged := true
			deployment.Spec.Template.Spec.Containers[0].SecurityContext.Privileged = &privileged
		}, func(deployment *appsv1.Deployment) bool {
			return deployment.Spec.Template.Spec.Containers[0].SecurityContext.Privileged == nil
		}},
		{"NET_RAW を戻す", func(deployment *appsv1.Deployment) {
			deployment.Spec.Template.Spec.Containers[0].SecurityContext.Capabilities = nil
		}, func(deployment *appsv1.Deployment) bool {
			return len(deployment.Spec.Template.Spec.Containers[0].SecurityContext.Capabilities.Drop) == 1
		}},
		{"履歴の数", func(deployment *appsv1.Deployment) {
			history := int32(10)
			deployment.Spec.RevisionHistoryLimit = &history
		},
			func(deployment *appsv1.Deployment) bool { return *deployment.Spec.RevisionHistoryLimit == 0 }},
		{"Pod のラベルの版", func(deployment *appsv1.Deployment) {
			deployment.Spec.Template.Labels[sharedmodel.LabelSpecVersion] = "9"
		},
			func(deployment *appsv1.Deployment) bool {
				return deployment.Spec.Template.Labels[sharedmodel.LabelSpecVersion] == "1"
			}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"を手で変えられたら戻す", func(test *testing.T) {
			client, clientset := appliedWorkload(test)
			tamperDeployment(test, clientset, testCase.mutate)
			if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
				test.Fatal(err)
			}
			if got := writes(clientset); got != "update deployments" {
				test.Errorf("Deployment の置き換えだけのはずが %s でした", got)
			}
			if !testCase.check(getDeployment(test, clientset, "web")) {
				test.Error("元に戻っていません")
			}
		})
	}
}

// TestClient_ApplyWorkloadNoSpuriousUpdate は、Kubernetes が埋める項目(既定値、status)があっても、更新し続けないことを確かめる。
func TestClient_ApplyWorkloadNoSpuriousUpdate(test *testing.T) {
	client, clientset := appliedWorkload(test)
	tamperDeployment(test, clientset, func(deployment *appsv1.Deployment) {
		// 本物の API サーバーが埋める既定値
		deployment.Spec.Strategy = appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType}
		deadline := int32(600)
		deployment.Spec.ProgressDeadlineSeconds = &deadline
		container := &deployment.Spec.Template.Spec.Containers[0]
		container.ImagePullPolicy = corev1.PullIfNotPresent
		container.TerminationMessagePath = "/dev/termination-log"
		deployment.Spec.Template.Spec.DNSPolicy = corev1.DNSClusterFirst
		deployment.Spec.Template.Spec.RestartPolicy = corev1.RestartPolicyAlways
		deployment.Spec.Template.Spec.SchedulerName = "default-scheduler"
		deployment.Annotations["deployment.kubernetes.io/revision"] = "3"
	})
	for range 2 {
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
	}
	if got := writes(clientset); got != "" {
		test.Errorf("何も書かないはずが %s でした", got)
	}
}

// TestClient_ApplyWorkloadRestoresService は、手で変えられた Service(type、持ち主、externalIPs、nodePort)を戻すことを確かめる。
func TestClient_ApplyWorkloadRestoresService(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(service *corev1.Service)
		check  func(service *corev1.Service) bool
	}{
		{"type を NodePort にされたら ClusterIP に戻し、nodePort を消す", func(service *corev1.Service) {
			service.Spec.Type = corev1.ServiceTypeNodePort
			service.Spec.Ports[0].NodePort = 30080
		}, func(service *corev1.Service) bool {
			return service.Spec.Type == corev1.ServiceTypeClusterIP && service.Spec.Ports[0].NodePort == 0
		}},
		{"type は ClusterIP のまま nodePort だけ付けられたら消す", func(service *corev1.Service) { service.Spec.Ports[0].NodePort = 30081 },
			func(service *corev1.Service) bool { return service.Spec.Ports[0].NodePort == 0 }},
		{"selector を変えられたら戻す", func(service *corev1.Service) { service.Spec.Selector = map[string]string{"app": "other"} },
			func(service *corev1.Service) bool {
				return service.Spec.Selector[sharedmodel.LabelWorkloadID] == testWorkloadID() && len(service.Spec.Selector) == 1
			}},
		{"externalIPs を付けられたら消す", func(service *corev1.Service) { service.Spec.ExternalIPs = []string{"1.2.3.4"} },
			func(service *corev1.Service) bool { return len(service.Spec.ExternalIPs) == 0 }},
		{"持ち主を外されたら付け直す", func(service *corev1.Service) { service.OwnerReferences = nil },
			func(service *corev1.Service) bool {
				return len(service.OwnerReferences) == 1 && service.OwnerReferences[0].UID == testUID
			}},
		{"古い持ち主(作り直す前の Deployment)なら新しい持ち主にする", func(service *corev1.Service) { service.OwnerReferences[0].UID = "old-uid" },
			func(service *corev1.Service) bool { return service.OwnerReferences[0].UID == testUID }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			client, clientset := appliedWorkload(test)
			api := clientset.CoreV1().Services(fixture.TenantID.Namespace())
			service, err := api.Get(test.Context(), "web", metav1.GetOptions{})
			if err != nil {
				test.Fatal(err)
			}
			testCase.mutate(service)
			if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
				test.Fatal(err)
			}
			clientset.ClearActions()
			if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
				test.Fatal(err)
			}
			if got := writes(clientset); got != "update services" {
				test.Fatalf("Service の置き換えだけのはずが %s でした", got)
			}
			fixed, _ := api.Get(test.Context(), "web", metav1.GetOptions{})
			if !testCase.check(fixed) {
				test.Errorf("元に戻っていません: %+v", fixed.Spec)
			}
		})
	}
}

// TestClient_ApplyWorkloadRecreatesConfig は、ConfigMap だけが消されたとき、台数がそろうまでの回で作り直すことを確かめる。
func TestClient_ApplyWorkloadRecreatesConfig(test *testing.T) {
	client, clientset := appliedWorkload(test)
	configs := clientset.CoreV1().ConfigMaps(fixture.TenantID.Namespace())
	if err := configs.Delete(test.Context(), "web-v1-deadbeef-0f1e2d3c", metav1.DeleteOptions{}); err != nil {
		test.Fatal(err)
	}
	changeStatus(test, clientset, "web", 1) // Pod が1台落ちた(ConfigMap が無くて再起動できない)
	clientset.ClearActions()
	if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
		test.Fatal(err)
	}
	if got := writes(clientset); got != "create configmaps,create secrets" {
		test.Errorf("ConfigMap の作り直しのはずが %s でした(Secret は AlreadyExists で続く)", got)
	}
	assertNoForbidden(test, clientset)
	if _, err := configs.Get(test.Context(), "web-v1-deadbeef-0f1e2d3c", metav1.GetOptions{}); err != nil {
		test.Errorf("ConfigMap が戻るはずが %v でした", err)
	}
}

// TestClient_ApplyWorkloadDecryptFailure は、復号の失敗が、中身を作らない回を止めず、作る回だけを止めることを確かめる。
func TestClient_ApplyWorkloadDecryptFailure(test *testing.T) {
	test.Run("違いも台数の不足も無ければ、復号しないので書き込みも失敗もしない", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		if err := client.ApplyWorkload(test.Context(), testWorkload(), failingOpen, fixture.AlwaysWanted); err != nil || writes(clientset) != "" {
			test.Errorf("何も書かず成功するはずが %v、%s でした", err, writes(clientset))
		}
	})
	test.Run("0 台にする回は、復号に失敗しても通る", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		stopped := testWorkload()
		stopped.Count = 0
		if err := client.ApplyWorkload(test.Context(), stopped, failingOpen, fixture.AlwaysWanted); err != nil {
			test.Fatalf("復号に頼らず 0 台にできるはずが %v でした", err)
		}
		if *getDeployment(test, clientset, "web").Spec.Replicas != 0 {
			test.Error("replicas が 0 になるはずです")
		}
	})
	test.Run("台数を減らす回(その版の ConfigMap は作ってある)は、復号に失敗しても通る", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		fewer := testWorkload()
		fewer.Count = 1
		if err := client.ApplyWorkload(test.Context(), fewer, failingOpen, fixture.AlwaysWanted); err != nil {
			test.Fatalf("復号に頼らず台数を減らせるはずが %v でした", err)
		}
		if *getDeployment(test, clientset, "web").Spec.Replicas != 1 {
			test.Error("replicas が 1 になるはずです")
		}
	})
	test.Run("新しい版の中身を作る回は、復号に失敗したら、置き換えずに失敗する", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		next := testWorkloadVersion(2)
		err := client.ApplyWorkload(test.Context(), next, failingOpen, fixture.AlwaysWanted)
		if err == nil || writes(clientset) != "" {
			test.Errorf("何も書かずに失敗するはずが %v、%s でした", err, writes(clientset))
		}
	})
	test.Run("エラーに秘密の値は入らない", func(test *testing.T) {
		client, _ := appliedWorkload(test)
		next := testWorkloadVersion(2)
		err := client.ApplyWorkload(test.Context(), next, failingOpen, fixture.AlwaysWanted)
		if err == nil {
			test.Fatal("失敗するはずです")
		}
		for _, leaked := range []string{"secret-value", "key-body", next.Spec.Env[1].Sealed.Ciphertext} {
			if strings.Contains(err.Error(), leaked) {
				test.Errorf("エラーに値が入っています: %v", err)
			}
		}
	})
}

// TestClient_ApplyWorkloadConfigRetryFailure は、ハッシュが変わっていない回(台数が足りないので作り直しを試すだけ)では、
// 復号に失敗しても、台数、手で変えられた項目、Service の反映を続け、失敗は最後に返すことを確かめる。
func TestClient_ApplyWorkloadConfigRetryFailure(test *testing.T) {
	test.Run("台数を増やす回: 使える台数 0、count 3 → 1 で、復号に失敗しても replicas が 1 になり、エラーも返る", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), withCount(testWorkload(), 3), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		err := client.ApplyWorkload(test.Context(), withCount(testWorkload(), 1), failingOpen, fixture.AlwaysWanted)
		if !errors.Is(err, secret.ErrDecrypt) {
			test.Fatalf("復号の失敗が返るはずが %v でした", err)
		}
		if got := *getDeployment(test, clientset, "web").Spec.Replicas; got != 1 {
			test.Errorf("replicas が 1 になるはずが %d でした", got)
		}
	})
	test.Run("手で変えられた項目も、同じ条件で戻る", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		tamperDeployment(test, clientset, func(deployment *appsv1.Deployment) { deployment.Spec.Paused = true })
		changeStatus(test, clientset, "web", 1) // 台数がそろっていない(入れ替えの途中)
		if err := client.ApplyWorkload(test.Context(), testWorkload(), failingOpen, fixture.AlwaysWanted); err == nil {
			test.Error("復号の失敗が返るはずです")
		}
		if getDeployment(test, clientset, "web").Spec.Paused {
			test.Error("paused が戻るはずです")
		}
	})
	test.Run("Service も、同じ条件で戻る", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		api := clientset.CoreV1().Services(fixture.TenantID.Namespace())
		service, _ := api.Get(test.Context(), "web", metav1.GetOptions{})
		service.Spec.Type = corev1.ServiceTypeNodePort
		if _, err := api.Update(test.Context(), service, metav1.UpdateOptions{}); err != nil {
			test.Fatal(err)
		}
		if err := client.ApplyWorkload(test.Context(), testWorkload(), failingOpen, fixture.AlwaysWanted); err == nil {
			test.Error("復号の失敗が返るはずです")
		}
		if fixed, _ := api.Get(test.Context(), "web", metav1.GetOptions{}); fixed.Spec.Type != corev1.ServiceTypeClusterIP {
			test.Error("Service の type が戻るはずです")
		}
	})
	test.Run("ハッシュが変わった回(新しい版)は、今までどおり、置き換えずに止まる", func(test *testing.T) {
		client, clientset := newWorkloadClient()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), testWorkloadVersion(2), failingOpen, fixture.AlwaysWanted); err == nil || writes(clientset) != "" {
			test.Errorf("何も書かず失敗するはずが %v、%s でした", err, writes(clientset))
		}
	})
}

// withCount は、台数を変えた Workload を返す。
func withCount(workload model.Workload, count int) model.Workload {
	workload.Count = count
	return workload
}

// TestClient_ApplyWorkloadRecreatesConfigDuringRollout は、入れ替えが終わるまでは、古い Pod が台数分そろっていても、
// 消えた新しい版の ConfigMap と Secret を作り直し、終わったら試さないことを確かめる。
func TestClient_ApplyWorkloadRecreatesConfigDuringRollout(test *testing.T) {
	test.Run("古い Pod が足りていても、新しい版が準備できるまでは作り直す", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		deployment := trackedDeployment(test, clientset, "web")
		deployment.Status.UpdatedReplicas = 1 // 新しい版は 1 台だけ。古い Pod が台数分(2)動いている
		deployment.Status.Replicas, deployment.Status.AvailableReplicas = 3, 2
		deployment.ResourceVersion = nextVersion(deployment.ResourceVersion)
		if err := clientset.Tracker().Update(appsGVR(), deployment, deployment.Namespace); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := client.ApplyWorkload(test.Context(), testWorkload(), testOpen, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		if got := writes(clientset); got != "create configmaps,create secrets" {
			test.Errorf("入れ替えの途中は ConfigMap と Secret を作り直すはずが %s でした", got)
		}
	})
	test.Run("入れ替えが終わったら、試さない(復号もしない)", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		if err := client.ApplyWorkload(test.Context(), testWorkload(), failingOpen, fixture.AlwaysWanted); err != nil || writes(clientset) != "" {
			test.Errorf("何も書かず成功するはずが %v、%s でした", err, writes(clientset))
		}
	})
	test.Run("作り直しに失敗しても、台数の変更は止めない(失敗は返す)", func(test *testing.T) {
		client, clientset := appliedWorkload(test)
		changeStatus(test, clientset, "web", 1)
		err := client.ApplyWorkload(test.Context(), withCount(testWorkload(), 1), failingOpen, fixture.AlwaysWanted)
		if !errors.Is(err, secret.ErrDecrypt) || *getDeployment(test, clientset, "web").Spec.Replicas != 1 {
			test.Errorf("台数は変わり、復号の失敗が返るはずが %v でした", err)
		}
	})
}
