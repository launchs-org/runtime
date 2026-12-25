// Package service は、使用量の読み出しの手順を組み立てる。
package service

import (
	"context"
	"fmt"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"

	"github.com/launchs-org/runner/usage/model"
)

// UsageStore は、使用量の読み出し(repository が満たす)。
type UsageStore interface {
	// Resources は、今の版の割り当てを返す。Workload が無ければ rule.ErrWorkloadNotFound。
	Resources(ctx context.Context, id sharedmodel.WorkloadID) (model.Resources, error)
	// Points は、間隔ごとの使用量を古い順に返す。
	Points(ctx context.Context, query model.Query) ([]model.Point, error)
}

// UsageService は、使用量の読み出しの手順を組み立てる。
type UsageService struct {
	usage UsageStore
	now   func() time.Time
}

// NewUsageService は UsageService を作る。
func NewUsageService(usage UsageStore, now func() time.Time) *UsageService {
	return &UsageService{usage: usage, now: now}
}

// Read は、Workload の使用量を返す。条件の間違いは rule.InputError、Workload が無ければ rule.ErrWorkloadNotFound。
func (svc *UsageService) Read(ctx context.Context, id sharedmodel.WorkloadID, input model.QueryInput) (model.Usage, error) {
	query, err := model.NewQuery(id, input, svc.now())
	if err != nil {
		return model.Usage{}, err
	}
	resources, err := svc.usage.Resources(ctx, id)
	if err != nil {
		return model.Usage{}, fmt.Errorf("Workload の割り当ての取得: %w", err)
	}
	points, err := svc.usage.Points(ctx, query)
	if err != nil {
		return model.Usage{}, fmt.Errorf("使用量の読み出し: %w", err)
	}
	return model.Usage{Query: query, Resources: resources, Points: points}, nil
}
