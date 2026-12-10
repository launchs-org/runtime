package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/shared/model"
)

// fakePodStatusStore は削除中でないデプロイを 1 件持つテスト用の保存先。
type fakePodStatusStore struct {
	saved []model.Deployment // 保存されたデプロイ
	pods  model.PodStatus    // DB に記録されている Pod の起動状態
}

// FindCreated はレプリカ数 2 のデプロイを 1 件返す。
func (store *fakePodStatusStore) FindCreated(context.Context) ([]model.Deployment, error) {
	return []model.Deployment{{Name: "web", Replicas: 2, Status: model.StatusCreated, Pods: store.pods}}, nil
}

// SavePods は保存されたことを記録する。
func (store *fakePodStatusStore) SavePods(_ context.Context, deployment model.Deployment) error {
	store.saved = append(store.saved, deployment)
	store.pods = deployment.Pods
	return nil
}

// fakeObserver は指定した結果を返すテスト用のクラスタ。
type fakeObserver struct {
	observation model.PodObservation // クラスタで見た情報
	err         error                // 確認時のエラー
}

// Observe は設定された結果を返す。
func (observer *fakeObserver) Observe(context.Context, model.Deployment) (model.PodObservation, error) {
	return observer.observation, observer.err
}

// TestRefreshOnlyChanges は 1 回目は全件を書き、その後は変わったときだけ書くことを確認する。
func TestRefreshOnlyChanges(test *testing.T) {
	store := &fakePodStatusStore{}
	observer := &fakeObserver{observation: model.PodObservation{Found: true, Ready: 2, Total: 2}}
	svc := NewPodStatusService(store, observer)

	// 1 回目: DB と同じ状態でも書く
	store.pods = model.PodStatus{Ready: 2, State: model.PodStateRunning}
	if err := svc.Refresh(context.Background()); err != nil || len(store.saved) != 1 {
		test.Fatalf("1 回目: err = %v, saved = %d", err, len(store.saved))
	}
	// 2 回目: 変わっていないので書かない
	if err := svc.Refresh(context.Background()); err != nil || len(store.saved) != 1 {
		test.Fatalf("2 回目: err = %v, saved = %d", err, len(store.saved))
	}
	// 3 回目: 準備できた数が減ったので書く
	observer.observation.Ready = 1
	if err := svc.Refresh(context.Background()); err != nil || len(store.saved) != 2 || store.saved[1].Pods.State != model.PodStateStarting {
		test.Fatalf("3 回目: err = %v, saved = %+v", err, store.saved)
	}
}

// TestRefresh は確認できた場合だけ状態を保存することを確認する。
func TestRefresh(test *testing.T) {
	observerErr := errors.New("cluster error")

	// テストケースの一覧
	testCases := []struct {
		name      string       // ケース名
		observer  fakeObserver // クラスタの状態
		wantState string       // 保存される状態(空なら保存されない)
	}{
		{name: "起動済み", observer: fakeObserver{observation: model.PodObservation{Found: true, Ready: 2, Total: 2}}, wantState: model.PodStateRunning},
		{name: "確認できない場合は保存しない", observer: fakeObserver{err: observerErr}},
	}

	for _, testCase := range testCases {
		test.Run(testCase.name, func(subTest *testing.T) {
			store := &fakePodStatusStore{}
			svc := NewPodStatusService(store, &testCase.observer)

			err := svc.Refresh(context.Background())

			if !errors.Is(err, testCase.observer.err) {
				subTest.Fatalf("err = %v", err)
			}
			if testCase.wantState == "" {
				if len(store.saved) != 0 {
					subTest.Fatalf("saved = %+v", store.saved)
				}
				return
			}
			if len(store.saved) != 1 || store.saved[0].Pods.State != testCase.wantState {
				subTest.Fatalf("saved = %+v", store.saved)
			}
		})
	}
}
