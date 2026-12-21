package model

// 資源の既定値(dev-docs/concepts.md の「Spec」)。
const (
	defaultCPUMillis           = 250
	defaultMemoryMiB           = 256
	defaultEphemeralStorageMiB = 1024
)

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
// 0 と負の値は、Kubernetes で「指定なし」や不正な値になるので、断る。
func newResources(list *problemList, prefix string, input ResourcesInput, limits Limits) Resources {
	pick := func(field string, given *int, fallback, maximum int) int {
		if given == nil {
			return fallback
		}
		if message := rangeProblem(*given, 1, maximum); message != "" {
			list.add(prefix+"."+field, message)
			return fallback
		}
		return *given
	}
	return Resources{
		CPUMillis:           pick("cpu_millis", input.CPUMillis, defaultCPUMillis, limits.MaxCPUMillis),
		MemoryMiB:           pick("memory_mib", input.MemoryMiB, defaultMemoryMiB, limits.MaxMemoryMiB),
		EphemeralStorageMiB: pick("ephemeral_storage_mib", input.EphemeralStorageMiB, defaultEphemeralStorageMiB, limits.MaxEphemeralStorageMiB),
	}
}
