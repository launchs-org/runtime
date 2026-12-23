package model

import (
	"math"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/shared/model"
)

// QuotaInput は、API で受け取った上限。送られた項目だけが入り、省かれた項目は nil。
type QuotaInput struct {
	CPUMillis           *int
	MemoryMiB           *int
	EphemeralStorageMiB *int
	VolumeGiB           *int
	Workloads           *int
}

// IsEmpty は、どの項目も送られていないかを返す。
func (input QuotaInput) IsEmpty() bool {
	return input.CPUMillis == nil && input.MemoryMiB == nil && input.EphemeralStorageMiB == nil &&
		input.VolumeGiB == nil && input.Workloads == nil
}

// Overlay は、base に、送られた項目だけを重ねた上限を返す。
// 作るときは base に環境変数の既定値を渡し、変えるときは今の上限を渡す。
// 範囲(0 以上で int32 に収まる)を外れた項目は、すべてまとめて InputError にする。
// DB の列が int32 なのと、負の値は Kubernetes の ResourceQuota に入れられないため。
func (input QuotaInput) Overlay(base model.Quota) (model.Quota, error) {
	result := base
	var problems []rule.FieldProblem
	apply := func(field string, value *int, target *int) {
		if value == nil {
			return
		}
		if *value < 0 || *value > math.MaxInt32 {
			problems = append(problems, rule.FieldProblem{Field: "quota." + field, Message: "0 以上 2147483647 以下にしてください"})
			return
		}
		*target = *value
	}
	apply("cpu_millis", input.CPUMillis, &result.CPUMillis)
	apply("memory_mib", input.MemoryMiB, &result.MemoryMiB)
	apply("ephemeral_storage_mib", input.EphemeralStorageMiB, &result.EphemeralStorageMiB)
	apply("volume_gib", input.VolumeGiB, &result.VolumeGiB)
	apply("workloads", input.Workloads, &result.Workloads)
	if len(problems) > 0 {
		return model.Quota{}, &rule.InputError{Problems: problems}
	}
	return result, nil
}
