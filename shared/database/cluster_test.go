//go:build dbtest

package database

import (
	"context"
	"errors"
	"testing"

	"github.com/launchs-org/migration/testdb"
	"github.com/launchs-org/shared/model"
)

func TestDatabase_VerifyCluster(test *testing.T) {
	db, err := Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	ctx := context.Background()

	// まだ記録が無ければ、migrate を先に動かすよう知らせる
	if err := VerifyCluster(ctx, db, "uid-a"); !errors.Is(err, model.ErrClusterNotRecorded) {
		test.Fatalf("記録が無いときは ErrClusterNotRecorded のはずが %v でした", err)
	}

	if err := db.Exec("INSERT INTO cluster (id, cluster_uid, recorded_at) VALUES (1, 'uid-a', now())").Error; err != nil {
		test.Fatal(err)
	}
	if err := VerifyCluster(ctx, db, "uid-a"); err != nil {
		test.Errorf("同じクラスタなら通るはずが %v でした", err)
	}
	if err := VerifyCluster(ctx, db, "uid-b"); !errors.Is(err, model.ErrClusterMismatch) {
		test.Errorf("違うクラスタなら ErrClusterMismatch のはずが %v でした", err)
	}
}
