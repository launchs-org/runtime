package model

import "github.com/launchs-org/runner/base/rule"

// problemList は、Workload の入力の不正を集める入れ物。項目の不正(rule.Problems)に、大きすぎることを足したもの。
type problemList struct {
	rule.Problems
	tooLarge bool // env と files の合計が上限を超えた(他の不正とは別の code で返す)
}

// err は、集めた不正から error を作る。無ければ nil。
// 項目の不正があればそれを返し、無くて大きすぎるだけなら ErrSpecTooLarge を返す。
func (list *problemList) err() error {
	if err := list.Err(); err != nil {
		return err
	}
	if list.tooLarge {
		return ErrSpecTooLarge
	}
	return nil
}
