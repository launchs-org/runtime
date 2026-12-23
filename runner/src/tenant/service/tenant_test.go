package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/runner/tenant/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeTenantStore は、メモリの中に Tenant を持つ TenantStore の偽物。呼ばれた順番と受け取った値を記録する。
type fakeTenantStore struct {
	tenants   []model.Tenant
	calls     []string
	lastLimit int
	lastAfter *model.TenantCursor
	failWith  error // 設定すると、どの操作もこのエラーで失敗する
}

// Create は Tenant を記録する。
func (fake *fakeTenantStore) Create(_ context.Context, tenant model.Tenant) error {
	fake.calls = append(fake.calls, "create")
	if fake.failWith != nil {
		return fake.failWith
	}
	fake.tenants = append(fake.tenants, tenant)
	return nil
}

// Get は ID で探す。
func (fake *fakeTenantStore) Get(_ context.Context, id sharedmodel.TenantID) (model.Tenant, error) {
	fake.calls = append(fake.calls, "get")
	if fake.failWith != nil {
		return model.Tenant{}, fake.failWith
	}
	for _, tenant := range fake.tenants {
		if tenant.ID() == id {
			return tenant, nil
		}
	}
	return model.Tenant{}, rule.ErrTenantNotFound
}

// List は、受け取った cursor と件数を記録して、cursor の次から返す。
func (fake *fakeTenantStore) List(_ context.Context, after *model.TenantCursor, limit int) ([]model.Tenant, error) {
	fake.calls = append(fake.calls, "list")
	fake.lastLimit, fake.lastAfter = limit, after
	if fake.failWith != nil {
		return nil, fake.failWith
	}
	start := 0
	if after != nil {
		for index, tenant := range fake.tenants {
			if tenant.ID() == after.ID {
				start = index + 1
			}
		}
	}
	end := min(start+limit, len(fake.tenants))
	return fake.tenants[start:end], nil
}

// Update は、change を適用して保存する。change が失敗したら、何も保存しない。
func (fake *fakeTenantStore) Update(_ context.Context, id sharedmodel.TenantID, change func(*model.Tenant) error) (model.Tenant, error) {
	fake.calls = append(fake.calls, "update")
	if fake.failWith != nil {
		return model.Tenant{}, fake.failWith
	}
	for index := range fake.tenants {
		if fake.tenants[index].ID() != id {
			continue
		}
		updated := fake.tenants[index]
		if err := change(&updated); err != nil {
			return model.Tenant{}, err
		}
		fake.tenants[index] = updated
		return updated, nil
	}
	return model.Tenant{}, rule.ErrTenantNotFound
}

// newTestTenantService は、ID が連番の UUID(cursor が UUID を求めるため)に決まり、時計が止まった service を作る。
func newTestTenantService(store *fakeTenantStore) *TenantService {
	counter := 0
	newID := func() (sharedmodel.TenantID, error) {
		counter++
		return sharedmodel.TenantID(fmt.Sprintf("00000000-0000-7000-8000-%012d", counter)), nil
	}
	now := func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }
	defaults := sharedmodel.Quota{CPUMillis: 2000, MemoryMiB: 4096, EphemeralStorageMiB: 10240, VolumeGiB: 50, Workloads: 10}
	return NewTenantService(store, newID, now, defaults)
}

// intPointer は、テストで値を指す整数のポインターを作る。
func intPointer(value int) *int { return &value }

// TestTenantService_Create は、作成の手順を確かめる。
func TestTenantService_Create(test *testing.T) {
	test.Run("既定値を補って保存し、creating の Tenant を返す。status 列は書かない", func(test *testing.T) {
		store := &fakeTenantStore{}
		tenant, err := newTestTenantService(store).Create(test.Context(), "org-1", model.QuotaInput{MemoryMiB: intPointer(1024)})
		if err != nil {
			test.Fatal(err)
		}
		if tenant.Quota().MemoryMiB != 1024 || tenant.Quota().CPUMillis != 2000 || tenant.Status() != model.TenantCreating {
			test.Errorf("既定値の補いが違います: %+v", tenant.Record())
		}
		if len(store.tenants) != 1 || store.tenants[0].Record().Status != nil {
			test.Error("保存した行の status は NULL のはずです")
		}
	})
	test.Run("name や上限が不正なら、保存せずに断る", func(test *testing.T) {
		for _, input := range []struct {
			name  string
			quota model.QuotaInput
		}{{"", model.QuotaInput{}}, {"ok", model.QuotaInput{Workloads: intPointer(-1)}}} {
			store := &fakeTenantStore{}
			var inputErr *rule.InputError
			if _, err := newTestTenantService(store).Create(test.Context(), input.name, input.quota); !errors.As(err, &inputErr) {
				test.Errorf("InputError のはずが %v でした", err)
			}
			if len(store.calls) != 0 {
				test.Errorf("保存を呼ばないはずが %v でした", store.calls)
			}
		}
	})
	test.Run("保存の失敗は、包んで返す", func(test *testing.T) {
		boom := errors.New("DB が落ちました")
		store := &fakeTenantStore{failWith: boom}
		if _, err := newTestTenantService(store).Create(test.Context(), "org-1", model.QuotaInput{}); !errors.Is(err, boom) {
			test.Errorf("元のエラーを包むはずが %v でした", err)
		}
	})
	test.Run("ID の発行の失敗は、保存せずに返す", func(test *testing.T) {
		store := &fakeTenantStore{}
		svc := NewTenantService(store, func() (sharedmodel.TenantID, error) { return "", errors.New("乱数が足りません") },
			time.Now, sharedmodel.Quota{})
		if _, err := svc.Create(test.Context(), "org-1", model.QuotaInput{}); err == nil || len(store.calls) != 0 {
			test.Errorf("失敗して保存しないはずが %v、%v でした", err, store.calls)
		}
	})
}

// TestTenantService_Get は、取得を確かめる。
func TestTenantService_Get(test *testing.T) {
	store := &fakeTenantStore{}
	svc := newTestTenantService(store)
	created, err := svc.Create(test.Context(), "org-1", model.QuotaInput{})
	if err != nil {
		test.Fatal(err)
	}
	if got, err := svc.Get(test.Context(), created.ID()); err != nil || got.Name() != "org-1" {
		test.Errorf("取得できるはずが %v、%v でした", got, err)
	}
	if _, err := svc.Get(test.Context(), "none"); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("ErrTenantNotFound のはずが %v でした", err)
	}
	if _, err := svc.Delete(test.Context(), created.ID()); err != nil {
		test.Fatal(err)
	}
	if got, err := svc.Get(test.Context(), created.ID()); err != nil || got.Status() != model.TenantDeleting {
		test.Errorf("削除中でも返し、deleting のはずが %v、%v でした", got.Status(), err)
	}
}

// TestTenantService_Update は、変更を確かめる。
func TestTenantService_Update(test *testing.T) {
	store := &fakeTenantStore{}
	svc := newTestTenantService(store)
	created, _ := svc.Create(test.Context(), "org-1", model.QuotaInput{})
	name := "renamed"

	updated, err := svc.Update(test.Context(), created.ID(), model.TenantChange{Name: &name})
	if err != nil || updated.Name() != "renamed" || updated.Quota().CPUMillis != 2000 {
		test.Errorf("name だけが変わるはずが %v、%v でした", updated.Record(), err)
	}
	var inputErr *rule.InputError
	if _, err := svc.Update(test.Context(), created.ID(), model.TenantChange{}); !errors.As(err, &inputErr) {
		test.Errorf("何も送らなければ InputError のはずが %v でした", err)
	}
	if _, err := svc.Update(test.Context(), "none", model.TenantChange{Name: &name}); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("ErrTenantNotFound のはずが %v でした", err)
	}
	if _, err := svc.Delete(test.Context(), created.ID()); err != nil {
		test.Fatal(err)
	}
	if _, err := svc.Update(test.Context(), created.ID(), model.TenantChange{Name: &name}); !errors.Is(err, rule.ErrTenantDeleting) {
		test.Errorf("削除中は ErrTenantDeleting のはずが %v でした", err)
	}
}

// TestTenantService_Delete は、削除の受け付けを確かめる。
func TestTenantService_Delete(test *testing.T) {
	store := &fakeTenantStore{}
	svc := newTestTenantService(store)
	created, _ := svc.Create(test.Context(), "org-1", model.QuotaInput{})

	first, err := svc.Delete(test.Context(), created.ID())
	if err != nil || first.Status() != model.TenantDeleting {
		test.Fatalf("deleting のはずが %v、%v でした", first.Status(), err)
	}
	if again, err := svc.Delete(test.Context(), created.ID()); err != nil || !again.Record().DeleteRequestedAt.Equal(*first.Record().DeleteRequestedAt) {
		test.Errorf("2 回目も成功し、時刻は変わらないはずが %v でした", err)
	}
	if _, err := svc.Delete(test.Context(), "none"); !errors.Is(err, rule.ErrTenantNotFound) {
		test.Errorf("ErrTenantNotFound のはずが %v でした", err)
	}
	store.failWith = errors.New("DB が落ちました")
	if _, err := svc.Delete(test.Context(), created.ID()); !errors.Is(err, store.failWith) {
		test.Errorf("失敗を包んで返すはずが %v でした", err)
	}
}

// TestTenantService_List は、ページ分けを確かめる。
func TestTenantService_List(test *testing.T) {
	store := &fakeTenantStore{}
	svc := newTestTenantService(store)
	for range 3 {
		if _, err := svc.Create(test.Context(), "org", model.QuotaInput{}); err != nil {
			test.Fatal(err)
		}
	}
	first, err := svc.List(test.Context(), 2, "")
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" || store.lastLimit != 3 {
		test.Fatalf("2 件と続きの cursor のはずが %d 件、%q、読んだ件数 %d、%v でした", len(first.Items), first.NextCursor, store.lastLimit, err)
	}
	second, err := svc.List(test.Context(), 2, first.NextCursor)
	if err != nil || len(second.Items) != 1 || second.NextCursor != "" || second.Items[0].ID() != "00000000-0000-7000-8000-000000000003" {
		test.Errorf("最後の 1 件で cursor が空のはずが %d 件、%q、%v でした", len(second.Items), second.NextCursor, err)
	}
}

// TestTenantService_ListEdges は、件数がちょうど limit のときと、不正な cursor、保存の失敗を確かめる。
func TestTenantService_ListEdges(test *testing.T) {
	store := &fakeTenantStore{}
	svc := newTestTenantService(store)
	for range 3 {
		if _, err := svc.Create(test.Context(), "org", model.QuotaInput{}); err != nil {
			test.Fatal(err)
		}
	}
	exact, err := svc.List(test.Context(), 3, "")
	if err != nil || len(exact.Items) != 3 || exact.NextCursor != "" {
		test.Errorf("件数がちょうど limit のときは続きが無いはずが %q、%v でした", exact.NextCursor, err)
	}
	if _, err := svc.List(test.Context(), 2, "broken"); !errors.Is(err, rule.ErrInvalidCursor) {
		test.Errorf("壊れた cursor は ErrInvalidCursor のはずが %v でした", err)
	}
	var inputErr *rule.InputError
	if _, err := svc.List(test.Context(), 0, ""); !errors.As(err, &inputErr) {
		test.Errorf("limit が 0 なら InputError のはずが %v でした", err)
	}
	store.failWith = errors.New("DB が落ちました")
	if _, err := svc.List(test.Context(), 2, ""); !errors.Is(err, store.failWith) {
		test.Errorf("失敗を包んで返すはずが %v でした", err)
	}
}
