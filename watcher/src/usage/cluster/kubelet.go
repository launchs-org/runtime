// Package cluster は、Kubernetes の各ノードの kubelet から、使用量を読む。読むだけ(dev-docs/rbac.md)。
package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/launchs-org/shared/kube"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/usage/model"
)

// summaryPath は、kubelet の、Pod ごとの使用量の場所。
const summaryPath = "/stats/summary"

// maxParallelNodes は、同時に読むノードの数の上限。
const maxParallelNodes = 16

// NodeReader は、住所で指したノードの kubelet の応答を読む(shared/kube の NodeReader が満たす)。
type NodeReader interface {
	ReadNode(ctx context.Context, address, path string) ([]byte, error)
}

// Kubelet は、kubelet から使用量を読む(service の UsageSource)。
//
// ノードの住所は Pod の情報(hostIP)から分かるので、ノードの一覧を読む権限を持たずに済み、
// 実行基盤の Instance が 1 つも無いノードには問い合わせない。
type Kubelet struct {
	client *kube.Client
	nodes  NodeReader
}

// NewKubelet は Kubelet を作る。
func NewKubelet(client *kube.Client, nodes NodeReader) *Kubelet {
	return &Kubelet{client: client, nodes: nodes}
}

// ReadUsage は、Instance のいるノードを並べて読む。読めないノードがあれば、読めた分とエラーの両方を返す。
func (kubelet *Kubelet) ReadUsage(ctx context.Context) ([]model.Reading, error) {
	nodes, err := kubelet.instances(ctx)
	if err != nil {
		return nil, err
	}
	var (
		wait     sync.WaitGroup
		mutex    sync.Mutex
		readings []model.Reading
		failures []error
		slots    = make(chan struct{}, maxParallelNodes)
	)
	for address, owners := range nodes {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			found, err := kubelet.readNode(ctx, address, owners)
			mutex.Lock()
			defer mutex.Unlock()
			readings = append(readings, found...)
			if err != nil {
				failures = append(failures, fmt.Errorf("ノード %s の使用量の取得: %w", address, err))
			}
		}()
	}
	wait.Wait()
	return readings, errors.Join(failures...)
}

// instances は、動いている Instance を、ノードの住所ごとに、Pod の UID から引けるようにして返す。
// 名前ではなく UID で結ぶのは、同じ名前で作り直されたものと取り違えないため。
func (kubelet *Kubelet) instances(ctx context.Context) (map[string]map[string]model.Key, error) {
	var pods *corev1.PodList
	// 読むだけで何も書き換えないので、手元の写しで足りる
	err := sharedmodel.CachedFirst(ctx, func(ctx context.Context) error {
		var err error
		pods, err = kubelet.client.Clientset().CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
			LabelSelector: sharedmodel.LabelManagedBy + "=" + sharedmodel.ManagedByValue,
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("Instance の一覧: %w", err)
	}
	nodes := map[string]map[string]model.Key{}
	for index := range pods.Items {
		pod := &pods.Items[index]
		id := pod.Labels[sharedmodel.LabelWorkloadID]
		if _, err := uuid.Parse(id); err != nil || pod.Status.HostIP == "" || pod.Status.Phase != corev1.PodRunning {
			continue
		}
		if nodes[pod.Status.HostIP] == nil {
			nodes[pod.Status.HostIP] = map[string]model.Key{}
		}
		nodes[pod.Status.HostIP][string(pod.UID)] = model.Key{WorkloadID: sharedmodel.WorkloadID(id), Instance: pod.Name}
	}
	return nodes, nil
}

// readNode は、1 つのノードを読み、owners にある Instance の値だけを返す。
func (kubelet *Kubelet) readNode(ctx context.Context, address string, owners map[string]model.Key) ([]model.Reading, error) {
	body, err := kubelet.nodes.ReadNode(ctx, address, summaryPath)
	if err != nil {
		return nil, err
	}
	var stats summary
	if err := json.Unmarshal(body, &stats); err != nil {
		return nil, fmt.Errorf("kubelet の応答の読み取り: %w", err)
	}
	var readings []model.Reading
	for _, pod := range stats.Pods {
		owner, known := owners[pod.PodRef.UID]
		if !known {
			continue
		}
		if reading, ok := pod.reading(); ok {
			reading.WorkloadID, reading.Instance = owner.WorkloadID, owner.Instance
			readings = append(readings, reading)
		}
	}
	return readings, nil
}
