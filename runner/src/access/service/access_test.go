package service

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/runner/access/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeStore は、決めたものを返す AccessStore の偽物。
type fakeStore struct {
	checkErr error
	listErr  error
	entries  []model.Entry
	query    model.Query
}

// CheckRoute は、決めたエラーを返す。
func (fake *fakeStore) CheckRoute(context.Context, sharedmodel.RouteID) error { return fake.checkErr }

// List は、条件を記録して、決めたものを返す。
func (fake *fakeStore) List(_ context.Context, query model.Query) ([]model.Entry, error) {
	fake.query = query
	return fake.entries, fake.listErr
}

// TestAccessService_List は、Route で絞って1ページにし、無い Route と読み出しの失敗を返すことを確かめる。
func TestAccessService_List(test *testing.T) {
	errDatabase := errors.New("DB に届きません")
	store := &fakeStore{entries: []model.Entry{{ID: 2}, {ID: 1}}}
	page, err := NewAccessService(store).List(test.Context(), "r-1", model.QueryInput{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" || store.query.RouteID != "r-1" {
		test.Errorf("1 件と続きのはずが %+v %v %+v でした", page, err, store.query)
	}
	if _, err := NewAccessService(&fakeStore{checkErr: model.ErrRouteNotFound}).List(test.Context(), "r-1", model.QueryInput{Limit: 1}); !errors.Is(err, model.ErrRouteNotFound) {
		test.Errorf("ErrRouteNotFound のはずが %v でした", err)
	}
	if _, err := NewAccessService(&fakeStore{listErr: errDatabase}).List(test.Context(), "r-1", model.QueryInput{Limit: 1}); !errors.Is(err, errDatabase) {
		test.Errorf("読み出しの失敗のはずが %v でした", err)
	}
	if _, err := NewAccessService(store).List(test.Context(), "r-1", model.QueryInput{}); err == nil {
		test.Error("件数 0 は断るはずです")
	}
}
