package model

import (
	"fmt"
	"time"

	"github.com/launchs-org/runner/base/rule"

	"github.com/launchs-org/runner/base/auth"
	sharedmodel "github.com/launchs-org/shared/model"
	"github.com/launchs-org/shared/secret"
)

// Sealer は、秘密の値を暗号化する関数。暗号化の鍵を持つのは service なので、model は関数として受け取る。
// 置き場所(Slot)を一緒に渡す。暗号文を別の場所に写されても復号できないようにするため。
type Sealer func(value secret.Value, slot secret.Slot) (secret.Sealed, error)

// EnvRecord、FileRecord、PortRecord は、DB の jsonb の項目(shared/model と同じもの。reconciler が読む形と食い違わないため)。
type (
	// EnvRecord は、DB の env(jsonb)の1項目。
	EnvRecord = sharedmodel.EnvRecord
	// FileRecord は、DB の files(jsonb)の1項目。
	FileRecord = sharedmodel.FileRecord
	// PortRecord は、DB の ports(jsonb)の1項目。
	PortRecord = sharedmodel.PortRecord
)

// SpecRecord は、DB の specs の1行と Spec を行き来するための値。runner の repository が使う。
type SpecRecord struct {
	WorkloadID           sharedmodel.WorkloadID
	Version              int
	Image                string
	ImageDigest          string
	Command              []string
	Args                 []string
	Env                  []EnvRecord
	Files                []FileRecord
	Mounts               []sharedmodel.MountRecord // DB では specs ではなく spec_mounts の行
	Ports                []PortRecord
	HealthCheck          *sharedmodel.HealthCheckRecord // 省かれていれば nil(DB では NULL)
	CPUMillis            int
	MemoryMiB            int
	EphemeralStorageMiB  int
	StopGraceSeconds     int
	DeployTimeoutSeconds int                              // long_running だけ。job は 0(DB では NULL)
	Retries              *int                             // job だけ
	TimeoutSeconds       *int                             // job だけ
	APIPermissions       []sharedmodel.PermissionRecord   // 無ければ nil(DB では NULL)
	Profile              string                           // 指定が無ければ空(DB では NULL)
	ImagePullAuth        *sharedmodel.ImagePullAuthRecord // 指定が無ければ nil(DB では NULL)
	CreatedAt            time.Time
}

// Record は、DB に書くための値を返す。秘密の値は seal で暗号化し、平文は含めない。
// 暗号化に失敗したら、値を含めずに失敗を返す(エラーの文に秘密の値を入れないため、元のエラーは包むだけにする)。
func (spec Spec) Record(workloadID sharedmodel.WorkloadID, seal Sealer) (SpecRecord, error) {
	record := SpecRecord{
		WorkloadID: workloadID, Version: spec.version, Image: spec.image.String(), ImageDigest: spec.digest.String(),
		Command: spec.command, Args: spec.args,
		CPUMillis: spec.resources.CPUMillis, MemoryMiB: spec.resources.MemoryMiB, EphemeralStorageMiB: spec.resources.EphemeralStorageMiB,
		StopGraceSeconds: spec.stopGraceSeconds, DeployTimeoutSeconds: spec.deployTimeoutSeconds, Retries: spec.retries, TimeoutSeconds: spec.timeoutSeconds,
		CreatedAt: spec.createdAt, HealthCheck: spec.healthCheck.Record(), Mounts: spec.MountRecords(), APIPermissions: auth.PermissionRecords(spec.permissions),
		Profile: string(spec.profile),
		Env:     []EnvRecord{}, Files: []FileRecord{}, Ports: []PortRecord{},
	}
	for _, env := range spec.env {
		item := EnvRecord{Name: env.name}
		if env.secret {
			sealed, err := seal(env.value, secret.Slot{WorkloadID: workloadID.String(), Version: spec.version, Kind: secret.SlotEnv, Name: env.name})
			if err != nil {
				return SpecRecord{}, fmt.Errorf("環境変数 %s の暗号化: %w", env.name, err)
			}
			item.Secret, item.Ciphertext, item.KeyID = true, sealed.Ciphertext, sealed.KeyID
		} else {
			plain := env.value.Reveal()
			item.Value = &plain
		}
		record.Env = append(record.Env, item)
	}
	for _, file := range spec.files {
		item := FileRecord{Path: file.path}
		if file.secret {
			sealed, err := seal(file.content, secret.Slot{WorkloadID: workloadID.String(), Version: spec.version, Kind: secret.SlotFile, Name: file.path})
			if err != nil {
				return SpecRecord{}, fmt.Errorf("ファイル %s の暗号化: %w", file.path, err)
			}
			item.Secret, item.Ciphertext, item.KeyID = true, sealed.Ciphertext, sealed.KeyID
		} else {
			plain := file.content.Reveal()
			item.Content = &plain
		}
		record.Files = append(record.Files, item)
	}
	if auth := spec.pullAuth; auth != nil {
		sealed, err := seal(auth.Password, pullAuthSlot(workloadID.String(), spec.version, auth.Username))
		if err != nil {
			return SpecRecord{}, fmt.Errorf("image_pull_auth の暗号化: %w", err)
		}
		record.ImagePullAuth = &sharedmodel.ImagePullAuthRecord{Username: auth.Username, Ciphertext: sealed.Ciphertext, KeyID: sealed.KeyID}
	}
	for _, port := range spec.ports {
		record.Ports = append(record.Ports, PortRecord{Name: port.name.String(), Port: port.number, Protocol: string(port.protocol)})
	}
	return record, nil
}

// Opener は、秘密の値を復号する関数。復号の鍵を持つのは service なので、model は関数として受け取る。
// Sealer と同じく、置き場所(Slot)を渡す。
type Opener func(sealed secret.Sealed, slot secret.Slot) (secret.Value, error)

// RestoreSpecWithSecrets は、DB から読んだ行を、秘密の値を復号して Spec に戻す。新しい版と今の版の比較に使う。
// 復号に失敗したら、どの項目かだけを付けて返す(値、鍵、暗号文は、エラーの文に入れない)。
func RestoreSpecWithSecrets(record SpecRecord, open Opener) (Spec, error) {
	spec := RestoreSpec(record)
	for index, item := range record.Env {
		if !item.Secret {
			continue
		}
		value, err := open(secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID},
			secret.Slot{WorkloadID: record.WorkloadID.String(), Version: record.Version, Kind: secret.SlotEnv, Name: item.Name})
		if err != nil {
			return Spec{}, fmt.Errorf("環境変数 %s の復号: %w", item.Name, err)
		}
		spec.env[index].value = value
	}
	for index, item := range record.Files {
		if !item.Secret {
			continue
		}
		value, err := open(secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID},
			secret.Slot{WorkloadID: record.WorkloadID.String(), Version: record.Version, Kind: secret.SlotFile, Name: item.Path})
		if err != nil {
			return Spec{}, fmt.Errorf("ファイル %s の復号: %w", item.Path, err)
		}
		spec.files[index].content = value
	}
	if item := record.ImagePullAuth; item != nil {
		value, err := open(secret.Sealed{Ciphertext: item.Ciphertext, KeyID: item.KeyID},
			pullAuthSlot(record.WorkloadID.String(), record.Version, item.Username))
		if err != nil {
			return Spec{}, fmt.Errorf("image_pull_auth の復号: %w", err)
		}
		spec.pullAuth.Password = value
	}
	return spec, nil
}

// RestoreSpec は、DB から読んだ行を Spec に戻す。
// 秘密の値は復号せず、値を持たない形(名前と secret の印だけ)で戻す。API は値を返さないので、復号は要らない。
// 比べるために復号が要るときは RestoreSpecWithSecrets を使う。
func RestoreSpec(record SpecRecord) Spec {
	spec := Spec{
		version: record.Version, image: rule.ImageRef(record.Image), digest: rule.ImageDigest(record.ImageDigest),
		command: record.Command, args: record.Args,
		resources:        Resources{CPUMillis: record.CPUMillis, MemoryMiB: record.MemoryMiB, EphemeralStorageMiB: record.EphemeralStorageMiB},
		stopGraceSeconds: record.StopGraceSeconds, deployTimeoutSeconds: record.DeployTimeoutSeconds, retries: record.Retries, timeoutSeconds: record.TimeoutSeconds,
		createdAt: record.CreatedAt, healthCheck: restoreHealthCheck(record.HealthCheck), mounts: restoreMounts(record.Mounts), permissions: auth.RestorePermissions(record.APIPermissions),
		profile: sharedmodel.Profile(record.Profile),
	}
	if record.ImagePullAuth != nil {
		spec.pullAuth = &rule.RegistryAuth{Username: record.ImagePullAuth.Username} // password は復号しない
	}
	for _, item := range record.Env {
		env := EnvVar{name: item.Name, secret: item.Secret}
		if item.Value != nil {
			env.value = secret.NewValue(*item.Value)
		}
		spec.env = append(spec.env, env)
	}
	for _, item := range record.Files {
		file := File{path: item.Path, secret: item.Secret}
		if item.Content != nil {
			file.content = secret.NewValue(*item.Content)
		}
		spec.files = append(spec.files, file)
	}
	for _, item := range record.Ports {
		spec.ports = append(spec.ports, Port{name: Name(item.Name), number: item.Port, protocol: Protocol(item.Protocol)})
	}
	return spec
}
