package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/launchs-org/reconciler/base/rule"

	"github.com/launchs-org/reconciler/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// fakeMigration は、作り方の移行の Kubernetes と記録の偽物。並べて呼ばれるので、ロックして記録する。
type fakeMigration struct {
	mutex     sync.Mutex
	current   []sharedmodel.WorkloadID       // 作り方が変わっていないもの
	stuck     sharedmodel.WorkloadID         // 入れ替えが終わらないもの
	refused   map[sharedmodel.WorkloadID]int // 反映が失敗する回数
	applied   map[sharedmodel.WorkloadID]int // 反映した回数
	marked    []sharedmodel.WorkloadID
	markErr   error
	running   int // 今、入れ替えの途中の数
	most      int // 同時に入れ替えた数の最大
	unwanted  sharedmodel.WorkloadID
	unchecked sharedmodel.WorkloadID // 確認に失敗するもの
}

func (fake *fakeMigration) Outdated(_ context.Context, workload model.Workload) (bool, error) {
	if workload.ID == fake.unchecked {
		return false, errors.New("読めません")
	}
	return !slices.Contains(fake.current, workload.ID), nil
}

func (fake *fakeMigration) ApplyWorkload(_ context.Context, workload model.Workload, _ model.Opener, _ rule.CreateGuard) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.applied[workload.ID]++
	if fake.applied[workload.ID] == 1 {
		fake.running++
		fake.most = max(fake.most, fake.running)
	}
	if fake.refused[workload.ID] >= fake.applied[workload.ID] {
		return errors.New("Kubernetes が断りました")
	}
	return nil
}

// RolledOut は、2回目の確認で終わったことにする。
func (fake *fakeMigration) RolledOut(_ context.Context, workload model.Workload) (bool, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	done := workload.ID != fake.stuck && workload.ID != fake.unwanted && fake.applied[workload.ID] >= 2
	if done {
		fake.running--
	}
	return done, nil
}

func (fake *fakeMigration) DeleteWorkload(context.Context, model.WorkloadRef) error { return nil }

func (fake *fakeMigration) MarkFailed(_ context.Context, record model.WorkloadRecord) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.marked = append(fake.marked, record.ID)
	return fake.markErr
}

// migrationSource は、unwanted の Workload だけ、あとから変えられたと答える。
type migrationSource struct {
	records  []model.WorkloadRecord
	err      error
	unwanted sharedmodel.WorkloadID
}

func (fake migrationSource) List(context.Context) ([]model.WorkloadRecord, error) {
	return fake.records, fake.err
}

func (fake migrationSource) Wanted(_ context.Context, id sharedmodel.WorkloadID, _ int64) (bool, error) {
	return id != fake.unwanted, nil
}

// settledRecord は、反映が終わっている WorkloadRecord を作る。
func settledRecord(test *testing.T, id string) model.WorkloadRecord {
	test.Helper()
	return workloadRecord(test, id, func(record *model.WorkloadRecord) {
		record.Settled = true
		record.Spec.DeployTimeoutSeconds = 30
	})
}

// TestManifestMigration_ShortTimeout は、下限より短い期限の版でも、下限までは待つことを確かめる。
func TestManifestMigration_ShortTimeout(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		record := settledRecord(test, "short")
		record.Spec.DeployTimeoutSeconds = 1
		fake := &fakeMigration{stuck: "short", applied: map[sharedmodel.WorkloadID]int{}}
		start := time.Now()
		if err := newMigration(test, migrationSource{records: []model.WorkloadRecord{record}}, fake).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if waited := time.Since(start); waited != 30*time.Second || len(fake.marked) != 1 {
			test.Errorf("30 秒待ってから失敗にするはずが %v、%v でした", waited, fake.marked)
		}
	})
}

// newMigration は、2 つずつ置き換える移行を作る。
func newMigration(test *testing.T, source WorkloadSource, fake *fakeMigration) *ManifestMigration {
	test.Helper()
	return NewManifestMigration(source, fake, fake, SecretSource{Open: stepOpener(test)}, MigrationSettings{Parallel: 2, Poll: time.Second, Now: time.Now})
}

// TestManifestMigration_Run は、置き換える対象、同時の数、失敗の記録と、残りが続くことを確かめる。
func TestManifestMigration_Run(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		records := []model.WorkloadRecord{
			settledRecord(test, "same"), settledRecord(test, "stuck"), settledRecord(test, "refused"),
			settledRecord(test, "conflict"), settledRecord(test, "changed"), settledRecord(test, "unreadable"),
			workloadRecord(test, "progressing", nil),
			workloadRecord(test, "deleting", func(record *model.WorkloadRecord) { record.Settled, record.DeleteRequested = true, true }),
			workloadRecord(test, "broken", func(record *model.WorkloadRecord) { record.Settled, record.Spec = true, nil }),
		}
		for index := range 5 {
			records = append(records, settledRecord(test, fmt.Sprintf("plain-%d", index)))
		}
		fake := &fakeMigration{
			current: []sharedmodel.WorkloadID{"same"}, stuck: "stuck", unwanted: "changed", unchecked: "unreadable", applied: map[sharedmodel.WorkloadID]int{},
			refused: map[sharedmodel.WorkloadID]int{"refused": 100, "conflict": 1}, markErr: errors.New("記録できません"),
		}
		if err := newMigration(test, migrationSource{records: records, unwanted: "changed"}, fake).Run(test.Context()); err != nil {
			test.Fatalf("1つの失敗では、エラーにしないはずが %v でした", err)
		}
		slices.Sort(fake.marked)
		if want := []sharedmodel.WorkloadID{"refused", "stuck"}; !slices.Equal(fake.marked, want) {
			test.Errorf("失敗したものだけを記録するはずが %v でした", fake.marked)
		}
		for _, id := range []sharedmodel.WorkloadID{"same", "progressing", "deleting", "broken", "unreadable"} {
			if fake.applied[id] != 0 {
				test.Errorf("%s は置き換えないはずです", id)
			}
		}
		for _, id := range []sharedmodel.WorkloadID{"conflict", "plain-0", "plain-4"} {
			if fake.applied[id] < 2 {
				test.Errorf("%s は入れ替えが終わるまで見るはずが %d 回でした", id, fake.applied[id])
			}
		}
		if fake.applied["refused"] != applyAttempts {
			test.Errorf("断られ続けたら %d 回でやめるはずが %d 回でした", applyAttempts, fake.applied["refused"])
		}
	})
}

// TestManifestMigration_Parallel は、一度に置き換える数を超えないことを確かめる。
func TestManifestMigration_Parallel(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		var records []model.WorkloadRecord
		for index := range 6 {
			records = append(records, settledRecord(test, fmt.Sprintf("plain-%d", index)))
		}
		fake := &fakeMigration{applied: map[sharedmodel.WorkloadID]int{}}
		if err := newMigration(test, migrationSource{records: records}, fake).Run(test.Context()); err != nil {
			test.Fatal(err)
		}
		if fake.most != 2 || len(fake.applied) != 6 {
			test.Errorf("2 つずつ、6 つとも置き換えるはずが、最大 %d、%d 個でした", fake.most, len(fake.applied))
		}
	})
}

// TestManifestMigration_Stopped は、止められたら失敗と記録せずにエラーを返すことと、一覧を読めなければ失敗することを確かめる。
func TestManifestMigration_Stopped(test *testing.T) {
	synctest.Test(test, func(test *testing.T) {
		ctx, cancel := context.WithTimeout(test.Context(), 5*time.Second)
		defer cancel()
		fake := &fakeMigration{stuck: "stuck", applied: map[sharedmodel.WorkloadID]int{}}
		records := []model.WorkloadRecord{settledRecord(test, "stuck")}
		if err := newMigration(test, migrationSource{records: records}, fake).Run(ctx); !errors.Is(err, context.DeadlineExceeded) || len(fake.marked) != 0 {
			test.Errorf("止められたことを返し、失敗とは記録しないはずが %v、%v でした", err, fake.marked)
		}
		if err := newMigration(test, migrationSource{err: errors.New("DB が落ちています")}, fake).Run(test.Context()); err == nil {
			test.Error("一覧を読めなければ失敗するはずです")
		}
	})
}
