package database

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrLeaderBusy は、別の台がリーダーのままで、待ってもリーダーになれなかったことを表す。
var ErrLeaderBusy = errors.New("別の台がリーダーとして動いています")

// RunOnce は、リーダーになって work を1回だけ動かし、その結果を返す。wait の間になれなければ ErrLeaderBusy を返す。
// 同じ名前のサービスと同時に動いてはいけない、1回だけの仕事に使う(作り方の移行を、古い reconciler と取り合わないため)。
// 途中でリーダーでなくなったら work の context が終わるので、work のエラーがそのまま返る。
func (leader *Leader) RunOnce(ctx context.Context, wait time.Duration, work func(leaderCtx context.Context) error) error {
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		var workErr error
		acquired, err := leader.runOnce(ctx, func(leaderCtx context.Context) error {
			workErr = work(leaderCtx)
			return workErr
		})
		if err != nil {
			return err
		}
		if acquired {
			// runOnce は、止められたときのエラーを正常とみなす。1回だけの仕事では、終わらなかったことを伝える
			return workErr
		}
		timer := time.NewTimer(leader.retryInterval)
		select {
		case <-timer.C:
		case <-waitCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%s: %w", leader.name, ErrLeaderBusy)
		}
	}
}
