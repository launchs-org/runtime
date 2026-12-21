//go:build dbtest

package database

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/launchs-org/migration/testdb"
)

// testLeaderOptions は、テストでは間隔を短くして、交代を早く確かめるための設定を返す。
func testLeaderOptions() LeaderOptions {
	return LeaderOptions{
		RetryInterval: 100 * time.Millisecond,
		CheckInterval: 100 * time.Millisecond,
	}
}

// leaderUnderTest は Run を別の goroutine で動かし、リーダーかどうかを外から見られるようにする。
type leaderUnderTest struct {
	isLeader     atomic.Bool
	becameLeader chan struct{} // リーダーになるたびに知らせる
	lostLeader   chan struct{} // リーダーでなくなるたびに知らせる
	stop         context.CancelFunc
	done         chan error
}

// startLeader は、別のコネクションプールを持つサービスを1台起動したことにする。
func startLeader(test *testing.T, databaseURL, name string) *leaderUnderTest {
	test.Helper()
	db, err := Open(databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	leader, err := NewLeader(db, name, testLeaderOptions())
	if err != nil {
		test.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	subject := &leaderUnderTest{
		becameLeader: make(chan struct{}, 10),
		lostLeader:   make(chan struct{}, 10),
		stop:         cancel,
		done:         make(chan error, 1),
	}
	go func() {
		subject.done <- leader.Run(ctx, func(leaderCtx context.Context) error {
			subject.isLeader.Store(true)
			subject.becameLeader <- struct{}{}
			<-leaderCtx.Done()
			subject.isLeader.Store(false)
			subject.lostLeader <- struct{}{}
			return nil
		})
	}()
	test.Cleanup(func() {
		cancel()
		if err := <-subject.done; err != nil {
			test.Errorf("リーダーの選出がエラーで終わりました: %v", err)
		}
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
	})
	return subject
}

// waitLeader は、リーダーになったという知らせを、上限時間まで待つ。
func waitLeader(test *testing.T, subject *leaderUnderTest, label string) {
	test.Helper()
	select {
	case <-subject.becameLeader:
	case <-time.After(10 * time.Second):
		test.Fatalf("%s がリーダーになりませんでした", label)
	}
}

func TestLeader_OnlyOneAtATime(test *testing.T) {
	databaseURL := testdb.Create(test)

	first := startLeader(test, databaseURL, "reconciler")
	waitLeader(test, first, "1台目")

	second := startLeader(test, databaseURL, "reconciler")
	// 2台目は、試し直す間隔の何倍待ってもリーダーにならない
	time.Sleep(10 * testLeaderOptions().RetryInterval)
	if second.isLeader.Load() {
		test.Fatal("1台目がリーダーなのに、2台目もリーダーになりました")
	}

	// 1台目が止まると、2台目がリーダーになる
	first.stop()
	if err := <-first.done; err != nil {
		test.Fatalf("1台目の停止でエラーが返りました: %v", err)
	}
	first.done <- nil // Cleanup でもう一度受け取るので戻しておく
	waitLeader(test, second, "2台目")
}

func TestLeader_TakesOverWhenConnectionIsLost(test *testing.T) {
	databaseURL := testdb.Create(test)

	first := startLeader(test, databaseURL, "watcher")
	waitLeader(test, first, "1台目")
	second := startLeader(test, databaseURL, "watcher")

	// リーダーのロックを持つ接続を、PostgreSQL の側から切る(ネットワーク断やマシンの停止の代わり)
	admin, err := Open(databaseURL)
	if err != nil {
		test.Fatal(err)
	}
	terminateLockHolder(test, admin)

	// 1台目は、接続が切れたことに気づいてリーダーをやめる
	select {
	case <-first.lostLeader:
	case <-time.After(10 * time.Second):
		test.Fatal("接続が切れたのに、1台目がリーダーのままです")
	}

	// その後、どちらか1台だけがリーダーになる(どちらになるかは早い者勝ち)
	select {
	case <-first.becameLeader:
	case <-second.becameLeader:
	case <-time.After(10 * time.Second):
		test.Fatal("どちらもリーダーになりませんでした")
	}
	time.Sleep(5 * testLeaderOptions().RetryInterval)
	if first.isLeader.Load() == second.isLeader.Load() {
		test.Errorf("リーダーはちょうど1台のはずが、1台目=%v、2台目=%v でした", first.isLeader.Load(), second.isLeader.Load())
	}
}

func TestLeader_NamesAreIndependent(test *testing.T) {
	databaseURL := testdb.Create(test)

	// 名前が違えば、別々にリーダーになる(reconciler と watcher は互いに邪魔しない)
	reconciler := startLeader(test, databaseURL, "reconciler")
	watcher := startLeader(test, databaseURL, "watcher")
	waitLeader(test, reconciler, "reconciler")
	waitLeader(test, watcher, "watcher")
}

func TestLeader_ReturnsWorkError(test *testing.T) {
	db, err := Open(testdb.Create(test))
	if err != nil {
		test.Fatal(err)
	}
	leader, err := NewLeader(db, "reconciler", testLeaderOptions())
	if err != nil {
		test.Fatal(err)
	}
	workErr := errors.New("仕事の失敗")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// 仕事がエラーを返したら、Run もそのエラーを返す(プロセスを止めて再起動させるため)
	if err := leader.Run(ctx, func(context.Context) error { return workErr }); !errors.Is(err, workErr) {
		test.Errorf("仕事のエラーが返るはずが %v でした", err)
	}
}

// terminateLockHolder は、このデータベースで advisory lock を持つ接続を切る。
func terminateLockHolder(test *testing.T, admin *gorm.DB) {
	test.Helper()
	var terminated []bool
	err := admin.Raw(`
		SELECT pg_terminate_backend(pid)
		FROM pg_locks
		WHERE locktype = 'advisory' AND granted
		  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&terminated).Error
	if err != nil {
		test.Fatal(err)
	}
	if len(terminated) != 1 {
		test.Fatalf("ロックを持つ接続は1本のはずが %d 本でした", len(terminated))
	}
}
