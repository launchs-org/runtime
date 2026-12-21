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
