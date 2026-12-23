package model

import (
	"math"

	"github.com/launchs-org/runner/base/rule"
)

// SpecVersion は、Spec の版の番号。巻き戻しなどで、指された版として受け取る。
type SpecVersion int

// NewSpecVersion は、指された版の番号を確かめて作る。
//   - 省かれた(nil)か 1 未満: 入力の誤り(InputError)
//   - DB の版(int32)を超える: そんな版は作れないので、ErrSpecNotFound(DB への問い合わせが失敗して 500 になるのを防ぐ)
func NewSpecVersion(value *int) (SpecVersion, error) {
	if value == nil {
		return 0, rule.NewInputError("version", "必須です")
	}
	if *value < 1 {
		return 0, rule.NewInputError("version", "1 以上にしてください")
	}
	if *value > math.MaxInt32 {
		return 0, ErrSpecNotFound
	}
	return SpecVersion(*value), nil
}

// Int は、版の番号を int で返す。
func (version SpecVersion) Int() int {
	return int(version)
}
