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

// accessSlot は、数える単位(Route と 1 分)。
type accessSlot struct {
	minute time.Time
	route  sharedmodel.RouteID
}

// NewAccessLimiter は AccessLimiter を作る。
func NewAccessLimiter(limit int) *AccessLimiter {
	return &AccessLimiter{limit: limit, minutes: map[time.Time]*minuteCount{}}
}

// Trim は、上限に収まるものだけを、順番のまま返す。まだ数には入れない(書けずに送り直されたとき、二重に数えないため)。
func (limiter *AccessLimiter) Trim(accesses []model.Access) []model.Access {
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	pending := map[accessSlot]int{}
	kept := make([]model.Access, 0, len(accesses))
	for _, access := range accesses {
		slot := accessSlot{minute: access.Time.Truncate(time.Minute), route: access.RouteID}
		written := 0
		if count := limiter.minutes[slot.minute]; count != nil {
			written = count.routes[slot.route]
		}
		if written+pending[slot] >= limiter.limit {
			continue
		}
		pending[slot]++
		kept = append(kept, access)
	}
	return kept
}

// Commit は、書けたものを数に入れ、しばらく書き込みの無い 1 分を忘れる。
func (limiter *AccessLimiter) Commit(accesses []model.Access, now time.Time) {
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	for _, access := range accesses {
		minute := access.Time.Truncate(time.Minute)
		count := limiter.minutes[minute]
		if count == nil {
			count = &minuteCount{routes: map[sharedmodel.RouteID]int{}}
			limiter.minutes[minute] = count
		}
		count.touched = now
		count.routes[access.RouteID]++
	}
	for minute, count := range limiter.minutes {
		if now.Sub(count.touched) > limiterIdle {
			delete(limiter.minutes, minute)
		}
	}
}
