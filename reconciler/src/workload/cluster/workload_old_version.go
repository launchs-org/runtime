package cluster

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
)

// DeleteOldVersion は、古い版の ConfigMap と Secret か、使えなくなった鍵の Secret を消す。
// 名前には持ち主の Deployment の UID が入るので、Deployment を読む。Deployment が無ければ、持ち主と一緒に消えているので何もしない。
func (client *Client) DeleteOldVersion(ctx context.Context, old model.OldVersion) error {
	namespace := old.Ref.Namespace()
	deployment, err := client.Clientset().AppsV1().Deployments(namespace).Get(ctx, old.Ref.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Deployment の取得: %w", err)
	}
	if !old.Ref.ID.OwnedBy(deployment.Labels) {
		return fmt.Errorf("Deployment %s: %w", old.Ref.Name, ErrNotOwned)
	}
	name := configName(old.Workload(), deployment)
	if key := old.Key(); key != nil {
		return client.deleteSecret(ctx, namespace, apiKeySecretName(name, key))
	}
	return client.deleteConfigNamed(ctx, namespace, name)
}

// deleteConfigNamed は、同じ名前の ConfigMap と Secret を消す。無ければ何もしない。
func (client *Client) deleteConfigNamed(ctx context.Context, namespace, name string) error {
	err := client.Clientset().CoreV1().ConfigMaps(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("ConfigMap の削除: %w", err)
	}
	return client.deleteSecret(ctx, namespace, name)
}

// deleteSecret は、Secret を消す。無ければ何もしない。
func (client *Client) deleteSecret(ctx context.Context, namespace, name string) error {
	err := client.Clientset().CoreV1().Secrets(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("Secret の削除: %w", err)
	}
	return nil
}
