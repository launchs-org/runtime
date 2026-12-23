package model

import "github.com/launchs-org/runner/base/rule"

// 資源の既定値(dev-docs/concepts.md の「Spec」)。
const (
	defaultCPUMillis           = 250
	defaultMemoryMiB           = 256
	defaultEphemeralStorageMiB = 1024
)

// MinMemoryMiB は、メモリの下限。これより小さいと、コンテナが起動できない(4MiB 以下で実測)。
const MinMemoryMiB = 16

// ResourcesInput は、API で受け取った資源。省かれた項目は nil。
type ResourcesInput struct {
	CPUMillis           *int
	MemoryMiB           *int
	EphemeralStorageMiB *int
}

// Resources は、1つの Instance に確保する資源。
type Resources struct {
	CPUMillis           int // CPU の確保量(1000 = 1 コア)。上限は付けない
	MemoryMiB           int // メモリの確保量と上限
	EphemeralStorageMiB int // 一時的なディスクの確保量と上限
}

// newResources は、資源を確かめて作る。省かれた項目には既定値を入れる。
// 0 と負の値は、Kubernetes で「指定なし」や不正な値になるので、断る。メモリは、起動できない小ささも断る。
func newResources(list *problemList, prefix string, input ResourcesInput, limits Limits) Resources {
	pick := func(field string, given *int, fallback, minimum, maximum int) int {
		if given == nil {
			// 既定値が上限(環境変数で下げられる)を超えるときは、上限の値にする。そうしないと、何も指定していない要求が、
			// 上限を超えた値で通ってしまう
			return min(fallback, maximum)
		}
		if message := rule.Range(*given, minimum, maximum); message != "" {
			list.Add(prefix+"."+field, message)
			return min(fallback, maximum)
		}
		return *given
	}
	return Resources{
		CPUMillis:           pick("cpu_millis", input.CPUMillis, defaultCPUMillis, 1, limits.MaxCPUMillis),
		MemoryMiB:           pick("memory_mib", input.MemoryMiB, defaultMemoryMiB, MinMemoryMiB, limits.MaxMemoryMiB),
		EphemeralStorageMiB: pick("ephemeral_storage_mib", input.EphemeralStorageMiB, defaultEphemeralStorageMiB, 1, limits.MaxEphemeralStorageMiB),
	}
}
