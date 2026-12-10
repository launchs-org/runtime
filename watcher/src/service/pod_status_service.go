package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/launchs-org/shared/model"
)

// PodStatusStore は Pod の起動状態の保存先。
type PodStatusStore interface {
	FindCreated(ctx context.Context) ([]model.Deployment, error)
	SavePods(ctx context.Context, deployment model.Deployment) error
}

// PodObserver は Pod の様子を見るクラスタ。
type PodObserver interface {
	Observe(ctx context.Context, deployment model.Deployment) (model.PodObservation, error)
}

// PodStatusService は Pod の起動状態を確認して DB に反映する。
type PodStatusService struct {
	store    PodStatusStore   // 起動状態の保存先
	observer PodObserver      // 監視対象のクラスタ
	now      func() time.Time // 現在時刻(テストで差し替えられるようにする)
	// 起動後の 1 回目が終わったか。1 回目は変わっていなくても全件を書く
	initialized bool
}

// NewPodStatusService は PodStatusService を作成する。
func NewPodStatusService(store PodStatusStore, observer PodObserver) *PodStatusService {
	return &PodStatusService{store: store, observer: observer, now: time.Now}
}

// Refresh は削除中でないデプロイの Pod の起動状態を確認して、変わったものを保存する。
// 起動後の 1 回目は、変わっていなくても全件を書く。止まっている間に古くなった記録日時も新しくするため。
// 確認できなかったものは前の状態のまま残す(分からないものを missing などにしない)。
// 1 件で失敗しても残りは処理し、起きたエラーをまとめて返す。
func (svc *PodStatusService) Refresh(ctx context.Context) error {
	// クラスタや DB が応答しない場合に止まり続けないようにする
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	deployments, err := svc.store.FindCreated(ctx)
	if err != nil {
		return fmt.Errorf("デプロイの取得: %w", err)
	}

	var failures []error
	for _, deployment := range deployments {
		observation, err := svc.observer.Observe(ctx, deployment)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s の確認: %w", deployment.Name, err))
			continue
		}
		// 状態の判定は Deployment 自身が行う
		previous := deployment.Pods
		deployment.ObservePods(observation, svc.now())
		// 3 秒ごとに全件を書くと DB の負荷になるので、変わっていなければ書かない
		if svc.initialized && deployment.Pods.SameAs(previous) {
			continue
		}
		if err := svc.store.SavePods(ctx, deployment); err != nil {
			failures = append(failures, fmt.Errorf("%s の保存: %w", deployment.Name, err))
		}
	}
	// 1 回目で確認できなかった行は、後の回で変わったときに書かれる
	svc.initialized = true
	return errors.Join(failures...)
}
