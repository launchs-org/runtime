package rule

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

// MinMemoryMiB は、メモリの下限。これより小さいと、コンテナが起動できない(4MiB 以下で実測)。
const MinMemoryMiB = 16
