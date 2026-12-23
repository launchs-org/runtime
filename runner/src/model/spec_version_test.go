package model

import (
	"errors"
	"math"
	"testing"

	"github.com/launchs-org/runner/base/rule"
)

// TestSpecVersion_New は、指された版の番号の確かめ方(省略、1 未満、int32 を超える値)を確かめる。
func TestSpecVersion_New(test *testing.T) {
	intPointer := func(value int) *int { return &value }
	test.Run("1 以上で int32 に収まれば作れる", func(test *testing.T) {
		for _, value := range []int{1, 7, math.MaxInt32} {
			version, err := NewSpecVersion(intPointer(value))
			if err != nil || version.Int() != value {
				test.Errorf("%d のはずが %d、%v でした", value, version.Int(), err)
			}
		}
	})
	test.Run("省かれたら、必須の入力の誤り", func(test *testing.T) {
		var inputErr *rule.InputError
		if _, err := NewSpecVersion(nil); !errors.As(err, &inputErr) {
			test.Errorf("rule.InputError のはずが %v でした", err)
		}
	})
	test.Run("1 未満は入力の誤り", func(test *testing.T) {
		var inputErr *rule.InputError
		for _, value := range []int{0, -1} {
			if _, err := NewSpecVersion(intPointer(value)); !errors.As(err, &inputErr) {
				test.Errorf("%d は rule.InputError のはずが %v でした", value, err)
			}
		}
	})
	test.Run("int32 を超えたら、無い版", func(test *testing.T) {
		if _, err := NewSpecVersion(intPointer(math.MaxInt32 + 1)); !errors.Is(err, ErrSpecNotFound) {
			test.Errorf("ErrSpecNotFound のはずが %v でした", err)
		}
	})
}
