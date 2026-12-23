// Package rule は、どの機能の model も使う、入力の決まり(name、数の範囲、一覧の続き)と、そのエラーを持つ。
// 特定の機能のことは知らない。ここを変えると全部の機能に影響するので、2つ以上の機能で要るものだけを置く。
package rule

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

// NewInputError は、1つの項目の不正から InputError を作る。
func NewInputError(field, message string) *InputError {
	return &InputError{Problems: []FieldProblem{{Field: field, Message: message}}}
}

// Problems は、入力の不正を集める入れ物。1つ目で止めず、全部の項目を調べて、PaaS が1回で直せるようにする。
type Problems struct {
	items []FieldProblem
}

// Add は、項目の不正を1つ足す。
func (list *Problems) Add(field, message string) {
	list.items = append(list.items, FieldProblem{Field: field, Message: message})
}

// Len は、集めた不正の数を返す。
func (list *Problems) Len() int { return len(list.items) }

// Err は、集めた不正から error を作る。無ければ nil。
func (list *Problems) Err() error {
	if len(list.items) == 0 {
		return nil
	}
	return &InputError{Problems: list.items}
}

// Range は、値が minimum 以上 maximum 以下かを確かめ、外れていれば理由を返す。
func Range(value, minimum, maximum int) string {
	if value < minimum || value > maximum {
		return fmt.Sprintf("%d 以上 %d 以下にしてください", minimum, maximum)
	}
	return ""
}
