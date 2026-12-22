package model

import "fmt"

// Limits は、PaaS が指定できる値の上限(dev-docs/concepts.md の「指定できる値の上限」)。
// 環境変数で変えられるので、model は決め打ちにせず、外から受け取る。
type Limits struct {
	MaxCount                int // Workload の count
	MaxCPUMillis            int
	MaxMemoryMiB            int
	MaxEphemeralStorageMiB  int
	MaxDeployTimeoutSeconds int
	MaxJobRetries           int // job の retries
	MaxJobTimeoutSeconds    int // job の timeout_seconds
	MaxVolumeGiB            int // Volume の size_gib
}

// maxStopGraceSeconds は、止めるときの猶予の上限。変えられない(concepts.md)。
const maxStopGraceSeconds = 300

// rangeProblem は、値が 1 以上 maximum 以下かを確かめ、外れていれば理由を返す。
func rangeProblem(value, minimum, maximum int) string {
	if value < minimum || value > maximum {
		return fmt.Sprintf("%d 以上 %d 以下にしてください", minimum, maximum)
	}
	return ""
}

// Count は Workload の台数。0 は停止。
type Count int

// NewCount は台数を確かめて作る。省かれたとき(raw が nil)は断る。
func NewCount(raw *int, limits Limits) (Count, error) {
	if message := countProblem(raw, limits); message != "" {
		return 0, newInputError("count", message)
	}
	return Count(*raw), nil
}

// countProblem は、台数の決まりを破っている理由を返す。守っていれば空。
func countProblem(raw *int, limits Limits) string {
	if raw == nil {
		return "必須です"
	}
	return rangeProblem(*raw, 0, limits.MaxCount)
}

// Int は台数を int で返す。
func (count Count) Int() int {
	return int(count)
}
