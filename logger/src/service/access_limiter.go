package service

import (
	"sync"
	"time"

	"github.com/launchs-org/logger/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// limiterIdle は、この時間だけ書き込みの無かった「1 分」の数を忘れる(メモリを増やし続けないため)。
const limiterIdle = 10 * time.Minute

// AccessLimiter は、1 つの Route が 1 分に残せるアクセスログの数を抑える。
// 攻撃などで大量に来たとき、1 つの Route が DB を埋めて、ほかの Tenant のログまで書けなくなるのを防ぐため。
//
// 数えるのは、届いた時刻でなく、アクセスの時刻の 1 分。logger が止まった後に何分ぶんもまとめて届いても、捨てないようにする。
// 数はメモリに持つので、logger が複数台なら、全体では台数分まで通る。
type AccessLimiter struct {
	limit   int
	mutex   sync.Mutex
	minutes map[time.Time]*minuteCount // アクセスの時刻の 1 分ごと
}

// minuteCount は、ある 1 分の、Route ごとの数。
type minuteCount struct {
	touched time.Time // 最後に書いた時刻
	routes  map[sharedmodel.RouteID]int
}

// NewAccessLimiter は AccessLimiter を作る。
func NewAccessLimiter(limit int) *AccessLimiter {
	return &AccessLimiter{limit: limit, minutes: map[time.Time]*minuteCount{}}
}

// Reserve は、上限に収まるものだけを、順番のまま返し、数に入れる。
// 書く前に入れるのは、同時に届いた本文が、どれも古い数を見て、上限の何倍も通るのを防ぐため。書けなければ Release で戻す。
func (limiter *AccessLimiter) Reserve(accesses []model.Access, now time.Time) []model.Access {
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	for minute, count := range limiter.minutes {
		if now.Sub(count.touched) > limiterIdle {
			delete(limiter.minutes, minute)
		}
	}
	kept := make([]model.Access, 0, len(accesses))
	for _, access := range accesses {
		minute := access.Time.Truncate(time.Minute)
		count := limiter.minutes[minute]
		if count == nil {
			count = &minuteCount{routes: map[sharedmodel.RouteID]int{}}
			limiter.minutes[minute] = count
		}
		count.touched = now
		if count.routes[access.RouteID] >= limiter.limit {
			continue
		}
		count.routes[access.RouteID]++
		kept = append(kept, access)
	}
	return kept
}

// Release は、書けなかったものを数から戻す(送り直されたとき、二重に数えないため)。
func (limiter *AccessLimiter) Release(accesses []model.Access) {
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	for _, access := range accesses {
		if count := limiter.minutes[access.Time.Truncate(time.Minute)]; count != nil && count.routes[access.RouteID] > 0 {
			count.routes[access.RouteID]--
		}
	}
}
