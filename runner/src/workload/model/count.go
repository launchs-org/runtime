package model

import "github.com/launchs-org/runner/base/rule"

// maxStopGraceSeconds は、止めるときの猶予の上限。変えられない(concepts.md)。
const maxStopGraceSeconds = 300

// Count は Workload の台数。0 は停止。
type Count int

// NewCount は台数を確かめて作る。省かれたとき(raw が nil)は断る。
func NewCount(raw *int, limits rule.Limits) (Count, error) {
	if message := countProblem(raw, limits); message != "" {
		return 0, rule.NewInputError("count", message)
	}
	return Count(*raw), nil
}

// countProblem は、台数の決まりを破っている理由を返す。守っていれば空。
func countProblem(raw *int, limits rule.Limits) string {
	if raw == nil {
		return "必須です"
	}
	return rule.Range(*raw, 0, limits.MaxCount)
}

// Int は台数を int で返す。
func (count Count) Int() int {
	return int(count)
}
