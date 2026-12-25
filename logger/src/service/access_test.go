package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/logger/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

const testRoute = "0192f3a0-0000-7000-8000-000000000003"

// errAccessDB は、DB が動いていないことを表す。
var errAccessDB = errors.New("DB に書けません")

// fakeAccessStore は、AccessWriter の偽物。
type fakeAccessStore struct {
	owners     map[sharedmodel.RouteID]model.RouteOwner
	ownersErr  error
	inserted   []model.Access
	insertErrs []error // 呼ばれた順に返すエラー(尽きたら nil)
	ensured    []model.Day
}

// InsertAccesses は、決めたエラーを順に返し、エラーが無ければ記録する。
func (fake *fakeAccessStore) InsertAccesses(_ context.Context, accesses []model.Access) error {
	if len(fake.insertErrs) > 0 {
		err := fake.insertErrs[0]
		fake.insertErrs = fake.insertErrs[1:]
		if err != nil {
			return err
		}
	}
	fake.inserted = append(fake.inserted, accesses...)
	return nil
}

// RouteOwners は、決めた持ち主を返す。
func (fake *fakeAccessStore) RouteOwners(context.Context, []sharedmodel.RouteID) (map[sharedmodel.RouteID]model.RouteOwner, error) {
	return fake.owners, fake.ownersErr
}

// EnsurePartitions は、頼まれた日を記録する。
func (fake *fakeAccessStore) EnsurePartitions(_ context.Context, days []model.Day) error {
	fake.ensured = append(fake.ensured, days...)
	return nil
}

// newAccessStore は、testRoute だけがある偽物を作る。
func newAccessStore() *fakeAccessStore {
	return &fakeAccessStore{owners: map[sharedmodel.RouteID]model.RouteOwner{testRoute: {TenantID: testTenant, WorkloadID: testWorkload}}}
}

// newAccessService は、1 分に limit 件までのサービスを作る。
func newAccessService(test *testing.T, store *fakeAccessStore, observer *fakeObserver, limit int) *AccessService {
	test.Helper()
	retention, err := model.NewRetention(7)
	if err != nil {
		test.Fatal(err)
	}
	return NewAccessService(store, model.NewAccessPolicy(retention, true, nil), NewAccessLimiter(limit), testNow, observer)
}

// accessAt は、時刻と Route と Tenant を指定した1件を返す。
func accessAt(moment, route, tenant string) model.RawAccess {
	return model.RawAccess{Time: moment, RouteName: "r-" + route, TenantName: "t-" + tenant, Method: "GET", Host: "h", Path: "/", Status: 200}
}

// TestAccessService_Owners は、DB に無い Route と、持ち主の違うものを捨て、残りに持ち主と向け先を入れることを確かめる。
func TestAccessService_Owners(test *testing.T) {
	store, observer := newAccessStore(), &fakeObserver{}
	const moment = "2026-12-22T11:00:00Z"
	result, err := newAccessService(test, store, observer, 100).Ingest(test.Context(), []model.RawAccess{
		accessAt(moment, testRoute, testTenant),
		accessAt(moment, testRoute, testWorkload), // 別の Tenant
		accessAt(moment, testTenant, testTenant),  // DB に無い Route
	}, 1)
	if err != nil || result != (model.IngestResult{Accepted: 1, Dropped: 3}) {
		test.Fatalf("1 件残し 3 件捨てるはずが %+v %v でした", result, err)
	}
	if len(store.inserted) != 1 || store.inserted[0].Owner.WorkloadID != testWorkload || store.inserted[0].Owner.TenantID != testTenant {
		test.Errorf("持ち主が入っていません: %+v", store.inserted)
	}
	if observer.received != 4 || observer.dropped["unknown_route"] != 2 || observer.dropped["malformed"] != 1 {
		test.Errorf("数えた値が違います: %+v", observer)
	}
}

// TestAccessService_Limit は、1 分の上限を超えた分だけを捨て、別の 1 分のものと、書けなかったものは数えないことを確かめる。
func TestAccessService_Limit(test *testing.T) {
	store, observer := newAccessStore(), &fakeObserver{}
	store.insertErrs = []error{errAccessDB}
	svc := newAccessService(test, store, observer, 2)
	first, second := accessAt("2026-12-22T11:00:01Z", testRoute, testTenant), accessAt("2026-12-22T11:01:01Z", testRoute, testTenant)
	if _, err := svc.Ingest(test.Context(), []model.RawAccess{first, first}, 0); !errors.Is(err, errAccessDB) {
		test.Fatalf("書けなければエラーのはずが %v でした", err)
	}
	result, err := svc.Ingest(test.Context(), []model.RawAccess{first, first, first, second}, 0)
	if err != nil || result != (model.IngestResult{Accepted: 3, Dropped: 1}) {
		test.Fatalf("送り直しは数え直さず、3 件残すはずが %+v %v でした", result, err)
	}
	result, err = svc.Ingest(test.Context(), []model.RawAccess{first, second}, 0)
	if err != nil || result != (model.IngestResult{Accepted: 1, Dropped: 1}) || observer.dropped["rate_limited"] != 2 {
		test.Errorf("前の回の分も数えて、1 件捨てるはずが %+v %v %+v でした", result, err, observer)
	}
}

// TestAccessLimiter_Forget は、しばらく書き込みの無い 1 分を忘れることを確かめる(メモリが増え続けないように)。
func TestAccessLimiter_Forget(test *testing.T) {
	limiter := NewAccessLimiter(1)
	limiter.Reserve([]model.Access{{RouteID: testRoute, Time: testNow()}}, testNow())
	limiter.Reserve([]model.Access{{RouteID: testRoute, Time: testNow().Add(time.Hour)}}, testNow().Add(time.Hour))
	if len(limiter.minutes) != 1 {
		test.Errorf("古い 1 分を忘れるはずが %d 個残っています", len(limiter.minutes))
	}
}

// TestAccessService_Write は、パーティションが無ければ作って書き直し、持ち主を読めなければ失敗にすることを確かめる。
func TestAccessService_Write(test *testing.T) {
	raws := []model.RawAccess{accessAt("2026-12-22T11:00:00Z", testRoute, testTenant)}
	store, observer := newAccessStore(), &fakeObserver{}
	store.insertErrs = []error{model.ErrPartitionMissing}
	if _, err := newAccessService(test, store, observer, 9).Ingest(test.Context(), raws, 0); err != nil {
		test.Fatal(err)
	}
	if len(store.ensured) != 1 || len(store.inserted) != 1 || observer.written != 1 || observer.lag != time.Hour {
		test.Errorf("今日の表を作って書くはずが %+v %+v でした", store, observer)
	}
	failing := &fakeAccessStore{ownersErr: errAccessDB}
	if _, err := newAccessService(test, failing, observer, 9).Ingest(test.Context(), raws, 0); !errors.Is(err, errAccessDB) || observer.failures != 1 {
		test.Errorf("持ち主を読めなければ、送り直してもらうはずが %v(失敗 %d)でした", err, observer.failures)
	}
	empty, err := newAccessService(test, failing, observer, 9).Ingest(test.Context(), nil, 0)
	if err != nil || empty != (model.IngestResult{}) {
		test.Errorf("空なら、DB を使わないはずが %+v %v でした", empty, err)
	}
}

// TestAccessLimiter_Concurrent は、書き終わる前に次が届いても、合わせて上限までしか通さず、戻した分はまた通すことを確かめる。
func TestAccessLimiter_Concurrent(test *testing.T) {
	limiter := NewAccessLimiter(3)
	batch := []model.Access{{RouteID: testRoute, Time: testNow()}, {RouteID: testRoute, Time: testNow()}}
	first, second := limiter.Reserve(batch, testNow()), limiter.Reserve(batch, testNow())
	if len(first) != 2 || len(second) != 1 {
		test.Fatalf("2 件と 1 件のはずが %d 件と %d 件でした", len(first), len(second))
	}
	limiter.Release(first)
	if again := limiter.Reserve(batch, testNow()); len(again) != 2 {
		test.Errorf("戻した 2 件分は通るはずが %d 件でした", len(again))
	}
}
