//go:build dbtest

package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/database"
	"github.com/launchs-org/shared/model"
)

func TestClusterRepository_RecordIfEmpty(test *testing.T) {
	db, err := database.Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	repo := NewClusterRepository(db)
	ctx := context.Background()

	first, _ := model.NewCluster("uid-a", time.Now())
	if err := repo.RecordIfEmpty(ctx, first); err != nil {
		test.Fatalf("1回目の記録に失敗しました: %v", err)
	}
	if err := repo.Verify(ctx, "uid-a"); err != nil {
		test.Fatalf("記録したクラスタと同じなのに通りません: %v", err)
	}

	// 違うクラスタで記録し直そうとしても、最初の記録が残る
	second, _ := model.NewCluster("uid-b", time.Now())
	if err := repo.RecordIfEmpty(ctx, second); err != nil {
		test.Fatalf("2回目の記録でエラーになりました(何もしないはず): %v", err)
	}
	if err := repo.Verify(ctx, "uid-b"); !errors.Is(err, model.ErrClusterMismatch) {
		test.Errorf("最初の記録が残っていれば ErrClusterMismatch のはずが %v でした", err)
	}
}
