package model

import "github.com/google/uuid"

// ManagedKind は、実行基盤が作る Kubernetes のものの種類。
type ManagedKind string

// 片付けの対象になる種類。ConfigMap と Secret は、読む権限が無いので入らない(持ち主と一緒に消える)。
const (
	ManagedTenant      ManagedKind = "Tenant"
	ManagedLongRunning ManagedKind = "LongRunning"
	ManagedJob         ManagedKind = "Job"
	ManagedService     ManagedKind = "Service"
	ManagedVolume      ManagedKind = "Volume"
	ManagedRoute       ManagedKind = "Route"
)

// ManagedObject は、クラスタにある、実行基盤の印の付いたもの。
type ManagedObject struct {
	Kind      ManagedKind
	Namespace string
	Name      string
	UID       string // 消すときの条件にする(読んだ後で作り直された別のものを消さないため)
	OwnerID   string // DB の行の ID(ラベルの値)。無ければ空
}

// Identified は、ラベルから DB の行をたどれるかを返す。たどれないものは、人が付けた印かもしれないので消さない。
func (object ManagedObject) Identified() bool {
	parsed, err := uuid.Parse(object.OwnerID)
	return err == nil && parsed.String() == object.OwnerID
}

// ExistingIDs は、DB にある行の ID。
type ExistingIDs struct {
	Tenants   map[string]bool
	Workloads map[string]bool
	Volumes   map[string]bool
	Routes    map[string]bool
}

// Has は、そのものの行が DB にあるかを返す。
func (ids ExistingIDs) Has(object ManagedObject) bool {
	switch object.Kind {
	case ManagedTenant:
		return ids.Tenants[object.OwnerID]
	case ManagedVolume:
		return ids.Volumes[object.OwnerID]
	case ManagedRoute:
		return ids.Routes[object.OwnerID]
	case ManagedLongRunning, ManagedJob, ManagedService:
		return ids.Workloads[object.OwnerID]
	default:
		return true // 知らない種類は、あるとみなして消さない
	}
}

// OldVersion は、片付ける古い版か、使えなくなった鍵。名前を組み立てるのに要る値だけを持つ。
type OldVersion struct {
	Ref         WorkloadRef
	Version     int
	Fingerprint string
	KeyID       string // 空なら版の ConfigMap と Secret、あれば、その鍵の Secret だけ
}

// CleanupCursor は、一覧をどこまで見たか。ゼロ値は最初から。
type CleanupCursor struct {
	WorkloadID string
	Version    int
	KeyID      string
}

// CleanupPage は、片付けるものの一覧の1ページ。
type CleanupPage struct {
	Items []OldVersion
	Next  CleanupCursor // 続きの位置。最後まで見たらゼロ値(次は最初から)
}

// Workload は、ConfigMap と Secret の名前を組み立てるための、最小の Workload を返す。
func (old OldVersion) Workload() Workload {
	return Workload{ID: old.Ref.ID, TenantID: old.Ref.TenantID, Name: old.Ref.Name, Spec: Spec{Version: old.Version, Fingerprint: old.Fingerprint}}
}

// Key は、片付ける鍵を返す。版の片付けなら nil。
func (old OldVersion) Key() *APIKey {
	if old.KeyID == "" {
		return nil
	}
	return &APIKey{ID: old.KeyID}
}
