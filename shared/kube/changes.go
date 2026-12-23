package kube

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/tools/cache"

	"github.com/launchs-org/shared/model"
)

// ChangeSink は、見直すものを受け取る相手(shared/service の Queue)。すぐに戻ること(戻るまで、次の変化を受け取れない)。
type ChangeSink interface {
	Add(change model.Change)
}

// PodHandler は、Pod の変化を1つずつ受け取る相手。渡された Pod は写しと共有しているので、変えてはならない。
type PodHandler interface {
	// PodChanged は、Pod が増えたか変わったときに呼ばれる。増えたとき(写しを作り始めたときの、今ある Pod も)は before が nil。
	PodChanged(before, after *corev1.Pod)
	// PodGone は、Pod が消えたときに、最後に見た姿を渡す。
	PodGone(pod *corev1.Pod)
}

// NotifyChanges は、StartCache で写しを作る間、変わったものが実行基盤のどれのものかを、sink にも渡すようにする。StartCache の前に呼ぶ。
func (client *Client) NotifyChanges(sink ChangeSink) {
	client.cache.mutex.Lock()
	defer client.cache.mutex.Unlock()
	client.cache.changeSink = sink
}

// HandlePods は、StartCache で Pods の写しを作る間、変化を handler にも渡すようにする。StartCache の前に呼ぶ。
func (client *Client) HandlePods(handler PodHandler) {
	client.cache.mutex.Lock()
	defer client.cache.mutex.Unlock()
	client.cache.podHandler = handler
}

// subscribeAll は、頼まれた相手に、変化の通知を渡し始める。
func (store *objectCache) subscribeAll(ctx context.Context, started map[Resource]cache.SharedIndexInformer) {
	store.mutex.RLock()
	handler, sink := store.podHandler, store.changeSink
	store.mutex.RUnlock()
	if informer := started[Pods]; informer != nil && handler != nil {
		subscribe(ctx, Pods, informer, podEvents(handler))
	}
	if sink == nil {
		return
	}
	for resource, informer := range started {
		subscribe(ctx, resource, informer, changeEvents(sink))
	}
}

// subscribe は、informer の通知を受け取り始める。受け取れなくても、間隔ごとの仕事は動くので、警告だけにする。
func subscribe(ctx context.Context, resource Resource, informer cache.SharedIndexInformer, handler cache.ResourceEventHandler) {
	if _, err := informer.AddEventHandler(handler); err != nil {
		slog.WarnContext(ctx, "変化の通知を受け取れません", "resource", string(resource), "error", err)
	}
}

// lastSeen は、消えた通知の中身を返す。watch が切れている間に消えたものは、最後に見た姿が別の型に包まれて届く。
func lastSeen(item any) any {
	if missed, ok := item.(cache.DeletedFinalStateUnknown); ok {
		return missed.Obj
	}
	return item
}

// changeEvents は、informer の通知を、見直すものにして sink に渡す。
func changeEvents(sink ChangeSink) cache.ResourceEventHandler {
	notify := func(item any) {
		if change, ok := changeOf(lastSeen(item)); ok {
			sink.Add(change)
		}
	}
	return cache.ResourceEventHandlerFuncs{
		AddFunc:    notify,
		UpdateFunc: func(_, after any) { notify(after) },
		DeleteFunc: notify,
	}
}

// changeOf は、ラベルから、実行基盤のどれのものかを返す。ID が読めないものは、DB の行と結べないので false。
func changeOf(item any) (model.Change, bool) {
	object, err := meta.Accessor(item)
	if err != nil {
		return model.Change{}, false
	}
	labels := object.GetLabels()
	// Tenant の ID はどれにも付いているので、最後に見る
	for _, candidate := range []struct {
		label string
		kind  model.ChangeKind
	}{
		{model.LabelRouteID, model.ChangeRoute}, {model.LabelVolumeID, model.ChangeVolume},
		{model.LabelWorkloadID, model.ChangeWorkload}, {model.LabelTenantID, model.ChangeTenant},
	} {
		if id, found := labels[candidate.label]; found {
			_, err := uuid.Parse(id)
			return model.Change{Kind: candidate.kind, ID: id}, err == nil
		}
	}
	return model.Change{}, false
}

// podEvents は、informer の通知を PodHandler の形にする。
func podEvents(handler PodHandler) cache.ResourceEventHandler {
	return cache.ResourceEventHandlerFuncs{
		AddFunc: func(item any) {
			if pod, ok := item.(*corev1.Pod); ok {
				handler.PodChanged(nil, pod)
			}
		},
		UpdateFunc: func(before, after any) {
			old, oldOK := before.(*corev1.Pod)
			pod, ok := after.(*corev1.Pod)
			if oldOK && ok {
				handler.PodChanged(old, pod)
			}
		},
		DeleteFunc: func(item any) {
			if pod, ok := lastSeen(item).(*corev1.Pod); ok {
				handler.PodGone(pod)
			}
		},
	}
}
