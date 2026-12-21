package model

import (
	"fmt"
	"strings"
)

// FieldProblem は、入力の1つの項目の不正。API の 400 の details になる。
type FieldProblem struct {
	Field   string // 項目の場所(例: quota.cpu_millis)
	Message string // 何が違うか
}

// InputError は、入力が決まりを破っていることを表す(API では 400 invalid_request)。
// 項目ごとの理由をすべて持つので、PaaS は1回で全部を直せる。
type InputError struct {
	Problems []FieldProblem
}

// Error は項目ごとの理由をつないだ文を返す。
func (err *InputError) Error() string {
	parts := make([]string, 0, len(err.Problems))
	for _, problem := range err.Problems {
		parts = append(parts, fmt.Sprintf("%s: %s", problem.Field, problem.Message))
	}
	return "入力が正しくありません(" + strings.Join(parts, "、") + ")"
}

// newInputError は、1つの不正から InputError を作る。
func newInputError(field, message string) *InputError {
	return &InputError{Problems: []FieldProblem{{Field: field, Message: message}}}
}

// NewInputError は、1つの項目の不正から InputError を作る。service と registry など、model の外で入力の不正を返すときに使う。
func NewInputError(field, message string) *InputError {
	return newInputError(field, message)
}

// problemList は、入力の不正を集める入れ物。1つ目で止めず、全部の項目を調べて、PaaS が1回で直せるようにする。
type problemList struct {
	items    []FieldProblem
	tooLarge bool // env と files の合計が上限を超えた(他の不正とは別の code で返す)
}

// add は、項目の不正を1つ足す。
func (list *problemList) add(field, message string) {
	list.items = append(list.items, FieldProblem{Field: field, Message: message})
}

// err は、集めた不正から error を作る。無ければ nil。
// 項目の不正があればそれを返し、無くて大きすぎるだけなら ErrSpecTooLarge を返す。
func (list *problemList) err() error {
	if len(list.items) > 0 {
		return &InputError{Problems: list.items}
	}
	if list.tooLarge {
		return ErrSpecTooLarge
	}
	return nil
}
