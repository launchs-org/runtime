package model

import (
	"context"
	"errors"
	"fmt"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// ErrSpecMissing は、Workload の今の版の Spec の行が無いことを表す。
// 外部キーで防いでいるので普段は起きないが、起きたら黙って空の Pod を作らず、その Workload の反映だけを失敗にする。
var ErrSpecMissing = errors.New("今の版の Spec が見つかりません")

// ErrSecretValueMissing は、秘密でない項目に値が無いことを表す。DB が壊れているときだけ起きる。
var ErrSecretValueMissing = errors.New("値が保存されていません")

// Opener は、DB に暗号化して保存した秘密の値を復号する関数。鍵を持つのは service なので、model は関数として受け取る。
type Opener func(sealed secret.Sealed, slot secret.Slot) (secret.Value, error)

// WorkloadAction は、1つの Workload に対して、この回に行うこと。
type WorkloadAction int

const (
	// WorkloadSkip は、何もしない。
	WorkloadSkip WorkloadAction = iota
	// WorkloadApply は、Kubernetes にあるべき姿を作る(違えば置き換える)。
	WorkloadApply
	// WorkloadDelete は、Kubernetes から消す。
	WorkloadDelete
)

// EnvRecord は、DB の env(jsonb)の1項目。秘密の値は、value ではなく暗号文(ciphertext と key_id)を持つ。
type EnvRecord struct {
	Name       string  `json:"name"`
	Value      *string `json:"value"`
	Secret     bool    `json:"secret"`
	Ciphertext string  `json:"ciphertext"`
	KeyID      string  `json:"key_id"`
}

// FileRecord は、DB の files(jsonb)の1項目。env と同じ形で、value が content になる。
type FileRecord struct {
	Path       string  `json:"path"`
	Content    *string `json:"content"`
	Secret     bool    `json:"secret"`
	Ciphertext string  `json:"ciphertext"`
	KeyID      string  `json:"key_id"`
}

// PortRecord は、DB の ports(jsonb)の1項目。
type PortRecord struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// SpecRecord は、DB の specs の1行(反映に要る列だけ)。秘密の値は暗号化されたまま。
type SpecRecord struct {
	ImageDigest          string
	Command              []string
	Args                 []string
	Env                  []EnvRecord
	Files                []FileRecord
	Ports                []PortRecord
	CPUMillis            int
	MemoryMiB            int
	EphemeralStorageMiB  int
	StopGraceSeconds     int
	DeployTimeoutSeconds int
}

// WorkloadRecord は、DB の workloads の1行と、今の版の Spec、所属する Tenant の状態。
// 復号の前の形なので、復号に失敗しても、削除や他の Workload の反映には影響しない。
type WorkloadRecord struct {
	ID              sharedmodel.WorkloadID
	TenantID        sharedmodel.TenantID
	Name            string
	Count           int
	SpecVersion     int
	DeleteRequested bool
	TenantReady     bool        // Tenant の status が ready
	TenantDeleting  bool        // Tenant が削除を受け付けている
	Spec            *SpecRecord // 今の版の Spec。行が見つからないか、読めなければ nil
	SpecError       error       // Spec の列を読めなかった理由(他の Workload を巻き込まないよう、一覧ではなく、その Workload の失敗にする)
}

// Action は、この Workload にこの回に行うことを決める。
//
//   - Tenant が削除中: 何もしない。namespace ごと消えるので、個別に消す必要が無い
//   - Workload が削除中: 消す。Tenant が ready になるのを待たない(待つと、用意できなかった Tenant の中の Workload が消せない)
//   - Tenant が ready でない: 何もしない。通信の制限と上限が無いまま Pod を動かさないため
//   - それ以外: 反映する
func (record WorkloadRecord) Action() WorkloadAction {
	switch {
	case record.TenantDeleting:
		return WorkloadSkip
	case record.DeleteRequested:
		return WorkloadDelete
	case !record.TenantReady:
		return WorkloadSkip
	default:
		return WorkloadApply
	}
}

// Ref は、消すときに使う、Workload を指す値を返す。
func (record WorkloadRecord) Ref() WorkloadRef {
	return WorkloadRef{ID: record.ID, TenantID: record.TenantID, Name: record.Name}
}

// WorkloadRef は、Kubernetes の中の Workload を指す値(消すのに、Spec は要らない)。
type WorkloadRef struct {
	ID       sharedmodel.WorkloadID
	TenantID sharedmodel.TenantID
	Name     string
}

// Namespace は、Workload がある namespace 名を返す。
func (ref WorkloadRef) Namespace() string {
	return ref.TenantID.Namespace()
}

// EnvItem は、反映する環境変数。値は秘密の型で持つ(復号した値がログやエラーに出ないようにするため)。
type EnvItem struct {
	Name   string
	Value  secret.Value
	Secret bool
}

// FileItem は、反映するファイル。
type FileItem struct {
	Path    string
	Content secret.Value
	Secret  bool
}

// Port は、反映するポート。
type Port struct {
	Name     string
	Number   int
	Protocol string // http、tcp、udp
}

// Spec は、反映する Spec(秘密の値は復号済み)。
type Spec struct {
	Version              int
	ImageDigest          string
	Command              []string
	Args                 []string
	Env                  []EnvItem
	Files                []FileItem
	Ports                []Port
	CPUMillis            int
	MemoryMiB            int
	EphemeralStorageMiB  int
	StopGraceSeconds     int
	DeployTimeoutSeconds int
}

// Workload は、Kubernetes に反映するべき Workload の姿(秘密の値は復号済み)。
type Workload struct {
	ID       sharedmodel.WorkloadID
	TenantID sharedmodel.TenantID
	Name     string
	Count    int
	Spec     Spec
}

// Namespace は、Workload がある namespace 名を返す。
func (workload Workload) Namespace() string {
	return workload.TenantID.Namespace()
}

// Ref は、Workload を指す値を返す。
func (workload Workload) Ref() WorkloadRef {
	return WorkloadRef{ID: workload.ID, TenantID: workload.TenantID, Name: workload.Name}
}

// ConfigName は、今の版の ConfigMap と Secret の名前(<name>-v<版>)を返す。
// 版ごとに作って変えないので、ローリング更新中の古い Pod に新しい設定が届かない。
func (workload Workload) ConfigName() string {
	return fmt.Sprintf("%s-v%d", workload.Name, workload.Spec.Version)
}

// CreateGuard は、Kubernetes に新しく作る直前に、まだ作ってよいか(行が消えていないか、削除中でないか)を確かめる関数。
// 一覧を読んだ後に行が消えても、持ち主の無い Deployment を作らないようにするため。
type CreateGuard func(ctx context.Context) (bool, error)

// Restore は、DB の行を、反映する Workload にする。秘密の値は opener で復号する。
// 失敗のエラーには、項目の名前だけを入れる(復号のエラーは値も鍵も含まない)。
func (record WorkloadRecord) Restore(open Opener) (Workload, error) {
	if record.SpecError != nil {
		return Workload{}, record.SpecError
	}
	if record.Spec == nil {
		return Workload{}, ErrSpecMissing
	}
	spec := Spec{
		Version: record.SpecVersion, ImageDigest: record.Spec.ImageDigest, Command: record.Spec.Command, Args: record.Spec.Args,
		CPUMillis: record.Spec.CPUMillis, MemoryMiB: record.Spec.MemoryMiB, EphemeralStorageMiB: record.Spec.EphemeralStorageMiB,
		StopGraceSeconds: record.Spec.StopGraceSeconds, DeployTimeoutSeconds: record.Spec.DeployTimeoutSeconds,
	}
	for _, item := range record.Spec.Env {
		value, err := restoreValue(open, item.Value, item.Secret, secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID},
			secret.Slot{WorkloadID: record.ID.String(), Version: record.SpecVersion, Kind: secret.SlotEnv, Name: item.Name})
		if err != nil {
			return Workload{}, fmt.Errorf("環境変数 %s: %w", item.Name, err)
		}
		spec.Env = append(spec.Env, EnvItem{Name: item.Name, Value: value, Secret: item.Secret})
	}
	for _, item := range record.Spec.Files {
		value, err := restoreValue(open, item.Content, item.Secret, secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID},
			secret.Slot{WorkloadID: record.ID.String(), Version: record.SpecVersion, Kind: secret.SlotFile, Name: item.Path})
		if err != nil {
			return Workload{}, fmt.Errorf("ファイル %s: %w", item.Path, err)
		}
		spec.Files = append(spec.Files, FileItem{Path: item.Path, Content: value, Secret: item.Secret})
	}
	for _, item := range record.Spec.Ports {
		spec.Ports = append(spec.Ports, Port{Name: item.Name, Number: item.Port, Protocol: item.Protocol})
	}
	return Workload{ID: record.ID, TenantID: record.TenantID, Name: record.Name, Count: record.Count, Spec: spec}, nil
}

// restoreValue は、1項目の値を取り出す。秘密なら復号し、秘密でなければ保存された値を使う。
func restoreValue(open Opener, plain *string, isSecret bool, sealed secret.Sealed, slot secret.Slot) (secret.Value, error) {
	if isSecret {
		return open(sealed, slot)
	}
	if plain == nil {
		return secret.Value{}, ErrSecretValueMissing
	}
	return secret.NewValue(*plain), nil
}
