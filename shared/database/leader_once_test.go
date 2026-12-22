//go:build dbtest

package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/launchs-org/migration/testdb"
)

// TestLeader_RunOnce は、1回だけ動くこと、結果を返すこと、別の台がリーダーなら動かさずに失敗することを確かめる。
func TestLeader_RunOnce(test *testing.T) {
	databaseURL := testdb.Create(test)
	db, err := Open(databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	once, err := NewLeader(db, "once", testLeaderOptions())
	if err != nil {
		test.Fatal(err)
	}
	calls := 0
	for _, want := range []error{nil, errors.New("失敗"), context.Canceled} {
		calls = 0
		err := once.RunOnce(test.Context(), time.Second, func(context.Context) error {
			calls++
			return want
		})
		if !errors.Is(err, want) || calls != 1 {
			test.Errorf("1回動いて %v を返すはずが、%d 回で %v でした", want, calls, err)
		}
	}

	other := startLeader(test, databaseURL, "once")
	waitLeader(test, other, "常に動く台")
	calls = 0
	err = once.RunOnce(test.Context(), 300*time.Millisecond, func(context.Context) error {
		calls++
		return nil
	})
	if !errors.Is(err, ErrLeaderBusy) || calls != 0 {
		test.Errorf("動かさずに ErrLeaderBusy のはずが、%d 回で %v でした", calls, err)
	}
}
