package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/shared/model"
)

// 偽物の部品。呼ばれた順番を steps に残し、決めたエラーを返す。

type fakeMigrator struct {
	steps *[]string
	err   error
}

func (fake fakeMigrator) Up(context.Context) error {
	*fake.steps = append(*fake.steps, "migrate")
	return fake.err
}

type fakeIdentifier struct {
	steps *[]string
	uid   string
	err   error
}

func (fake fakeIdentifier) ClusterUID(context.Context) (string, error) {
	*fake.steps = append(*fake.steps, "uid")
	return fake.uid, fake.err
}

type fakeRecorder struct {
	steps    *[]string
	recorded *model.Cluster
	verify   error
}

func (fake fakeRecorder) RecordIfEmpty(_ context.Context, cluster model.Cluster) error {
	*fake.steps = append(*fake.steps, "record")
	*fake.recorded = cluster
	return nil
}

func (fake fakeRecorder) Verify(context.Context, string) error {
	*fake.steps = append(*fake.steps, "verify")
	return fake.verify
}

func TestMigrateService_Run(test *testing.T) {
	fixedNow := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

	test.Run("マイグレーション、ID の取得、記録、確認の順に行う", func(test *testing.T) {
		var steps []string
		var recorded model.Cluster
		svc := NewMigrateService(
			fakeMigrator{steps: &steps},
			fakeIdentifier{steps: &steps, uid: "uid-a"},
			fakeRecorder{steps: &steps, recorded: &recorded},
			func() time.Time { return fixedNow },
		)
		if err := svc.Run(context.Background()); err != nil {
			test.Fatal(err)
		}
		want := []string{"migrate", "uid", "record", "verify"}
		if len(steps) != len(want) {
			test.Fatalf("手順が %v のはずが %v でした", want, steps)
		}
		for index := range want {
			if steps[index] != want[index] {
				test.Fatalf("手順が %v のはずが %v でした", want, steps)
			}
		}
		if recorded.ClusterUID != "uid-a" || !recorded.RecordedAt.Equal(fixedNow) {
			test.Errorf("記録した内容が違います: %+v", recorded)
		}
	})

	test.Run("マイグレーションに失敗したら、クラスタには触れない", func(test *testing.T) {
		var steps []string
		var recorded model.Cluster
		migrateErr := errors.New("SQL の失敗")
		svc := NewMigrateService(
			fakeMigrator{steps: &steps, err: migrateErr},
			fakeIdentifier{steps: &steps, uid: "uid-a"},
			fakeRecorder{steps: &steps, recorded: &recorded},
			time.Now,
		)
		if err := svc.Run(context.Background()); !errors.Is(err, migrateErr) {
			test.Fatalf("マイグレーションのエラーが返るはずが %v でした", err)
		}
		if len(steps) != 1 {
			test.Errorf("マイグレーションの後は何もしないはずが %v でした", steps)
		}
	})

	test.Run("クラスタが違えばエラーを返す", func(test *testing.T) {
		var steps []string
		var recorded model.Cluster
		svc := NewMigrateService(
			fakeMigrator{steps: &steps},
			fakeIdentifier{steps: &steps, uid: "uid-b"},
			fakeRecorder{steps: &steps, recorded: &recorded, verify: model.ErrClusterMismatch},
			time.Now,
		)
		if err := svc.Run(context.Background()); !errors.Is(err, model.ErrClusterMismatch) {
			test.Errorf("ErrClusterMismatch が返るはずが %v でした", err)
		}
	})

	test.Run("クラスタの ID が取れなければエラーを返す", func(test *testing.T) {
		var steps []string
		var recorded model.Cluster
		svc := NewMigrateService(
			fakeMigrator{steps: &steps},
			fakeIdentifier{steps: &steps, err: errors.New("権限が無い")},
			fakeRecorder{steps: &steps, recorded: &recorded},
			time.Now,
		)
		if err := svc.Run(context.Background()); err == nil {
			test.Error("エラーが返るはずが nil でした")
		}
	})
}
