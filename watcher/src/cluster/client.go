// Package cluster は Kubernetes の参照を担当する。watcher はクラスタを変更しない。
//
// Deployment と Pod は informer でキャッシュし、確認のたびに API を呼ばないようにしている。
// キャッシュの読み方は cache.go、削除の確認は exists.go、Pod の起動状態の確認は observe.go にある。
package cluster

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/client-go/informers"
	appslisters "k8s.io/client-go/listers/apps/v1"
	corelisters "k8s.io/client-go/listers/core/v1"

	"github.com/launchs-org/shared/kube"
	"github.com/launchs-org/shared/model"
)

// Client は watcher が行う Kubernetes の参照をまとめる。
// 接続まわり(Host など)は、埋め込んだ kube.Client のものを使う。
type Client struct {
	*kube.Client
	factory     informers.SharedInformerFactory // informer の作成元(Start で動かす)
	deployments appslisters.DeploymentLister    // Deployment のキャッシュ
	pods        corelisters.PodLister           // Pod のキャッシュ
}

// NewClient は Client を作成する(この時点ではまだクラスタと通信しない)。
// キャッシュを使う前に Start を呼ぶこと。
func NewClient(kubeContext string) (*Client, error) {
	kubeClient, err := kube.NewClient(kubeContext)
	if err != nil {
		return nil, err
	}
	return newClient(kubeClient)
}

// newClient は接続済みの kube.Client から Client を作る。テストでは偽のクラスタを渡す。
func newClient(kubeClient *kube.Client) (*Client, error) {
	// runner が作ったもの(ID のラベルがあるもの)だけをキャッシュする
	requirement, err := labels.NewRequirement(model.LabelDeploymentID, selection.Exists, nil)
	if err != nil {
		return nil, err
	}
	factory := kubeClient.NewInformerFactory(labels.NewSelector().Add(*requirement).String())

	return &Client{
		Client:  kubeClient,
		factory: factory,
		// Lister を取り出すと、その種類の informer が Start の対象に登録される
		deployments: factory.Apps().V1().Deployments().Lister(),
		pods:        factory.Core().V1().Pods().Lister(),
	}, nil
}

// Start は informer を動かし、最初の全件の読み込みが終わるまで待つ。
// 読み込みが終わる前のキャッシュは空なので、それを「無い」と誤認しないように待つ必要がある。
// クラスタに接続できない間は待ち続け、ctx がキャンセルされるとエラーを返す。
// informer は ctx がキャンセルされるまで動き続ける。
func (client *Client) Start(ctx context.Context) error {
	client.factory.StartWithContext(ctx)
	if err := client.factory.WaitForCacheSyncWithContext(ctx).AsError(); err != nil {
		return fmt.Errorf("キャッシュの読み込み: %w", err)
	}
	return nil
}
