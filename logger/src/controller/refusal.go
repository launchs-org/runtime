package controller

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// refusalInterval は、断ったことの警告を出す間隔。
const refusalInterval = time.Minute

// RefusalWarner は、断った応答(401、413、400、503)を、間引いた警告にしてログに出す。
// Fluent Bit は 4xx を送り直さずに捨てるので、鍵の食い違いなどに気づけないと、ログが失われ続ける。
// 1 件ごとに出すと、止まったときの一斉の送り直しでログが埋まるので、1 分に 1 回、その間の数をまとめる。
type RefusalWarner struct {
	now    func() time.Time // 時計(間引きをテストで決められるよう外から受け取る)
	mutex  sync.Mutex
	last   time.Time
	counts map[int]int // 番号ごとの、まだ警告に出していない数
}

// NewRefusalWarner は RefusalWarner を作る。
func NewRefusalWarner(now func() time.Time) *RefusalWarner {
	return &RefusalWarner{now: now, counts: map[int]int{}}
}

// Refused は、断ったことを1件数える。前に出してから 1 分たっていれば、その間の数をまとめて警告に出す。
// 受け取った中身(利用者のログ)は、ここには渡されない。
func (warner *RefusalWarner) Refused(ctx context.Context, status int) {
	warner.mutex.Lock()
	warner.counts[status]++
	now := warner.now()
	if !warner.last.IsZero() && now.Sub(warner.last) < refusalInterval {
		warner.mutex.Unlock()
		return
	}
	counts := warner.counts
	warner.counts = map[int]int{}
	warner.last = now
	warner.mutex.Unlock()
	// 番号ごとの数は、キーを固定の名前にして渡す(ログの項目が、番号で増えないように)
	slog.WarnContext(ctx, "logger が受け取りを断りました。Fluent Bit が 4xx は捨てるので、続くなら鍵と設定を確かめてください",
		"unauthorized_401", counts[http.StatusUnauthorized], "bad_request_400", counts[http.StatusBadRequest],
		"too_large_413", counts[http.StatusRequestEntityTooLarge], "unavailable_503", counts[http.StatusServiceUnavailable])
}
