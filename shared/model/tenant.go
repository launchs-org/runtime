package model

// TenantID は Tenant の ID(UUID v7 の文字列)。runner が発行する。
type TenantID string

// Tenant の status 列に書く値(watcher が書く)。削除中(deleting)は、status ではなく delete_requested_at で表す。
const (
	// TenantStatusCreating は、まだ使える状態になっていない。
	TenantStatusCreating = "creating"
	// TenantStatusReady は、使える状態。
	TenantStatusReady = "ready"
)

// namespacePrefix は、Tenant の namespace 名の先頭に付ける印。
// 実行基盤の外の namespace(kube-system など)とぶつからず、名前を見れば Tenant のものと分かるようにする。
const namespacePrefix = "t-"

// Namespace は Tenant の Kubernetes の namespace 名(t- + ID)を返す。
// 名前を ID から作るので、Tenant の name を変えても、namespace は変わらない。
func (id TenantID) Namespace() string {
	return namespacePrefix + string(id)
}

// String は ID の文字列を返す。
func (id TenantID) String() string {
	return string(id)
}

// Quota は Tenant で使える上限。reconciler が ResourceQuota にし、runner が DB に保存する。
// 値の範囲の確認は、受け取る runner の model が行う。
type Quota struct {
	CPUMillis           int // CPU の確保量の合計(1000 = 1 コア)
	MemoryMiB           int // メモリの確保量の合計
	EphemeralStorageMiB int // 一時的なディスクの合計
	VolumeGiB           int // Volume の容量の合計
	Workloads           int // Workload の数(runner が DB で数える)
}
