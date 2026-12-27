package cluster

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/launchs-org/reconciler/base/rule"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/reconciler/workload/model"
)

// createDeployment は、Deployment を replicas 0 で作る。作ってよいかは、作る直前に stillWanted で確かめる。
// 作ってはいけないなら nil を返す(失敗ではない)。同時に作られていたら、そのものを読んで使う。
// 作ったものは、作成の応答の UID と世代を使う(読み直すと、別の Deployment を読む余地があるため)。
func (client *Client) createDeployment(ctx context.Context, workload model.Workload, stillWanted rule.CreateGuard) (*appsv1.Deployment, error) {
	wanted, err := stillWanted(ctx)
	if err != nil {
		return nil, fmt.Errorf("作る前の確認: %w", err)
	}
	if !wanted {
		slog.InfoContext(ctx, "行が消えたか削除中なので、Deployment を作りません", "workload_id", workload.ID.String())
		return nil, nil
	}
	api := client.Clientset().AppsV1().Deployments(workload.Namespace())
	// 持ち主の UID を得るためだけに作る。env と files と API の鍵とイメージの認証は、ConfigMap と Secret の名前(UID から作る)が決まるまで入れない
	bare := workload
	bare.Spec.Env, bare.Spec.Files, bare.Spec.APIKey, bare.Spec.PullAuth = nil, nil, nil, nil
	created, err := api.Create(ctx, deploymentManifest(bare, client.runtimeClass, 0, ""), metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		found, getErr := api.Get(ctx, workload.Name, metav1.GetOptions{})
		if getErr != nil {
			return nil, fmt.Errorf("Deployment の取得: %w", getErr)
		}
		return found, checkOwner(found, workload.Ref())
	}
	if err != nil {
		return nil, fmt.Errorf("Deployment の作成: %w", err)
	}
	slog.InfoContext(ctx, "Deployment を作りました", "workload_id", workload.ID.String(), "tenant_id", workload.TenantID.String())
	return created, nil
}

// createConfig は、今の版の ConfigMap と Secret を、Deployment を持ち主にして作る。
// 秘密の値は、ここで初めて復号する(作らない回は復号しない)。
// 読まずに作り、AlreadyExists は「作ってある」とみなして続ける(名前に持ち主の UID が入っていて、中身は immutable。
// 読む権限を与えないための決まり。dev-docs/rbac.md)。ConfigMap と Secret の中身はログに出さない。
func (client *Client) createConfig(ctx context.Context, workload model.Workload, open model.Opener, owner metav1.Object) error {
	opened, err := workload.OpenSecrets(open)
	if err != nil {
		return fmt.Errorf("秘密の値の復号: %w", err)
	}
	if configMap := configMapManifest(opened, owner); configMap != nil {
		_, err := client.Clientset().CoreV1().ConfigMaps(workload.Namespace()).Create(ctx, configMap, metav1.CreateOptions{})
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("ConfigMap の作成: %w", err)
		}
		if err == nil {
			slog.InfoContext(ctx, "ConfigMap を作りました", "workload_id", workload.ID.String(), "name", configMap.Name)
		}
	}
	if err := client.createSecret(ctx, workload, secretManifest(opened, owner)); err != nil {
		return err
	}
	pullSecret, err := pullSecretManifest(opened, owner)
	if err != nil {
		return err
	}
	if err := client.createSecret(ctx, workload, pullSecret); err != nil {
		return err
	}
	key := workload.Spec.APIKey
	if key == nil {
		return nil
	}
	if key.Err != nil {
		return key.Err
	}
	return client.createSecret(ctx, workload, apiKeyManifest(workload, owner))
}

// createSecret は、Secret を作る。nil なら何もしない。AlreadyExists は「作ってある」とみなす(createConfig を参照)。
func (client *Client) createSecret(ctx context.Context, workload model.Workload, manifest *corev1.Secret) error {
	if manifest == nil {
		return nil
	}
	_, err := client.Clientset().CoreV1().Secrets(workload.Namespace()).Create(ctx, manifest, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Secret の作成: %w", err)
	}
	slog.InfoContext(ctx, "Secret を作りました", "workload_id", workload.ID.String(), "name", manifest.Name)
	return nil
}
