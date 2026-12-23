package service

import (
	"math"
	"sync"
	"time"
)

const (
	// keyLimitIdle は、使われない鍵の分を捨てるまでの時間。既定の設定なら、枠は 2 秒で満タンに戻るので、捨てても緩くならない。
	keyLimitIdle = 10 * time.Minute
	// maxKeyFollows は、1つの鍵が同時にできるログの追尾の数。1つの Workload が、runner 全体の枠を使い切らないため。
	maxKeyFollows = 5
)

// keyUsage は、1つの鍵の使い方。
type keyUsage struct {
	tokens  float64   // 今すぐ呼べる回数
	seen    time.Time // tokens を計算した時刻
	follows int       // 追尾の数
}

// KeyLimiter は、Workload の鍵ごとに、呼び出し回数(トークンバケット)と、同時の追尾の数を制限する。
// 数えるのは、この runner の中だけ(dev-docs/concepts.md の「API の呼び出し回数」)。
type KeyLimiter struct {
	rate  float64 // 1 秒に戻る回数
	burst float64 // 一度に呼べる回数
	now   func() time.Time

	lock    sync.Mutex // ここから下を守る
	usages  map[string]*keyUsage
	sweptAt time.Time
}

// NewKeyLimiter は KeyLimiter を作る。rate は 1 秒に呼べる回数、burst は一度に呼べる回数。
func NewKeyLimiter(rate, burst int, now func() time.Time) *KeyLimiter {
	return &KeyLimiter{rate: float64(rate), burst: float64(burst), now: now, usages: map[string]*keyUsage{}, sweptAt: now()}
}

// Allow は、呼び出しを1回数える。超えていれば false と、次に呼べるまでの秒数(1 以上)を返す。
func (limiter *KeyLimiter) Allow(keyID string) (retryAfterSeconds int, allowed bool) {
	limiter.lock.Lock()
	defer limiter.lock.Unlock()
	usage := limiter.usage(keyID)
	if usage.tokens >= 1 {
		usage.tokens--
		return 0, true
	}
	return max(1, int(math.Ceil((1-usage.tokens)/limiter.rate))), false
}

// StartFollow は、追尾の枠を1つ取る。上限なら false。取れたら、終わりに EndFollow を呼ぶ。
func (limiter *KeyLimiter) StartFollow(keyID string) bool {
	limiter.lock.Lock()
	defer limiter.lock.Unlock()
	usage := limiter.usage(keyID)
	if usage.follows >= maxKeyFollows {
		return false
	}
	usage.follows++
	return true
}

// EndFollow は、追尾の枠を返す。
func (limiter *KeyLimiter) EndFollow(keyID string) {
	limiter.lock.Lock()
	defer limiter.lock.Unlock()
	limiter.usage(keyID).follows--
}

// usage は、鍵の使い方を、今の時刻まで進めて返す。lock を持って呼ぶ。
func (limiter *KeyLimiter) usage(keyID string) *keyUsage {
	now := limiter.now()
	limiter.sweep(now)
	usage, found := limiter.usages[keyID]
	if !found {
		usage = &keyUsage{tokens: limiter.burst, seen: now}
		limiter.usages[keyID] = usage
		return usage
	}
	// 時計が戻ったときに、枠を減らさない
	if elapsed := now.Sub(usage.seen).Seconds(); elapsed > 0 {
		usage.tokens = min(limiter.burst, usage.tokens+elapsed*limiter.rate)
	}
	usage.seen = now
	return usage
}

// sweep は、しばらく使われていない鍵の分を捨てる。鍵は版ごとに増えるので、捨てないと溜まり続けるため。
// 毎回全部を見ないよう、間を空ける。
func (limiter *KeyLimiter) sweep(now time.Time) {
	if now.Sub(limiter.sweptAt) < keyLimitIdle {
		return
	}
	limiter.sweptAt = now
	for keyID, usage := range limiter.usages {
		if usage.follows == 0 && now.Sub(usage.seen) >= keyLimitIdle {
			delete(limiter.usages, keyID)
		}
	}
}
