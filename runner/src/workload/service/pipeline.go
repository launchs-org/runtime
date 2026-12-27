package service

import (
	"context"
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// pipelineResolveTimeout は、全部の step のイメージを digest に固定するのに使える時間。
// step の数だけレジストリに問い合わせるので、応答の書き込みの上限(30 秒)より前に打ち切る
// (作ったのに応答が届かない、ということを避けるため)。
const pipelineResolveTimeout = 20 * time.Second

// PipelineStore は、service が必要とするパイプラインの保存の操作(repository が満たす)。
type PipelineStore interface {
	// Create は、上限と name を確かめて、パイプライン、workspace、全部の step を1つのトランザクションで保存する。
	Create(ctx context.Context, pipeline model.Pipeline, specs []model.SpecRecord) error
	// Get はパイプラインを読む。無ければ model.ErrPipelineNotFound。
	Get(ctx context.Context, id sharedmodel.PipelineID) (model.Pipeline, error)
	// List は、Tenant の中のパイプラインを、作った順に返す。Tenant が無ければ rule.ErrTenantNotFound。
	List(ctx context.Context, tenantID sharedmodel.TenantID, after *model.PipelineCursor, limit int) ([]model.Pipeline, error)
	// Delete は、ロックしたパイプラインに change を適用し、削除の受け付けを step と workspace にも書く。
	Delete(ctx context.Context, id sharedmodel.PipelineID, change func(pipeline *model.Pipeline)) (model.Pipeline, error)
}

// PipelineService は、パイプラインの作成、取得、一覧、削除の手順を組み立てる。
type PipelineService struct {
	store         PipelineStore
	tenants       TenantChecker
	images        ImageResolver
	sealer        SecretSealer
	newPipelineID func() (sharedmodel.PipelineID, error)
	newWorkloadID func() (sharedmodel.WorkloadID, error)
	now           func() time.Time
	limits        rule.Limits
}

// PipelineDependencies は、PipelineService が使う部品。
type PipelineDependencies struct {
	Store         PipelineStore
	Tenants       TenantChecker
	Images        ImageResolver
	Sealer        SecretSealer
	NewPipelineID func() (sharedmodel.PipelineID, error)
	NewWorkloadID func() (sharedmodel.WorkloadID, error)
	Now           func() time.Time
	Limits        rule.Limits
}

// NewPipelineService は PipelineService を作る。
func NewPipelineService(deps PipelineDependencies) *PipelineService {
	return &PipelineService{
		store: deps.Store, tenants: deps.Tenants, images: deps.Images, sealer: deps.Sealer,
		newPipelineID: deps.NewPipelineID, newWorkloadID: deps.NewWorkloadID, now: deps.Now, limits: deps.Limits,
	}
}

// Create は、全部の step を確かめてから、パイプラインを作る。定義は保存せず、渡された 1 回分だけを持つ。
// 手順は Workload の作成と同じで、入力の確認 → Tenant の確認 → 全部の step のイメージの固定 → 保存。
func (svc *PipelineService) Create(ctx context.Context, tenantID sharedmodel.TenantID, input model.PipelineInput) (model.Pipeline, error) {
	id, err := svc.newPipelineID()
	if err != nil {
		return model.Pipeline{}, fmt.Errorf("パイプラインの ID の発行: %w", err)
	}
	request, err := model.NewPipelineRequest(id, input, svc.limits)
	if err != nil {
		return model.Pipeline{}, err
	}
	if err := svc.tenants.CheckTenant(ctx, tenantID); err != nil {
		return model.Pipeline{}, fmt.Errorf("Tenant の確認: %w", err)
	}
	digests, err := svc.resolveSteps(ctx, request.Steps())
	if err != nil {
		return model.Pipeline{}, err
	}
	stepIDs := make([]sharedmodel.WorkloadID, len(request.Steps()))
	for index := range stepIDs {
		if stepIDs[index], err = svc.newWorkloadID(); err != nil {
			return model.Pipeline{}, fmt.Errorf("Workload の ID の発行: %w", err)
		}
	}
	now := svc.now()
	pipeline := model.NewPipeline(tenantID, request, stepIDs, now)
	specs := make([]model.SpecRecord, 0, len(stepIDs))
	for index, step := range request.Steps() {
		// 秘密の値は、その step の Workload の ID と版に結び付けて暗号化するので、他の step では復号できない
		record, err := step.Spec().Publish(model.InitialSpecVersion, digests[index], now).Record(stepIDs[index], svc.sealer.Seal)
		if err != nil {
			return model.Pipeline{}, fmt.Errorf("Spec の保存の準備: %w", err)
		}
		specs = append(specs, record)
	}
	if err := svc.store.Create(ctx, pipeline, specs); err != nil {
		return model.Pipeline{}, fmt.Errorf("パイプラインの保存: %w", err)
	}
	return pipeline, nil
}

// resolveSteps は、全部の step のイメージを digest に固定する。
// 認証の無い同じイメージは、1回だけ問い合わせる(同じパイプラインの中で、step によって中身が違わないようにもなる)。
func (svc *PipelineService) resolveSteps(ctx context.Context, steps []model.WorkloadRequest) ([]rule.ImageDigest, error) {
	ctx, cancel := context.WithTimeout(ctx, pipelineResolveTimeout)
	defer cancel()
	resolved := map[rule.ImageRef]rule.ImageDigest{}
	digests := make([]rule.ImageDigest, len(steps))
	for index, step := range steps {
		spec := step.Spec()
		if digest, found := resolved[spec.Image()]; found && spec.PullAuth() == nil {
			digests[index] = digest
			continue
		}
		digest, err := resolveImage(ctx, svc.images, spec.Image(), spec.PullAuth(), fmt.Sprintf("steps[%d].spec.image", index))
		if err != nil {
			return nil, err
		}
		digests[index] = digest
		if spec.PullAuth() == nil {
			resolved[spec.Image()] = digest
		}
	}
	return digests, nil
}

// Get はパイプラインを返す。削除中でも返す(状態は deleting になる)。
func (svc *PipelineService) Get(ctx context.Context, id sharedmodel.PipelineID) (model.Pipeline, error) {
	pipeline, err := svc.store.Get(ctx, id)
	if err != nil {
		return model.Pipeline{}, fmt.Errorf("パイプラインの取得: %w", err)
	}
	return pipeline, nil
}

// List は、Tenant の中のパイプラインを作った順に、1ページ分返す。1件多く読んで、続きがあるかを知る。
func (svc *PipelineService) List(ctx context.Context, tenantID sharedmodel.TenantID, limit int, cursor string) (model.PipelinePage, error) {
	if limit < 1 {
		return model.PipelinePage{}, rule.NewInputError("limit", "1 以上にしてください")
	}
	var after *model.PipelineCursor
	if cursor != "" {
		decoded, err := model.DecodePipelineCursor(cursor)
		if err != nil {
			return model.PipelinePage{}, err
		}
		after = &decoded
	}
	pipelines, err := svc.store.List(ctx, tenantID, after, limit+1)
	if err != nil {
		return model.PipelinePage{}, fmt.Errorf("パイプラインの一覧の取得: %w", err)
	}
	page := model.PipelinePage{Items: pipelines}
	if len(pipelines) > limit {
		page.Items = pipelines[:limit]
		page.NextCursor = page.Items[limit-1].Cursor().Encode()
	}
	return page, nil
}

// Delete は、削除を受け付ける。実行中なら中止になる。削除中でも成功にする。
func (svc *PipelineService) Delete(ctx context.Context, id sharedmodel.PipelineID) (model.Pipeline, error) {
	pipeline, err := svc.store.Delete(ctx, id, func(pipeline *model.Pipeline) {
		pipeline.RequestDelete(svc.now())
	})
	if err != nil {
		return model.Pipeline{}, fmt.Errorf("パイプラインの削除の受け付け: %w", err)
	}
	return pipeline, nil
}
