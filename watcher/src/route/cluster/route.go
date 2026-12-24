package cluster

import (
	"context"
	"fmt"
	"strconv"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/watcher/route/model"
)

// ObserveRoute は、Route の Ingress を読んで、様子を返す(読むだけ)。
func (client *Client) ObserveRoute(ctx context.Context, route model.Route) (model.IngressObservation, error) {
	ingress, err := client.Clientset().NetworkingV1().Ingresses(route.Namespace()).Get(ctx, route.ID.ObjectName(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return model.IngressObservation{}, nil
	}
	if err != nil {
		return model.IngressObservation{}, fmt.Errorf("Ingress の取得: %w", err)
	}
	// 持ち主の違うものは、この Route の Ingress ではない。失敗にすると、削除中の行が消せなくなるので、様子として返す
	if !route.ID.OwnedBy(ingress.Labels) {
		return model.IngressObservation{Foreign: true}, nil
	}
	generation, err := strconv.ParseInt(ingress.Annotations[sharedmodel.AnnotationRouteGeneration], 10, 64)
	if err != nil {
		generation = 0 // 注釈が無いか読めない。世代は 1 から始まるので、0 なら「まだ反映されていない」になる
	}
	return model.IngressObservation{Found: true, Terminating: ingress.DeletionTimestamp != nil, Generation: generation}, nil
}
