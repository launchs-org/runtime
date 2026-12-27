package repository

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/launchs-org/runner/workload/model"
	sharedmodel "github.com/launchs-org/shared/model"
)

// specRow は、specs の行のうち、runner が書く列(dev-docs/database.md)。specs の列は runner だけが書く。
// jsonb の列は、JSON の文字列のバイト列で持つ。秘密の値は、暗号化した形(ciphertext と key_id)だけが入る。
type specRow struct {
	WorkloadID           string    `gorm:"column:workload_id;primaryKey"`
	Version              int       `gorm:"column:version;primaryKey"`
	Image                string    `gorm:"column:image"`
	ImageDigest          string    `gorm:"column:image_digest"`
	Command              []byte    `gorm:"column:command;type:jsonb"`
	Args                 []byte    `gorm:"column:args;type:jsonb"`
	Env                  []byte    `gorm:"column:env;type:jsonb"`
	Files                []byte    `gorm:"column:files;type:jsonb"`
	Ports                []byte    `gorm:"column:ports;type:jsonb"`
	HealthCheck          []byte    `gorm:"column:health_check;type:jsonb"`
	APIPermissions       []byte    `gorm:"column:api_permissions;type:jsonb"`
	Profile              *string   `gorm:"column:profile"`                    // 指定が無ければ NULL
	ImagePullAuth        []byte    `gorm:"column:image_pull_auth;type:jsonb"` // password は暗号文。指定が無ければ NULL
	CPUMillis            int       `gorm:"column:cpu_millis"`
	MemoryMiB            int       `gorm:"column:memory_mib"`
	EphemeralStorageMiB  int       `gorm:"column:ephemeral_storage_mib"`
	StopGraceSeconds     int       `gorm:"column:stop_grace_seconds"`
	DeployTimeoutSeconds *int      `gorm:"column:deploy_timeout_seconds"` // long_running だけ
	Retries              *int      `gorm:"column:retries"`                // job だけ
	TimeoutSeconds       *int      `gorm:"column:timeout_seconds"`        // job だけ
	CreatedAt            time.Time `gorm:"column:created_at"`
}

// TableName は GORM に、この構造体が specs テーブルの行であることを伝える。
func (specRow) TableName() string { return "specs" }

// marshalOptional は、省かれた値(nil)は NULL のまま、あれば JSON にする。
func marshalOptional(values []string) ([]byte, error) {
	if values == nil {
		return nil, nil
	}
	return json.Marshal(values)
}

// newSpecRow は、model の SpecRecord から、書く行を作る。
func newSpecRow(record model.SpecRecord) (specRow, error) {
	row := specRow{
		WorkloadID: record.WorkloadID.String(), Version: record.Version, Image: record.Image, ImageDigest: record.ImageDigest,
		CPUMillis: record.CPUMillis, MemoryMiB: record.MemoryMiB, EphemeralStorageMiB: record.EphemeralStorageMiB,
		StopGraceSeconds: record.StopGraceSeconds, Retries: record.Retries, TimeoutSeconds: record.TimeoutSeconds, CreatedAt: record.CreatedAt,
	}
	if record.DeployTimeoutSeconds > 0 {
		row.DeployTimeoutSeconds = &record.DeployTimeoutSeconds
	}
	if record.Profile != "" {
		row.Profile = &record.Profile
	}
	var err error
	if row.Command, err = marshalOptional(record.Command); err != nil {
		return specRow{}, fmt.Errorf("command の JSON 化: %w", err)
	}
	if row.Args, err = marshalOptional(record.Args); err != nil {
		return specRow{}, fmt.Errorf("args の JSON 化: %w", err)
	}
	// env と files と ports は、中の項目が値を含むので、エラーの文には項目の名前だけを書く
	if row.Env, err = json.Marshal(record.Env); err != nil {
		return specRow{}, fmt.Errorf("env の JSON 化: %w", err)
	}
	if row.Files, err = json.Marshal(record.Files); err != nil {
		return specRow{}, fmt.Errorf("files の JSON 化: %w", err)
	}
	if row.Ports, err = json.Marshal(record.Ports); err != nil {
		return specRow{}, fmt.Errorf("ports の JSON 化: %w", err)
	}
	// 権限が無ければ NULL のまま。reconciler は、NULL でないことを「鍵を渡す」の目印にする
	if len(record.APIPermissions) > 0 {
		if row.APIPermissions, err = json.Marshal(record.APIPermissions); err != nil {
			return specRow{}, fmt.Errorf("api_permissions の JSON 化: %w", err)
		}
	}
	if record.ImagePullAuth != nil {
		if row.ImagePullAuth, err = json.Marshal(record.ImagePullAuth); err != nil {
			return specRow{}, fmt.Errorf("image_pull_auth の JSON 化: %w", err)
		}
	}
	// 省かれたヘルスチェックは NULL のまま(空のオブジェクトを保存しない)
	if record.HealthCheck != nil {
		if row.HealthCheck, err = json.Marshal(record.HealthCheck); err != nil {
			return specRow{}, fmt.Errorf("health_check の JSON 化: %w", err)
		}
	}
	return row, nil
}

// record は、読んだ行を model の値に戻す。
func (row specRow) record() (model.SpecRecord, error) {
	record := model.SpecRecord{
		WorkloadID: sharedmodel.WorkloadID(row.WorkloadID), Version: row.Version, Image: row.Image, ImageDigest: row.ImageDigest,
		CPUMillis: row.CPUMillis, MemoryMiB: row.MemoryMiB, EphemeralStorageMiB: row.EphemeralStorageMiB,
		StopGraceSeconds: row.StopGraceSeconds, Retries: row.Retries, TimeoutSeconds: row.TimeoutSeconds, CreatedAt: row.CreatedAt.UTC(),
	}
	if row.DeployTimeoutSeconds != nil {
		record.DeployTimeoutSeconds = *row.DeployTimeoutSeconds
	}
	if row.Profile != nil {
		record.Profile = *row.Profile
	}
	targets := []struct {
		name   string
		raw    []byte
		target any
	}{
		{"command", row.Command, &record.Command}, {"args", row.Args, &record.Args},
		{"env", row.Env, &record.Env}, {"files", row.Files, &record.Files}, {"ports", row.Ports, &record.Ports},
		{"health_check", row.HealthCheck, &record.HealthCheck}, {"api_permissions", row.APIPermissions, &record.APIPermissions},
		{"image_pull_auth", row.ImagePullAuth, &record.ImagePullAuth},
	}
	for _, item := range targets {
		if len(item.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(item.raw, item.target); err != nil {
			return model.SpecRecord{}, fmt.Errorf("specs の %s を読めません: %w", item.name, err)
		}
	}
	return record, nil
}
