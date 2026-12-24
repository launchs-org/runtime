package cluster

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/tenant/model"
)

// Observe は、Tenant の namespace、ResourceQuota、NetworkPolicy があるかを読む(読むだけ)。
// namespace が無いときは、中のものは読まない(namespace ごと無いので、無いと分かる)。
func (client *Client) Observe(ctx context.Context, tenant model.Tenant) (model.TenantObservation, error) {
	var observation model.TenantObservation
	namespace, err := client.Clientset().CoreV1().Namespaces().Get(ctx, tenant.Namespace(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return observation, nil
	}
	if err != nil {
		return observation, fmt.Errorf("namespace の取得: %w", err)
	}
	observation.NamespaceExists = true
	observation.NamespaceTerminating = namespace.Status.Phase == corev1.NamespaceTerminating

	_, err = client.Clientset().CoreV1().ResourceQuotas(tenant.Namespace()).Get(ctx, sharedmodel.TenantObjectName, metav1.GetOptions{})
	if observation.QuotaExists, err = foundOrNot(err); err != nil {
		return observation, fmt.Errorf("ResourceQuota の取得: %w", err)
	}
	_, err = client.Clientset().NetworkingV1().NetworkPolicies(tenant.Namespace()).Get(ctx, sharedmodel.TenantObjectName, metav1.GetOptions{})
	if observation.PolicyExists, err = foundOrNot(err); err != nil {
		return observation, fmt.Errorf("NetworkPolicy の取得: %w", err)
	}
	return observation, nil
}

// foundOrNot は、取得のエラーから、「あった」「無かった」「失敗した」を分ける。
func foundOrNot(err error) (bool, error) {
	if err == nil {
		return true, nil
	}
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	return false, err
}
