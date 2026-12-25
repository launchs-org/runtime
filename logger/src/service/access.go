package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/launchs-org/logger/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// AccessWriter は、アクセスログをまとめて書き、Route の持ち主を読む(repository.AccessRepository)。
type AccessWriter interface {
	// InsertAccesses はまとめて書く。全部入るか、全部入らないか。日のパーティションが無ければ model.ErrPartitionMissing を返す。
	InsertAccesses(ctx context.Context, accesses []model.Access) error
	// RouteOwners は、ある Route の持ち主を返す。
	RouteOwners(ctx context.Context, ids []sharedmodel.RouteID) (map[sharedmodel.RouteID]model.RouteOwner, error)
	// EnsurePartitions は日ごとの子の表を、無いものだけ作る。
	EnsurePartitions(ctx context.Context, days []model.Day) error
}

// AccessService は、入口から届いたアクセスログを検証して書く。
type AccessService struct {
	store    AccessWriter
	policy   model.AccessPolicy
	retain   model.Retention
	limiter  *AccessLimiter
	now      func() time.Time
	observer IngestObserver
}

// NewAccessService は AccessService を作る。
func NewAccessService(store AccessWriter, policy model.AccessPolicy, limiter *AccessLimiter, now func() time.Time, observer IngestObserver) *AccessService {
	return &AccessService{store: store, policy: policy, retain: policy.Retention(), limiter: limiter, now: now, observer: observer}
}

// Ingest は、受け取ったものを検証し、通ったものを1回で書く。書けなければエラーを返す(送り直してもらうため)。
func (svc *AccessService) Ingest(ctx context.Context, raws []model.RawAccess, malformed int) (model.IngestResult, error) {
	now := svc.now()
	svc.observer.Received(len(raws) + malformed)
	reasons := map[string]int{}
	if malformed > 0 {
		reasons[model.DropReason(model.ErrMalformed)] = malformed
	}
	accesses := make([]model.Access, 0, len(raws))
	for _, raw := range raws {
		access, err := svc.policy.Build(raw, now)
		if err != nil {
			reasons[model.DropReason(err)]++
			continue
		}
		accesses = append(accesses, access)
	}
	accesses, err := svc.owned(ctx, accesses, reasons)
	if err != nil {
		svc.observer.WriteFailed()
		return model.IngestResult{}, err
	}
	accepted := svc.limiter.Trim(accesses)
	if over := len(accesses) - len(accepted); over > 0 {
		reasons[model.DropReason(model.ErrRateLimited)] = over
	}
	if err := svc.write(ctx, accepted, now); err != nil {
		return model.IngestResult{}, err
	}
	result := model.IngestResult{Accepted: len(accepted)}
	for reason, count := range reasons {
		svc.observer.Dropped(reason, count)
		result.Dropped += count
	}
	return result, nil
}

// owned は、DB にある Route のものだけを、持ち主を入れて返す。送られてきた Tenant と DB の持ち主が違うものも捨てる。
func (svc *AccessService) owned(ctx context.Context, accesses []model.Access, reasons map[string]int) ([]model.Access, error) {
	if len(accesses) == 0 {
		return nil, nil
	}
	ids := make([]sharedmodel.RouteID, 0, len(accesses))
	for _, access := range accesses {
		ids = append(ids, access.RouteID)
	}
	slices.Sort(ids)
	owners, err := svc.store.RouteOwners(ctx, slices.Compact(ids))
	if err != nil {
		return nil, fmt.Errorf("Route の持ち主の取得: %w", err)
	}
	kept := accesses[:0]
	for _, access := range accesses {
		owner, known := owners[access.RouteID]
		if !known || owner.TenantID != access.Tenant {
			reasons[model.DropReason(model.ErrUnknownRoute)]++
			continue
		}
		access.Owner = owner
		kept = append(kept, access)
	}
	return kept, nil
}

// write は書く。日のパーティションが無ければ、保存期間の中の日だけ作って、もう一度書く。書けたら、上限の数に入れる。
func (svc *AccessService) write(ctx context.Context, accesses []model.Access, now time.Time) error {
	if len(accesses) == 0 {
		return nil
	}
	times := make([]time.Time, 0, len(accesses))
	for _, access := range accesses {
		times = append(times, access.Time)
	}
	started := svc.now()
	err := svc.store.InsertAccesses(ctx, accesses)
	if errors.Is(err, model.ErrPartitionMissing) {
		if err = svc.store.EnsurePartitions(ctx, svc.retain.MissingDays(times, now)); err == nil {
			err = svc.store.InsertAccesses(ctx, accesses)
		}
	}
	if err != nil {
		svc.observer.WriteFailed()
		return fmt.Errorf("アクセスログの書き込み: %w", err)
	}
	svc.limiter.Commit(accesses, now)
	svc.observer.Written(svc.now().Sub(started), now.Sub(slices.MinFunc(times, time.Time.Compare)))
	return nil
}
