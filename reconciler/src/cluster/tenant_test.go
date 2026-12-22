package cluster

import (
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/launchs-org/reconciler/model"
	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
)

// newTestClient は、client-go の偽物につないだ Client と、その偽物を返す。
func newTestClient(objects ...runtime.Object) (*Client, *fake.Clientset) {
	clientset := fake.NewClientset(objects...)
	return &Client{Client: kube.NewClientFromClientset(clientset, "https://test")}, clientset
}

// actionNames は、偽物が受けた操作を「動詞 種類」の並びにする(get は除く)。
func actionNames(clientset *fake.Clientset) []string {
	var names []string
	for _, action := range clientset.Actions() {
		if action.GetVerb() != "get" {
			names = append(names, action.GetVerb()+" "+action.GetResource().Resource)
		}
	}
	return names
}

// TestClient_ApplyCreate は、何も無いところから、3つを namespace を先に作ることを確かめる。
func TestClient_ApplyCreate(test *testing.T) {
	client, clientset := newTestClient()
	if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
		test.Fatal(err)
	}
	got := strings.Join(actionNames(clientset), ",")
	if got != "create namespaces,create resourcequotas,create networkpolicies,create networkpolicies" {
		test.Errorf("namespace を先に作るはずが %s でした", got)
	}
	namespace, err := clientset.CoreV1().Namespaces().Get(test.Context(), testTenant().Namespace(), metav1.GetOptions{})
	if err != nil || namespace.Annotations[sharedmodel.AnnotationManifestHash] == "" {
		test.Errorf("manifest のハッシュを注釈に書くはずが %v、%v でした", namespace, err)
	}
}

// TestClient_ApplyIdempotent は、同じ入力なら2回目は何も書かないことを確かめる。
func TestClient_ApplyIdempotent(test *testing.T) {
	client, clientset := newTestClient()
	for range 2 {
		if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
			test.Fatal(err)
		}
	}
	if got := actionNames(clientset); len(got) != 4 {
		test.Errorf("書き込みは最初の 4 つだけのはずが %v でした", got)
	}
}

// TestClient_ApplyReplace は、上限を変えると ResourceQuota だけを update で置き換え、patch を使わないことを確かめる。
func TestClient_ApplyReplace(test *testing.T) {
	client, clientset := newTestClient()
	if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
		test.Fatal(err)
	}
	clientset.ClearActions()

	changed := testTenant()
	changed.Quota.MemoryMiB = 1024
	if err := client.Apply(test.Context(), changed, testRules(test)); err != nil {
		test.Fatal(err)
	}
	if got := strings.Join(actionNames(clientset), ","); got != "update resourcequotas" {
		test.Fatalf("ResourceQuota の update だけのはずが %s でした", got)
	}
	quota, err := clientset.CoreV1().ResourceQuotas(changed.Namespace()).Get(test.Context(), sharedmodel.TenantObjectName, metav1.GetOptions{})
	if err != nil || quota.Spec.Hard.Name(corev1.ResourceRequestsMemory, resource.BinarySI).Value() != 1024<<20 {
		test.Errorf("メモリの上限が 1024Mi になるはずが %v、%v でした", quota.Spec.Hard, err)
	}
	for _, action := range clientset.Actions() {
		if action.GetVerb() == "patch" {
			test.Error("patch は使わない決まりです")
		}
	}
}

// TestClient_ApplyReplaceNetworkPolicy は、塞ぐ範囲を変えると NetworkPolicy だけを update で置き換えることを確かめる。
func TestClient_ApplyReplaceNetworkPolicy(test *testing.T) {
	client, clientset := newTestClient()
	if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
		test.Fatal(err)
	}
	clientset.ClearActions()

	changed, err := model.NewNetworkRules("ingress-nginx", []string{"10.42.0.0/16"}, testAccess(test))
	if err != nil {
		test.Fatal(err)
	}
	if err := client.Apply(test.Context(), testTenant(), changed); err != nil {
		test.Fatal(err)
	}
	if got := strings.Join(actionNames(clientset), ","); got != "update networkpolicies" {
		test.Fatalf("NetworkPolicy の update だけのはずが %s でした", got)
	}
	policy, err := clientset.NetworkingV1().NetworkPolicies(testTenant().Namespace()).Get(test.Context(), sharedmodel.TenantObjectName, metav1.GetOptions{})
	if err != nil || policy.Spec.Ingress[0].From[1].NamespaceSelector.MatchLabels[namespaceNameLabel] != "ingress-nginx" {
		test.Errorf("Ingress の namespace が置き換わるはずが %v、%v でした", policy.Spec.Ingress, err)
	}
}

// TestClient_ApplyRepairsTamperedSpec は、注釈のハッシュを残したまま中身を書き換えられても、元に戻すことを確かめる。
func TestClient_ApplyRepairsTamperedSpec(test *testing.T) {
	client, clientset := newTestClient()
	if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
		test.Fatal(err)
	}
	api := clientset.NetworkingV1().NetworkPolicies(testTenant().Namespace())
	policy, err := api.Get(test.Context(), sharedmodel.TenantObjectName, metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	want := len(policy.Spec.Egress)
	policy.Spec.Egress = nil // 通信の制限を外す(注釈はそのまま)
	if _, err := api.Update(test.Context(), policy, metav1.UpdateOptions{}); err != nil {
		test.Fatal(err)
	}

	if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
		test.Fatal(err)
	}
	repaired, err := api.Get(test.Context(), sharedmodel.TenantObjectName, metav1.GetOptions{})
	if err != nil || len(repaired.Spec.Egress) != want {
		test.Errorf("出ていく通信の制限が %d 個に戻るはずが %v、%v でした", want, repaired.Spec.Egress, err)
	}
}

// TestClient_ApplyRestoresNamespaceLabels は、namespace の Pod Security のラベルを書き換えられても、置き換えて元に戻し、他のラベルは残すことを確かめる。
func TestClient_ApplyRestoresNamespaceLabels(test *testing.T) {
	tenant := testTenant()
	existing := namespaceManifest(tenant)
	existing.Labels[sharedmodel.LabelPodSecurityEnforce] = "privileged"
	existing.Labels["kubernetes.io/metadata.name"] = tenant.Namespace()
	existing.Annotations = map[string]string{sharedmodel.AnnotationManifestHash: "stale"}
	client, clientset := newTestClient(existing)

	if err := client.Apply(test.Context(), tenant, testRules(test)); err != nil {
		test.Fatal(err)
	}
	got, err := clientset.CoreV1().Namespaces().Get(test.Context(), tenant.Namespace(), metav1.GetOptions{})
	if err != nil {
		test.Fatal(err)
	}
	if got.Labels["pod-security.kubernetes.io/enforce"] != "baseline" || got.Labels["kubernetes.io/metadata.name"] == "" || got.Labels[sharedmodel.LabelTenantID] == "" {
		test.Errorf("baseline に戻り、Kubernetes が付けたラベルは残るはずが %v でした", got.Labels)
	}
}

// TestClient_ApplyErrors は、失敗の扱いを確かめる。
func TestClient_ApplyErrors(test *testing.T) {
	test.Run("すでに作られていれば(AlreadyExists)、失敗にしない", func(test *testing.T) {
		client, clientset := newTestClient()
		clientset.PrependReactor("create", "namespaces", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewAlreadyExists(schema.GroupResource{Resource: "namespaces"}, "x")
		})
		if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
			test.Errorf("AlreadyExists は作ってあるとみなすはずが %v でした", err)
		}
	})
	test.Run("置き換えが Conflict で失敗したら、エラーを返す(次の回でやり直す)", func(test *testing.T) {
		client, clientset := newTestClient()
		if err := client.Apply(test.Context(), testTenant(), testRules(test)); err != nil {
			test.Fatal(err)
		}
		clientset.PrependReactor("update", "resourcequotas", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "resourcequotas"}, "x", errors.New("古い版です"))
		})
		changed := testTenant()
		changed.Quota.CPUMillis = 1
		if err := client.Apply(test.Context(), changed, testRules(test)); !apierrors.IsConflict(err) {
			test.Errorf("Conflict を返すはずが %v でした", err)
		}
	})
	test.Run("実行基盤の印の無い同じ名前の namespace は、取り込まずに ErrNotManaged", func(test *testing.T) {
		foreign := namespaceManifest(testTenant())
		foreign.Labels = map[string]string{}
		client, clientset := newTestClient(foreign)
		if err := client.Apply(test.Context(), testTenant(), testRules(test)); !errors.Is(err, ErrNotManaged) || len(actionNames(clientset)) != 0 {
			test.Errorf("ErrNotManaged で何も書かないはずが %v、%v でした", err, actionNames(clientset))
		}
	})
	test.Run("namespace を消している途中なら、ErrNamespaceTerminating", func(test *testing.T) {
		terminating := namespaceManifest(testTenant())
		terminating.Status.Phase = corev1.NamespaceTerminating
		client, _ := newTestClient(terminating)
		if err := client.Apply(test.Context(), testTenant(), testRules(test)); !errors.Is(err, ErrNamespaceTerminating) {
			test.Errorf("ErrNamespaceTerminating のはずが %v でした", err)
		}
	})
	test.Run("読み込みの失敗は、包んで返す", func(test *testing.T) {
		client, clientset := newTestClient()
		boom := errors.New("API サーバーに届きません")
		clientset.PrependReactor("get", "namespaces", func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, boom })
		if err := client.Apply(test.Context(), testTenant(), testRules(test)); !errors.Is(err, boom) {
			test.Errorf("元のエラーを包むはずが %v でした", err)
		}
	})
}

// TestClient_Delete は、namespace の削除の安全策を確かめる。
func TestClient_Delete(test *testing.T) {
	tenant := testTenant()
	test.Run("実行基盤が作った namespace を消す", func(test *testing.T) {
		client, clientset := newTestClient(namespaceManifest(tenant))
		if err := client.Delete(test.Context(), tenant); err != nil {
			test.Fatal(err)
		}
		if got := strings.Join(actionNames(clientset), ","); got != "delete namespaces" {
			test.Errorf("delete だけのはずが %s でした", got)
		}
	})
	test.Run("すでに無ければ何もしない", func(test *testing.T) {
		client, clientset := newTestClient()
		if err := client.Delete(test.Context(), tenant); err != nil || len(actionNames(clientset)) != 0 {
			test.Errorf("何もしないはずが %v、%v でした", err, actionNames(clientset))
		}
	})
	test.Run("消している途中なら、もう一度消さない", func(test *testing.T) {
		deleting := namespaceManifest(tenant)
		now := metav1.Now()
		deleting.DeletionTimestamp = &now
		client, clientset := newTestClient(deleting)
		if err := client.Delete(test.Context(), tenant); err != nil || len(actionNames(clientset)) != 0 {
			test.Errorf("何もしないはずが %v、%v でした", err, actionNames(clientset))
		}
	})
	test.Run("実行基盤の印が無い namespace は消さない", func(test *testing.T) {
		foreign := namespaceManifest(tenant)
		foreign.Labels = map[string]string{}
		client, clientset := newTestClient(foreign)
		if err := client.Delete(test.Context(), tenant); !errors.Is(err, ErrNotManaged) || len(actionNames(clientset)) != 0 {
			test.Errorf("ErrNotManaged で消さないはずが %v、%v でした", err, actionNames(clientset))
		}
	})
	test.Run("削除の失敗は、包んで返す", func(test *testing.T) {
		client, clientset := newTestClient(namespaceManifest(tenant))
		boom := errors.New("権限がありません")
		clientset.PrependReactor("delete", "namespaces", func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, boom })
		if err := client.Delete(test.Context(), tenant); !errors.Is(err, boom) {
			test.Errorf("元のエラーを包むはずが %v でした", err)
		}
	})
	test.Run("読み込みの失敗は、包んで返す", func(test *testing.T) {
		client, clientset := newTestClient()
		boom := errors.New("API サーバーに届きません")
		clientset.PrependReactor("get", "namespaces", func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, boom })
		if err := client.Delete(test.Context(), tenant); !errors.Is(err, boom) {
			test.Errorf("元のエラーを包むはずが %v でした", err)
		}
	})
}

// TestClient_ApplyRestoresLabelsWithSameHash は、注釈のハッシュが同じままでも、namespace のラベル(Pod Security)が
// 手で外されたり変えられたりしたら、戻すことを確かめる。ハッシュだけを見ると、注釈を触らない変更に気づけないため。
func TestClient_ApplyRestoresLabelsWithSameHash(test *testing.T) {
	cases := []struct {
		name   string
		mutate func(labels map[string]string)
	}{
		{"Pod Security のラベルを外す", func(labels map[string]string) { delete(labels, sharedmodel.LabelPodSecurityEnforce) }},
		{"Pod Security を privileged にする", func(labels map[string]string) { labels[sharedmodel.LabelPodSecurityEnforce] = "privileged" }},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			tenant := testTenant()
			client, clientset := newTestClient()
			if err := client.Apply(test.Context(), tenant, testRules(test)); err != nil {
				test.Fatal(err)
			}
			api := clientset.CoreV1().Namespaces()
			namespace, err := api.Get(test.Context(), tenant.Namespace(), metav1.GetOptions{})
			if err != nil {
				test.Fatal(err)
			}
			hash := namespace.Annotations[sharedmodel.AnnotationManifestHash]
			testCase.mutate(namespace.Labels)
			if _, err := api.Update(test.Context(), namespace, metav1.UpdateOptions{}); err != nil {
				test.Fatal(err)
			}
			clientset.ClearActions()
			if err := client.Apply(test.Context(), tenant, testRules(test)); err != nil {
				test.Fatal(err)
			}
			if got := strings.Join(actionNames(clientset), ","); got != "update namespaces" {
				test.Errorf("namespace の置き換えだけのはずが %s でした", got)
			}
			fixed, _ := api.Get(test.Context(), tenant.Namespace(), metav1.GetOptions{})
			if fixed.Labels[sharedmodel.LabelPodSecurityEnforce] != sharedmodel.PodSecurityBaseline || fixed.Annotations[sharedmodel.AnnotationManifestHash] != hash {
				test.Errorf("baseline に戻り、ハッシュは同じのはずが %v、%v でした", fixed.Labels, fixed.Annotations)
			}
		})
	}
}
