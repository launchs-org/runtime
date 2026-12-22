package service

import (
	"testing"
	"time"
)

// TestKeyLimiter_Allow は、一度に呼べる回数、時間での回復、鍵ごとに別に数えることを確かめる。
func TestKeyLimiter_Allow(test *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	limiter := NewKeyLimiter(5, 10, func() time.Time { return now })
	allowed := func(keyID string, times int) int {
		count := 0
		for range times {
			if _, ok := limiter.Allow(keyID); ok {
				count++
			}
		}
		return count
	}
	if got := allowed("a", 15); got != 10 {
		test.Errorf("一度に 10 回までのはずが %d 回でした", got)
	}
	if seconds, ok := limiter.Allow("a"); ok || seconds != 1 {
		test.Errorf("断って 1 秒待たせるはずが %v、%d でした", ok, seconds)
	}
	if got := allowed("b", 1); got != 1 {
		test.Error("別の鍵は、別に数えるはずです")
	}
	now = now.Add(time.Second)
	if got := allowed("a", 15); got != 5 {
		test.Errorf("1 秒で 5 回戻るはずが %d 回でした", got)
	}
	now = now.Add(time.Hour)
	if got := allowed("a", 15); got != 10 {
		test.Errorf("戻るのは 10 回までのはずが %d 回でした", got)
	}
	now = now.Add(-time.Hour)
	if got := allowed("a", 1); got != 0 {
		test.Error("時計が戻っても、枠は増えないはずです")
	}
}

// TestKeyLimiter_Follow は、同時の追尾が鍵ごとに 5 本までで、終われば空くことを確かめる。
func TestKeyLimiter_Follow(test *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	limiter := NewKeyLimiter(5, 10, func() time.Time { return now })
	for range maxKeyFollows {
		if !limiter.StartFollow("a") {
			test.Fatal("5 本までは始められるはずです")
		}
	}
	// 追尾の間は、長く呼ばれなくても、数を忘れない
	now = now.Add(2 * keyLimitIdle)
	if limiter.StartFollow("a") || !limiter.StartFollow("b") {
		test.Error("6 本目だけを断るはずです")
	}
	limiter.EndFollow("a")
	if !limiter.StartFollow("a") {
		test.Error("終わった分は空くはずです")
	}
}

// TestKeyLimiter_Sweep は、使われなくなった鍵の分を捨てることを確かめる。
func TestKeyLimiter_Sweep(test *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	limiter := NewKeyLimiter(5, 10, func() time.Time { return now })
	limiter.Allow("old")
	now = now.Add(keyLimitIdle)
	limiter.Allow("new")
	if len(limiter.usages) != 1 || limiter.usages["new"] == nil {
		test.Errorf("new だけが残るはずが %d 個でした", len(limiter.usages))
	}
}
