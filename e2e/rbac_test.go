package e2e

import (
	"slices"
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// allowed は、1つの ServiceAccount にできること。キーは「グループ/種類」(サブリソースは「グループ/種類/サブリソース」)、値は操作。
type allowed map[string][]string

// kubeSystemOnly は、kube-system の namespace だけを読めることを表す印。
const kubeSystemOnly = "get(kube-system)"

// rbacTable は、dev-docs/rbac.md の表。文書を変えたら、ここも変える。
func rbacTable() map[string]allowed {
	read := []string{"get", "list", "watch"}
	write := []string{"get", "list", "watch", "create", "update", "delete"}
	return map[string]allowed{
		"migrate": {"/namespaces": {kubeSystemOnly}},
		"runner":  {"/namespaces": {kubeSystemOnly}, "/pods": {"get", "list"}},
		"reconciler": {
			"/namespaces": write, "/resourcequotas": write, "/services": write, "/persistentvolumeclaims": write,
			"apps/deployments": write, "batch/jobs": write,
			"networking.k8s.io/networkpolicies": write, "networking.k8s.io/ingresses": write,
			"/configmaps": {"create", "delete"}, "/secrets": {"create", "delete"},
		},
		"watcher": {
			"/namespaces": read, "/resourcequotas": read, "/pods": read, "/persistentvolumeclaims": read, "/events": read,
			"/nodes/stats":     {"get"},
			"apps/deployments": read, "batch/jobs": read,
			"networking.k8s.io/networkpolicies": read, "networking.k8s.io/ingresses": read,
		},
		"logger":     {},
		"fluent-bit": {"/pods": read, "/namespaces": read},
	}
}

// can は、ServiceAccount にその操作ができるかを、kubectl auth can-i と同じ SubjectAccessReview で確かめる。
func can(test *testing.T, account, verb, target, name string) bool {
	test.Helper()
	parts := append(strings.SplitN(target, "/", 3), "")
	review := &authorizationv1.SubjectAccessReview{Spec: authorizationv1.SubjectAccessReviewSpec{
		User: "system:serviceaccount:" + platformNamespace + ":" + account,
		// 本物の要求と同じグループを付ける(クラスタに初めからある、グループへの許可も含めて確かめるため)
		Groups:             []string{"system:serviceaccounts", "system:serviceaccounts:" + platformNamespace, "system:authenticated"},
		ResourceAttributes: &authorizationv1.ResourceAttributes{Verb: verb, Group: parts[0], Resource: parts[1], Subresource: parts[2], Name: name},
	}}
	result, err := env.kube.AuthorizationV1().SubjectAccessReviews().Create(test.Context(), review, metav1.CreateOptions{})
	if err != nil {
		test.Fatal(err)
	}
	return result.Status.Allowed
}

// TestRBAC_ExactlyTheTable は、各 ServiceAccount にできることが、dev-docs/rbac.md の表とちょうど同じ(多くも少なくもない)ことを確かめる。
func TestRBAC_ExactlyTheTable(test *testing.T) {
	test.Parallel()
	verbs := []string{"get", "list", "watch", "create", "update", "patch", "delete", "deletecollection", "*"}
	targets := []string{
		"/namespaces", "/resourcequotas", "/services", "/persistentvolumeclaims", "/configmaps", "/secrets", "/pods", "/events",
		"/pods/log", "/pods/exec", "/pods/attach", "/pods/portforward", "/pods/ephemeralcontainers", "/nodes", "/nodes/proxy", "/nodes/stats", "/persistentvolumes",
		"/serviceaccounts", "/serviceaccounts/token", "/endpoints", "/replicationcontrollers",
		"apps/deployments", "apps/deployments/scale", "apps/daemonsets", "apps/statefulsets", "apps/replicasets", "batch/jobs", "batch/cronjobs",
		"networking.k8s.io/networkpolicies", "networking.k8s.io/ingresses", "networking.k8s.io/ingressclasses",
		"rbac.authorization.k8s.io/roles", "rbac.authorization.k8s.io/rolebindings",
		"rbac.authorization.k8s.io/clusterroles", "rbac.authorization.k8s.io/clusterrolebindings",
		"storage.k8s.io/storageclasses", "node.k8s.io/runtimeclasses", "coordination.k8s.io/leases",
		"admissionregistration.k8s.io/validatingwebhookconfigurations", "apiextensions.k8s.io/customresourcedefinitions", "*/*",
	}
	for account, table := range rbacTable() {
		for target := range table {
			if !slices.Contains(targets, target) {
				test.Fatalf("表の %s が、確かめる種類の一覧にありません", target)
			}
		}
		test.Run(account, func(test *testing.T) {
			test.Parallel()
			for _, target := range targets {
				for _, verb := range verbs {
					want := slices.Contains(table[target], verb)
					if got := can(test, account, verb, target, ""); got != want {
						test.Errorf("%s %s は %v のはずが %v でした", verb, target, want, got)
					}
				}
			}
			for _, target := range []string{"rbac.authorization.k8s.io/clusterroles", "rbac.authorization.k8s.io/roles", "/users", "/groups", "/serviceaccounts"} {
				for _, verb := range []string{"bind", "escalate", "impersonate"} {
					if can(test, account, verb, target, "") {
						test.Errorf("権限を広げる %s %s は、できないはずです", verb, target)
					}
				}
			}
			if slices.Contains(table["/namespaces"], kubeSystemOnly) {
				if !can(test, account, "get", "/namespaces", "kube-system") || can(test, account, "get", "/namespaces", "default") {
					test.Error("kube-system の namespace だけを読めるはずです")
				}
			}
		})
	}
}
