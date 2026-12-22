package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// TestFreshness_CachedFirst は、書く必要があるときだけ、API を読んで動かし直すことを確かめる。
func TestFreshness_CachedFirst(test *testing.T) {
	broken := errors.New("失敗")
	cases := []struct {
		name string
		work func(ctx context.Context) error
		want []bool // 呼ばれるたびの、写しを読んでよいか
		err  error
	}{
		{name: "何もしなくてよければ、写しだけで終わる", work: func(context.Context) error { return nil }, want: []bool{true}},
		{name: "書く必要があれば、API を読んで動かし直す", work: func(ctx context.Context) error {
			if err := RequireLive(ctx); err != nil {
				return fmt.Errorf("更新: %w", err)
			}
			return nil
		}, want: []bool{true, false}},
		{name: "ほかの失敗は、そのまま返す", work: func(context.Context) error { return broken }, want: []bool{true}, err: broken},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			var calls []bool
			err := CachedFirst(test.Context(), func(ctx context.Context) error {
				calls = append(calls, ReadsCache(ctx))
				return testCase.work(ctx)
			})
			if !errors.Is(err, testCase.err) || !slices.Equal(calls, testCase.want) {
				test.Errorf("%v と %v のはずが %v と %v でした", testCase.want, testCase.err, calls, err)
			}
		})
	}
}
