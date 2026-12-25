// Package service は、アクセスログの一覧の手順を組み立てる。
package service

import (
	"context"
	"fmt"

	"github.com/launchs-org/runner/access/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// AccessStore は、service が必要とするアクセスログの読み出し(repository が満たす)。
type AccessStore interface {
	// CheckRoute は、Route があるかを確かめる(削除中でもよい)。無ければ model.ErrRouteNotFound。
	CheckRoute(ctx context.Context, id sharedmodel.RouteID) error
	// List は、条件に合うものを、新しい順に、query.Limit より1件多く返す。
	List(ctx context.Context, query model.Query) ([]model.Entry, error)
}

// AccessService は、アクセスログの一覧の手順を組み立てる。
type AccessService struct {
	accesses AccessStore
}

// NewAccessService は AccessService を作る。
func NewAccessService(accesses AccessStore) *AccessService {
	return &AccessService{accesses: accesses}
}

// List は、Route のアクセスログを1ページ分返す。Route の行が消えた後は model.ErrRouteNotFound。
func (svc *AccessService) List(ctx context.Context, id sharedmodel.RouteID, input model.QueryInput) (model.Page, error) {
	query, err := model.NewQuery(id, input)
	if err != nil {
		return model.Page{}, err
	}
	if err := svc.accesses.CheckRoute(ctx, id); err != nil {
		return model.Page{}, fmt.Errorf("Route の取得: %w", err)
	}
	entries, err := svc.accesses.List(ctx, query)
	if err != nil {
		return model.Page{}, fmt.Errorf("アクセスログの読み出し: %w", err)
	}
	return model.NewPage(entries, query.Limit), nil
}
