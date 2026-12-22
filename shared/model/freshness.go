package model

import (
	"context"
	"errors"
)

// ErrNeedLive は、手元の写しで見た限り、書く必要があることを表す。API を読み直してから判断し直す合図で、失敗ではない。
var ErrNeedLive = errors.New("手元の写しだけでは決められません")

// cachedKey は、写しを読んでよい context の印。
type cachedKey struct{}

// ReadsCache は、Kubernetes を、手元の写し(watch で受け取ったもの)から読んでよい context かを返す。
func ReadsCache(ctx context.Context) bool {
	return ctx.Value(cachedKey{}) != nil
}

// CachedFirst は、まず手元の写しを読んで work を動かし、書く必要があったとき(ErrNeedLive)だけ、API を読んで動かし直す。
//
// 写しは少し古いことがある。写しを見て書くと、もう変わったものを上書きしたり、まだあるものを消えたと取り違えたりする。
// そこで、写しは「何もしなくてよい」と判断するためだけに使う。写しが古くても、反映が少し遅れるだけになる。
func CachedFirst(ctx context.Context, work func(ctx context.Context) error) error {
	err := work(context.WithValue(ctx, cachedKey{}, true))
	if errors.Is(err, ErrNeedLive) {
		return work(ctx)
	}
	return err
}

// RequireLive は、書く直前に呼ぶ。写しを読んだ判断なら ErrNeedLive を返して、書かせない。
func RequireLive(ctx context.Context) error {
	if ReadsCache(ctx) {
		return ErrNeedLive
	}
	return nil
}
