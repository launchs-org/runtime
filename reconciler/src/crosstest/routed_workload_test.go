// Package crosstest は、2つ以上の機能にまたがる動きを確かめる。使うのは、それぞれの機能の公開された入り口だけ。
package crosstest

import (
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/launchs-org/reconciler/base/fixture"
	routecluster "github.com/launchs-org/reconciler/route/cluster"
	routemodel "github.com/launchs-org/reconciler/route/model"
	workloadcluster "github.com/launchs-org/reconciler/workload/cluster"
	workloadmodel "github.com/launchs-org/reconciler/workload/model"
	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
)

// TestClient_DeleteWorkloadRouted は、Ingress がまだ指している Workload は消さず、向け先が変わったら消すことを確かめる。
func TestClient_DeleteWorkloadRouted(test *testing.T) {
	ref := workloadmodel.WorkloadRef{ID: "0190a1b2-0000-7000-8000-0000000000aa", TenantID: fixture.TenantID, Name: "web"}
	clientset := fake.NewClientset(&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, Namespace: ref.Namespace(), UID: "uid-1", Labels: map[string]string{
		sharedmodel.LabelManagedBy: sharedmodel.ManagedByValue, sharedmodel.LabelWorkloadID: ref.ID.String(),
	}}})
	connection := kube.NewClientFromClientset(clientset, "https://test")
	workloads, routes := workloadcluster.NewClient(connection, ""), routecluster.NewRouteClient(connection, "")
	route := routemodel.Route{
		ID: "0190a1b2-0000-7000-8000-0000000000dd", TenantID: fixture.TenantID, Host: "a.example.com", Path: "/api", Port: "web", Generation: 2,
		CurrentPorts: []sharedmodel.PortRecord{{Name: "web", Port: 8080, Protocol: "http"}},
	}
	for _, target := range []struct {
		name string
		want bool // 消すか
	}{{ref.Name, false}, {"next", true}} {
		route.WorkloadName = target.name
		if err := routes.ApplyRoute(test.Context(), route, fixture.AlwaysWanted); err != nil {
			test.Fatal(err)
		}
		clientset.ClearActions()
		if err := workloads.DeleteWorkload(test.Context(), ref); err != nil || slices.Contains(fixture.ActionNames(clientset), "delete deployments") != target.want {
			test.Errorf("%s: 消すのが %v のはずが %v、%v でした", target.name, target.want, fixture.ActionNames(clientset), err)
		}
	}
}
