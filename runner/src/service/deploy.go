package service

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"github.com/launchs-org/runner/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// Deploy は、Workload の中身を新しい Spec に差し替える(デプロイ)。
//
// 手順は、入力の確認 → Workload が変えられるかの確認 → イメージの digest への固定 → 比較と保存。
// レジストリへの問い合わせは遅いので、DB のトランザクションの外で行う(行ロックを持ったまま待たないため)。
// Workload が無いか、削除中(Tenant が削除中も含む)のときは、問い合わせる前に断る。保存のトランザクションの中でも、もう一度確かめる。
// 中身が今の版と同じなら、版を作らず、何も書かずに今の Workload を返す(PaaS が送り直しても、意図しない再起動が起きないようにするため)。
func (svc *WorkloadService) Deploy(ctx context.Context, id sharedmodel.WorkloadID, input model.SpecInput) (model.Workload, error) {
	spec, err := model.NewSpec("", input, svc.limits)
	if err != nil {
		return model.Workload{}, err
	}
	workload, err := svc.store.Get(ctx, id)
	if err != nil {
		return model.Workload{}, fmt.Errorf("Workload の取得: %w", err)
	}
	if err := workload.CheckAcceptsChange(); err != nil {
		return model.Workload{}, err
	}
	digest, err := resolveImage(ctx, svc.images, spec.Image(), "image")
	if err != nil {
		return model.Workload{}, err
	}
	deployed, err := svc.store.Deploy(ctx, id, func(state model.DeployState) (*model.DeployChange, error) {
		return svc.planDeploy(ctx, state, spec, digest)
	})
	if err != nil {
		return model.Workload{}, fmt.Errorf("デプロイの保存: %w", err)
	}
	return deployed, nil
}

// planDeploy は、ロックした後の今の状態から、デプロイで書く内容を決める。同じ中身なら nil(何も書かない)。
// 新しい版の番号は、一番大きい版 + 1。秘密の値の暗号化は、版が決まってから行う(暗号文は版に結び付くので、
// 版が違う置き場所で暗号化すると、復号できなくなる)。
func (svc *WorkloadService) planDeploy(ctx context.Context, state model.DeployState, spec model.Spec, digest model.ImageDigest) (*model.DeployChange, error) {
	now := svc.now()
	workload := state.Workload
	if err := workload.CheckAcceptsChange(); err != nil {
		return nil, err
	}
	published := spec.Publish(state.LatestVersion+1, digest, now)
	if svc.sameAsCurrent(ctx, state, published) {
		return nil, nil
	}
	if err := workload.Deploy(published.Version(), len(published.Ports()) > 0, now); err != nil {
		return nil, err
	}
	record, err := published.Record(workload.ID(), svc.sealer.Seal)
	if err != nil {
		return nil, fmt.Errorf("Spec の保存の準備: %w", err)
	}
	return &model.DeployChange{Workload: workload, Spec: record}, nil
}

// sameAsCurrent は、新しい Spec が、今の版と同じ中身かを返す。
// 今の版の秘密の値を復号できないとき(暗号化の鍵を失ったときなど)は、違う中身とみなして新しい版を作る。
// デプロイし直して復旧できるようにするため。警告には、Workload と版だけを出し、値も鍵も暗号文も出さない。
func (svc *WorkloadService) sameAsCurrent(ctx context.Context, state model.DeployState, published model.Spec) bool {
	current, err := model.RestoreSpecWithSecrets(state.Current, svc.opener.Open)
	if err != nil {
		slog.WarnContext(ctx, "今の版の秘密の値を復号できないので、違う中身とみなします",
			"workload_id", state.Workload.ID().String(), "spec_version", state.Current.Version, "error", err)
		return false
	}
	return current.SameContent(published)
}

// Rollback は、動かす版を、これまでの版のどれかに向け直す。新しい版は作らない。
// 今の版を指したときは、何も書かずに今の Workload を返す。版が無ければ model.ErrSpecNotFound。
// 戻した先の中身は確かめ直さない(ポートを使う Route や Volume の確認は、それらを作る段階で足す)。
func (svc *WorkloadService) Rollback(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.Workload, error) {
	if version < 1 {
		return model.Workload{}, model.NewInputError("version", "1 以上にしてください")
	}
	// DB の版は int32 なので、超える値は「無い版」として扱う(DB への問い合わせが失敗して 500 になるのを防ぐ)
	if version > math.MaxInt32 {
		return model.Workload{}, model.ErrSpecNotFound
	}
	workload, err := svc.store.Rollback(ctx, id, version, func(workload *model.Workload, target *model.SpecRecord) error {
		return workload.Rollback(version, target, svc.now())
	})
	if err != nil {
		return model.Workload{}, fmt.Errorf("巻き戻しの保存: %w", err)
	}
	return workload, nil
}
