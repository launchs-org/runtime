// Package model は、Workload(job、鍵、古い版の片付けを含む) の、反映するべき値と決まりを持つ。
package model

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/launchs-org/reconciler/base/rule"

	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// ErrSpecMissing は、Workload の今の版の Spec の行が無いことを表す。
// 外部キーで防いでいるので普段は起きないが、起きたら黙って空の Pod を作らず、その Workload の反映だけを失敗にする。
var ErrSpecMissing = errors.New("今の版の Spec が見つかりません")

// ErrPlainValueMissing は、秘密でない項目に、平文の値が保存されていないことを表す。DB が壊れているときだけ起きる。
var ErrPlainValueMissing = errors.New("値が保存されていません")

// Opener は、DB に暗号化して保存した秘密の値を復号する関数。鍵を持つのは service なので、model は関数として受け取る。
type Opener func(sealed secret.Sealed, slot secret.Slot) (secret.Value, error)

// SpecRecord は、DB の specs の1行(反映に要る列だけ)。秘密の値は暗号化されたまま。
type SpecRecord struct {
	ImageDigest          string
	Command              []string
	Args                 []string
	Env                  []sharedmodel.EnvRecord
	Files                []sharedmodel.FileRecord
	Mounts               []sharedmodel.MountRecord // Volume のマウント(Volume が共有かも持つ)
	Ports                []sharedmodel.PortRecord
	HealthCheck          *sharedmodel.HealthCheckRecord // 省かれていれば nil(DB では NULL)
	CPUMillis            int
	MemoryMiB            int
	EphemeralStorageMiB  int
	StopGraceSeconds     int
	DeployTimeoutSeconds int  // long_running だけ
	Retries              int  // job だけ
	TimeoutSeconds       int  // job だけ
	HasPermissions       bool // api_permissions があるか(あれば、API の鍵を渡す)
	Profile              sharedmodel.Profile
	ImagePullAuth        *sharedmodel.ImagePullAuthRecord // 指定が無ければ nil
	CreatedAt            time.Time                        // 作った時刻。ConfigMap と Secret の名前の元(Fingerprint)に入れる
}

// WorkloadRecord は、DB の workloads の1行と、今の版の Spec、所属する Tenant の状態。
// 復号の前の形なので、復号に失敗しても、削除や他の Workload の反映には影響しない。
type WorkloadRecord struct {
	ID              sharedmodel.WorkloadID
	TenantID        sharedmodel.TenantID
	Name            string
	Count           int
	SpecVersion     int
	RestartGen      int   // 再起動を指示した回数(restart_generation)。Pod のひな形の注釈になる
	Generation      int64 // あるべき状態を変えた回数。置き換える直前に、判断に使った行のままかを確かめるのに使う
	Settled         bool  // 今のあるべき状態への反映が終わっている(settled_generation が generation と同じ)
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
func (record WorkloadRecord) Action() rule.Action {
	switch {
	case record.TenantDeleting:
		return rule.ActionSkip
	case record.DeleteRequested:
		return rule.ActionDelete
	case !record.TenantReady:
		return rule.ActionSkip
	default:
		return rule.ActionApply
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
// 秘密の項目は、OpenSecrets で復号するまで Value が空で、暗号文を Sealed に持つ。
type EnvItem struct {
	Name   string
	Value  secret.Value
	Secret bool
	Sealed secret.Sealed
}

// FileItem は、反映するファイル。秘密の扱いは EnvItem と同じ。
type FileItem struct {
	Path    string
	Content secret.Value
	Secret  bool
	Sealed  secret.Sealed
}

// Port は、反映するポート。
type Port struct {
	Name     string
	Number   int
	Protocol sharedmodel.Protocol
}

// Spec は、反映する Spec(秘密の値は復号済み)。
type Spec struct {
	Version     int
	Fingerprint string // 版、作った時刻、env、files(暗号文のまま)の SHA-256 の先頭 8 文字

	ImageDigest          string
	Command              []string
	Args                 []string
	Env                  []EnvItem
	Files                []FileItem
	Mounts               []sharedmodel.MountRecord
	Ports                []Port
	Readiness            *Probe // 実際に使う readiness。省かれていれば、番号が一番小さい http か tcp のポートへの TCP 接続。確かめないときは nil
	Liveness             *Probe // 省かれていれば nil(確かめない)
	CPUMillis            int
	MemoryMiB            int
	EphemeralStorageMiB  int
	StopGraceSeconds     int
	DeployTimeoutSeconds int
	Retries              int     // job だけ
	TimeoutSeconds       int     // job だけ
	APIKey               *APIKey // 実行基盤の API の鍵。api_permissions の無い版は nil
	Profile              sharedmodel.Profile
	PullAuth             *PullAuth // 非公開のレジストリの認証情報。指定が無ければ nil
}

// PullAuth は、イメージを取る認証情報。password は、OpenSecrets で復号するまで空で、暗号文を Sealed に持つ。
type PullAuth struct {
	Username string
	Password secret.Value
	Sealed   secret.Sealed
}

// Workload は、Kubernetes に反映するべき Workload の姿(秘密の値は復号済み)。
type Workload struct {
	ID       sharedmodel.WorkloadID
	TenantID sharedmodel.TenantID
	Name     string
	Count    int
	// RestartGeneration は、再起動を指示した回数。Pod のひな形の注釈に書き、変わると、ローリング更新で入れ替わる
	RestartGeneration int
	Spec              Spec
	// MaxRunSeconds は、パイプラインの step の、全体の残り時間。0 なら上限なし。job の Job を作るときだけ使う
	MaxRunSeconds int
}

// UsesDedicatedVolume は、専有の Volume をマウントしているかを返す。
// その場合は、古い Instance を止めてから新しい Instance を起動する(2台が同時に同じディスクに書かないため)。
func (workload Workload) UsesDedicatedVolume() bool {
	return slices.ContainsFunc(workload.Spec.Mounts, func(mount sharedmodel.MountRecord) bool { return !mount.Shared })
}

// Namespace は、Workload がある namespace 名を返す。
func (workload Workload) Namespace() string {
	return workload.TenantID.Namespace()
}

// Ref は、Workload を指す値を返す。
func (workload Workload) Ref() WorkloadRef {
	return WorkloadRef{ID: workload.ID, TenantID: workload.TenantID, Name: workload.Name}
}

// Restore は、DB の行を、反映する Workload にする。秘密の値は復号せず、暗号文のまま持つ。
// 復号は、ConfigMap と Secret を実際に作る直前だけ(OpenSecrets)にする。復号に失敗しても、
// 中身を作る必要の無い回(差が無い、台数を減らす、0 台にする)を止めないため。
func (record WorkloadRecord) Restore() (Workload, error) {
	if record.SpecError != nil {
		return Workload{}, record.SpecError
	}
	if record.Spec == nil {
		return Workload{}, ErrSpecMissing
	}
	fingerprint, err := record.Spec.Fingerprint(record.SpecVersion)
	if err != nil {
		return Workload{}, err
	}
	spec := Spec{
		Fingerprint: fingerprint,
		Version:     record.SpecVersion, ImageDigest: record.Spec.ImageDigest, Command: record.Spec.Command, Args: record.Spec.Args,
		CPUMillis: record.Spec.CPUMillis, MemoryMiB: record.Spec.MemoryMiB, EphemeralStorageMiB: record.Spec.EphemeralStorageMiB,
		StopGraceSeconds: record.Spec.StopGraceSeconds, DeployTimeoutSeconds: record.Spec.DeployTimeoutSeconds,
		Retries: record.Spec.Retries, TimeoutSeconds: record.Spec.TimeoutSeconds, Mounts: record.Spec.Mounts,
		Profile: record.Spec.Profile,
	}
	for _, item := range record.Spec.Env {
		if !item.Secret && item.Value == nil {
			return Workload{}, fmt.Errorf("環境変数 %s: %w", item.Name, ErrPlainValueMissing)
		}
		env := EnvItem{Name: item.Name, Secret: item.Secret, Sealed: secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID}}
		if item.Value != nil {
			env.Value = secret.NewValue(*item.Value)
		}
		spec.Env = append(spec.Env, env)
	}
	for _, item := range record.Spec.Files {
		if !item.Secret && item.Content == nil {
			return Workload{}, fmt.Errorf("ファイル %s: %w", item.Path, ErrPlainValueMissing)
		}
		file := FileItem{Path: item.Path, Secret: item.Secret, Sealed: secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID}}
		if item.Content != nil {
			file.Content = secret.NewValue(*item.Content)
		}
		spec.Files = append(spec.Files, file)
	}
	if item := record.Spec.ImagePullAuth; item != nil {
		spec.PullAuth = &PullAuth{Username: item.Username, Sealed: secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID}}
	}
	for _, item := range record.Spec.Ports {
		spec.Ports = append(spec.Ports, Port{Name: item.Name, Number: item.Port, Protocol: sharedmodel.Protocol(item.Protocol)})
	}
	if spec.Readiness, spec.Liveness, err = restoreProbes(record.Spec, spec.Ports); err != nil {
		return Workload{}, err
	}
	return Workload{ID: record.ID, TenantID: record.TenantID, Name: record.Name, Count: record.Count, RestartGeneration: record.RestartGen, Spec: spec}, nil
}

// OpenSecrets は、秘密の項目を復号した Workload を返す(元の Workload は変えない)。
// 失敗のエラーには、項目の名前だけを入れる(復号のエラーは値も鍵も含まない)。
func (workload Workload) OpenSecrets(open Opener) (Workload, error) {
	opened := workload
	opened.Spec.Env = append([]EnvItem(nil), workload.Spec.Env...)
	opened.Spec.Files = append([]FileItem(nil), workload.Spec.Files...)
	for index, item := range opened.Spec.Env {
		if !item.Secret {
			continue
		}
		value, err := open(item.Sealed, secret.Slot{WorkloadID: workload.ID.String(), Version: workload.Spec.Version, Kind: secret.SlotEnv, Name: item.Name})
		if err != nil {
			return Workload{}, fmt.Errorf("環境変数 %s の復号: %w", item.Name, err)
		}
		opened.Spec.Env[index].Value = value
	}
	for index, item := range opened.Spec.Files {
		if !item.Secret {
			continue
		}
		value, err := open(item.Sealed, secret.Slot{WorkloadID: workload.ID.String(), Version: workload.Spec.Version, Kind: secret.SlotFile, Name: item.Path})
		if err != nil {
			return Workload{}, fmt.Errorf("ファイル %s の復号: %w", item.Path, err)
		}
		opened.Spec.Files[index].Content = value
	}
	if workload.Spec.PullAuth != nil {
		auth := *workload.Spec.PullAuth
		value, err := open(auth.Sealed, secret.Slot{WorkloadID: workload.ID.String(), Version: workload.Spec.Version, Kind: secret.SlotImagePullAuth, Name: auth.Username})
		if err != nil {
			return Workload{}, fmt.Errorf("image_pull_auth の復号: %w", err)
		}
		auth.Password = value
		opened.Spec.PullAuth = &auth
	}
	return opened, nil
}
