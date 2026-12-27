// Package service は、Workload の手順を組み立てる。値の決まりは model に置く。
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// WorkloadStore は、service が必要とする Workload と Spec の保存の操作(repository が満たす)。
type WorkloadStore interface {
	// Create は、1つのトランザクションの中で Tenant をロックし、Workload の数の上限を確かめ、
	// Workload と Spec(v1)を保存する。確認と書き込みを分けないので、同時に作っても上限を超えない。
	// Tenant が無ければ rule.ErrTenantNotFound、削除中なら rule.ErrTenantDeleting、
	// 上限に達していれば model.ErrQuotaExceeded、同じ name があれば model.ErrNameTaken。
	Create(ctx context.Context, workload model.Workload, spec model.SpecRecord) error
	// Get は Workload を読む。無ければ rule.ErrWorkloadNotFound。
	Get(ctx context.Context, id sharedmodel.WorkloadID) (model.Workload, error)
	// List は、Tenant の中の Workload を作った順に、cursor の続きから最大 limit 件返す。Tenant が無ければ rule.ErrTenantNotFound。
	List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.WorkloadCursor, limit int, names []string) ([]model.Workload, error)
	// Update は、1つのトランザクションの中で Tenant と Workload の行をロックして読み、change を適用して保存する。
	// 無ければ rule.ErrWorkloadNotFound。change がエラーを返したら、何も保存しない。
	Update(ctx context.Context, id sharedmodel.WorkloadID, change func(workload *model.Workload) error) (model.Workload, error)
	// Deploy は、1つのトランザクションの中で、Tenant を FOR SHARE、Workload を FOR UPDATE でロックしてから、
	// 今の版と一番大きい版を読んで plan に渡し、plan が返した変更(新しい版の Spec と切り替えた Workload)を保存する。
	// plan が nil を返したら、何も書かない(updated_at も)。無ければ rule.ErrWorkloadNotFound。
	Deploy(ctx context.Context, id sharedmodel.WorkloadID, mounts []sharedmodel.MountRecord, plan func(state model.DeployState) (*model.DeployChange, error)) (model.Workload, error)
	// Rollback は、Update と同じロックの下で、指定した版の Spec の行(無ければ nil)を change に渡す。
	// change が何も変えなかったときは、何も書かない。無ければ rule.ErrWorkloadNotFound。
	Rollback(ctx context.Context, id sharedmodel.WorkloadID, version int, change func(workload *model.Workload, target *model.SpecRecord) error) (model.Workload, error)
	// GetSpec は Spec の1つの版を読む。無ければ model.ErrSpecNotFound(Workload が無ければ rule.ErrWorkloadNotFound)。
	GetSpec(ctx context.Context, id sharedmodel.WorkloadID, version int) (model.Spec, error)
	// ListSpecs は、版の新しい順に、cursor の次から最大 limit 件返す。Workload が無ければ rule.ErrWorkloadNotFound。
	// 中身(env の値と files の中身)の合計が maxContentBytes を超える手前で切る(最低 1 件は返す)。
	// 続きがあれば 2つ目の戻り値が true。
	ListSpecs(ctx context.Context, id sharedmodel.WorkloadID, after *model.SpecCursor, limit int, maxContentBytes int64) ([]model.Spec, bool, error)
}

// TenantChecker は、Workload の作成の前に、Tenant が受け付ける状態かを確かめる操作(repository が満たす)。
// Tenant が無いか削除中なら、レジストリに問い合わせる前に断るために使う。
type TenantChecker interface {
	// CheckTenant は、無ければ rule.ErrTenantNotFound、削除中なら rule.ErrTenantDeleting。
	CheckTenant(ctx context.Context, id sharedmodel.TenantID) error
}

// ImageResolver は、イメージを digest に固定する操作(registry が満たす)。
type ImageResolver interface {
	// Resolve は、イメージを digest つきの形にして返す。auth は、非公開のレジストリに問い合わせる認証情報(無ければ nil)。
	// イメージの書き方が正しくなければ rule.ErrInvalidImage、無ければ rule.ErrImageNotFound、
	// 問い合わせられなければ rule.ErrRegistryUnavailable。
	Resolve(ctx context.Context, image rule.ImageRef, auth *rule.RegistryAuth) (rule.ImageDigest, error)
}

// SecretOpener は、暗号化した秘密の値を復号する操作(shared/secret の Cipher が満たす)。
// 今の版と新しい版の中身を比べるために使う。
type SecretOpener interface {
	// Open は暗号文を、置き場所を確かめて復号する。
	Open(sealed secret.Sealed, slot secret.Slot) (secret.Value, error)
}

// SecretSealer は、秘密の値を暗号化する操作(shared/secret の Cipher が満たす)。
type SecretSealer interface {
	// Seal は値を暗号化する。
	// 暗号文は置き場所に結び付けるので、別の場所に写しても復号できない。
	Seal(value secret.Value, slot secret.Slot) (secret.Sealed, error)
}

// WorkloadService は Workload と Spec の作成、取得、一覧、台数の変更、デプロイ、巻き戻し、削除の手順を組み立てる。
type WorkloadService struct {
	store   WorkloadStore
	tenants TenantChecker
	images  ImageResolver
	sealer  SecretSealer
	opener  SecretOpener
	newID   func() (sharedmodel.WorkloadID, error) // ID の発行(テストで決めた値にできるよう、外から受け取る)
	now     func() time.Time                       // 時計(同上)
	limits  rule.Limits                            // 指定できる値の上限(環境変数)
}

// WorkloadDependencies は、WorkloadService が使う部品。引数が増えすぎないよう、まとめて渡す。
type WorkloadDependencies struct {
	Store   WorkloadStore
	Tenants TenantChecker
	Images  ImageResolver
	Sealer  SecretSealer
	Opener  SecretOpener
	NewID   func() (sharedmodel.WorkloadID, error)
	Now     func() time.Time
	Limits  rule.Limits
}

// NewWorkloadService は WorkloadService を作る。
func NewWorkloadService(deps WorkloadDependencies) *WorkloadService {
	return &WorkloadService{
		store: deps.Store, tenants: deps.Tenants, images: deps.Images, sealer: deps.Sealer, opener: deps.Opener,
		newID: deps.NewID, now: deps.Now, limits: deps.Limits,
	}
}

// Create は、Tenant の中に Workload を作る。Spec は v1 になる。
//
// 手順は、入力の確認 → Tenant の確認 → イメージの digest への固定 → 保存。
// レジストリへの問い合わせは遅いので、DB のトランザクションの外で行う(行ロックを持ったまま待たないため)。
// Tenant が無いか削除中のときは、問い合わせる前に断る。保存のトランザクションの中でも、もう一度確かめる。
// 反映は reconciler が後で行うので、ここでは DB に書くだけで、progressing(count が 0 なら stopped)の Workload を返す。
func (svc *WorkloadService) Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.WorkloadInput) (model.Workload, error) {
	request, err := model.NewWorkloadRequest(input, svc.limits)
	if err != nil {
		return model.Workload{}, err
	}
	if err := svc.tenants.CheckTenant(ctx, tenantID); err != nil {
		return model.Workload{}, fmt.Errorf("Tenant の確認: %w", err)
	}
	digest, err := resolveImage(ctx, svc.images, request.Spec().Image(), request.Spec().PullAuth(), "spec.image")
	if err != nil {
		return model.Workload{}, err
	}
	id, err := svc.newID()
	if err != nil {
		return model.Workload{}, fmt.Errorf("Workload の ID の発行: %w", err)
	}
	now := svc.now()
	workload := model.NewWorkload(id, tenantID, request, now)
	specRecord, err := request.Spec().Publish(model.InitialSpecVersion, digest, now).Record(id, svc.sealer.Seal)
	if err != nil {
		return model.Workload{}, fmt.Errorf("Spec の保存の準備: %w", err)
	}
	if err := svc.store.Create(ctx, workload, specRecord); err != nil {
		return model.Workload{}, fmt.Errorf("Workload の保存: %w", err)
	}
	return workload, nil
}
