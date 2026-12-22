//go:build dbtest

package database

import (
	"testing"

	"github.com/launchs-org/migration/testdb"
)

// TestOpen_MaxOpenConns は、WithMaxOpenConns で、接続の数の上限が決まることを確かめる。
func TestOpen_MaxOpenConns(test *testing.T) {
	db, err := Open(testdb.Create(test), WithMaxOpenConns(7))
	if err != nil {
		test.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { _ = pool.Close() })
	if got := pool.Stats().MaxOpenConnections; got != 7 {
		test.Errorf("上限は 7 のはずが %d でした", got)
	}
}
