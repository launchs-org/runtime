package e2e

import (
	"testing"
	"time"
)

// pollInterval は状態が変わるのを確かめ直す間隔。
const pollInterval = 500 * time.Millisecond

// eventually は condition が true を返すまで、timeout まで繰り返し確かめる。
// 決まった時間だけ待つ(time.Sleep)と、遅い環境で失敗し、速い環境では無駄に待つので、条件で待つ。
// condition がエラーを返したら、その時点でテストを止める(待っても直らない失敗のため)。
// 時間切れのときは、最後に condition が返した説明を出す。
func eventually(test *testing.T, timeout time.Duration, description string, condition func() (done bool, detail string, err error)) {
	test.Helper()
	deadline := time.Now().Add(timeout)
	lastDetail := ""
	for {
		done, detail, err := condition()
		if err != nil {
			test.Fatalf("%s を待つ間にエラーになりました: %v", description, err)
		}
		if done {
			return
		}
		lastDetail = detail
		if time.Now().After(deadline) {
			test.Fatalf("%s が %s 待っても満たされません(最後の状態: %s)", description, timeout, lastDetail)
		}
		time.Sleep(pollInterval)
	}
}

// consistently は、duration の間、check が true を返し続けることを確かめる。
// 「何も起きない」ことを確かめるときに使う。決まった時間だけ止まる(time.Sleep)のではなく、その間も確かめ続けるので、
// 途中で起きたら、すぐに失敗にできる。
func consistently(test *testing.T, duration time.Duration, description string, check func() (ok bool, detail string)) {
	test.Helper()
	deadline := time.NewTimer(duration)
	defer deadline.Stop()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if ok, detail := check(); !ok {
			test.Fatalf("%s が %s の間続くはずが、途中で崩れました(%s)", description, duration, detail)
		}
		select {
		case <-deadline.C:
			return
		case <-ticker.C:
		}
	}
}
