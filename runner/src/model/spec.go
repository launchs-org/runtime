package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

const (
	// maxContentBytes は、env の value と files の content の合計の上限(1MiB)。
	// Kubernetes の ConfigMap と Secret の上限に合わせる。
	maxContentBytes = 1 << 20
	// maxCommandBytes は、command と args の合計の上限(64KiB)。
	maxCommandBytes = 64 << 10
	// maxImageLength は、イメージの書き方の最大の長さ。
	maxImageLength = 1024
	// defaultDeployTimeoutSeconds は、反映を待つ時間の既定値(5 分)。
	defaultDeployTimeoutSeconds = 300
)

// ErrSpecTooLarge は、env と files の中身の合計が 1MiB を超えたことを表す(API では 400 spec_too_large)。
var ErrSpecTooLarge = errors.New("env と files の合計が 1MiB を超えています")

// SpecInput は、API で受け取った Spec。省かれた項目は、nil か空。
// まだ使えない項目(health_check など)は、中身を持たず、送られたかだけを持つ。
// 黙って捨てると、PaaS が効いていると思い込むので、受け取った上で断る。
type SpecInput struct {
	Image                string
	Command              []string
	Args                 []string
	Env                  []EnvInput
	Files                []FileInput
	Ports                []PortInput
	Resources            ResourcesInput
	StopGraceSeconds     *int
	DeployTimeoutSeconds *int
	Retries              *int // job だけの項目。long_running では常に断る
	TimeoutSeconds       *int // 同上
	HealthCheckGiven     bool // 段階 3 で使えるようにする
	MountsGiven          bool // 段階 5
	APIPermissionsGiven  bool // 段階 8
	ImagePullAuthGiven   bool // 後
}

// Spec は、何を動かすかの1つの版。作ったら変えない。
// 版とイメージの digest は、Publish で決まる(受け取った時点では、まだ無い)。
type Spec struct {
	version              int
	image                string
	digest               string
	command              []string
	args                 []string
	env                  []EnvVar
	files                []File
	ports                []Port
	resources            Resources
	stopGraceSeconds     int
	deployTimeoutSeconds int
	createdAt            time.Time
}

// NewSpec は、受け取った Spec を確かめて作る。誤りはすべて集めて、項目の場所つきで InputError にする。
// 項目の場所は prefix から始める(Workload の作成なら spec)。
func NewSpec(prefix string, input SpecInput, limits Limits) (Spec, error) {
	list := &problemList{}
	spec := newSpec(list, prefix, input, limits)
	if err := list.err(); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

// newSpec は、Spec の各項目を確かめて、不正を list に集める。
func newSpec(list *problemList, prefix string, input SpecInput, limits Limits) Spec {
	spec := Spec{
		image:     newImage(list, prefix+".image", input.Image),
		command:   input.Command,
		args:      input.Args,
		env:       newEnvVars(list, prefix+".env", input.Env),
		files:     newFiles(list, prefix+".files", input.Files),
		ports:     newPorts(list, prefix+".ports", input.Ports),
		resources: newResources(list, prefix+".resources", input.Resources, limits),
	}
	checkCommand(list, prefix, input)
	spec.stopGraceSeconds = pickSeconds(list, prefix+".stop_grace_seconds", input.StopGraceSeconds,
		secondsRange{fallback: sharedmodel.DefaultStopGraceSeconds, minimum: 0, maximum: maxStopGraceSeconds})
	spec.deployTimeoutSeconds = pickSeconds(list, prefix+".deploy_timeout_seconds", input.DeployTimeoutSeconds,
		secondsRange{fallback: defaultDeployTimeoutSeconds, minimum: 1, maximum: limits.MaxDeployTimeoutSeconds})
	checkUnsupported(list, prefix, input)
	if spec.contentBytes() > maxContentBytes {
		list.tooLarge = true
	}
	return spec
}

// newImage は、イメージの書き方の、レジストリに問い合わせる前の確認を行う。
// 書き方そのものの確認(タグと digest の形)は、レジストリを扱う registry が行う。
func newImage(list *problemList, field, raw string) string {
	switch {
	case raw == "":
		list.add(field, "必須です")
	case len(raw) > maxImageLength:
		list.add(field, "1024 バイト以下にしてください")
	case strings.ContainsRune(raw, 0):
		list.add(field, "NUL 文字は使えません")
	}
	return raw
}

// checkCommand は、command と args に NUL が無いことと、合計の大きさを確かめる。
// NUL は PostgreSQL の jsonb に入らず、プロセスの引数にも渡せない。
func checkCommand(list *problemList, prefix string, input SpecInput) {
	total := 0
	groups := []struct {
		field  string
		values []string
	}{{"command", input.Command}, {"args", input.Args}}
	for _, group := range groups {
		for index, value := range group.values {
			total += len(value)
			if strings.ContainsRune(value, 0) {
				list.add(fmt.Sprintf("%s.%s[%d]", prefix, group.field, index), "NUL 文字は使えません")
			}
		}
	}
	if total > maxCommandBytes {
		list.add(prefix+".command", "command と args は合わせて 64KiB 以下にしてください")
	}
}

// secondsRange は、秒数の既定値と、許す範囲。
type secondsRange struct {
	fallback int // 省かれたときの値
	minimum  int
	maximum  int
}

// pickSeconds は、秒数を確かめる。省かれたら既定値を返す。
func pickSeconds(list *problemList, field string, given *int, allowed secondsRange) int {
	if given == nil {
		return allowed.fallback
	}
	if message := rangeProblem(*given, allowed.minimum, allowed.maximum); message != "" {
		list.add(field, message)
		return allowed.fallback
	}
	return *given
}

// checkUnsupported は、まだ使えない項目と、long_running で使えない項目が送られたら断る。
func checkUnsupported(list *problemList, prefix string, input SpecInput) {
	unavailable := map[string]bool{
		"health_check":    input.HealthCheckGiven,
		"mounts":          input.MountsGiven,
		"api_permissions": input.APIPermissionsGiven,
		"image_pull_auth": input.ImagePullAuthGiven,
	}
	for _, field := range []string{"health_check", "mounts", "api_permissions", "image_pull_auth"} {
		if unavailable[field] {
			list.add(prefix+"."+field, "この項目はまだ使えません")
		}
	}
	if input.Retries != nil {
		list.add(prefix+".retries", "long_running では使えません(job だけの項目です)")
	}
	if input.TimeoutSeconds != nil {
		list.add(prefix+".timeout_seconds", "long_running では使えません(job だけの項目です)")
	}
}

// contentBytes は、env の value と files の content の、UTF-8 のバイト数の合計を返す(秘密の値も暗号化する前の大きさで数える)。
func (spec Spec) contentBytes() int {
	total := 0
	for _, env := range spec.env {
		total += len(env.value.Reveal())
	}
	for _, file := range spec.files {
		total += len(file.content.Reveal())
	}
	return total
}

// Publish は、版とイメージの digest を決めた Spec を返す。受け取っただけの Spec は、この後で DB に保存できる形になる。
// 時刻は DB の精度(マイクロ秒)にそろえる。
func (spec Spec) Publish(version int, digest string, now time.Time) Spec {
	spec.version = version
	spec.digest = digest
	spec.createdAt = now.UTC().Truncate(time.Microsecond)
	return spec
}

// Version は版を返す。
func (spec Spec) Version() int { return spec.version }

// Image は、送られたままのイメージ(タグのこともある)を返す。
func (spec Spec) Image() string { return spec.image }

// ImageDigest は、digest に固定したイメージを返す。
func (spec Spec) ImageDigest() string { return spec.digest }

// Command は command を返す。省かれていれば nil。
func (spec Spec) Command() []string { return spec.command }

// Args は args を返す。省かれていれば nil。
func (spec Spec) Args() []string { return spec.args }

// Env は環境変数の一覧を返す。
func (spec Spec) Env() []EnvVar { return spec.env }

// Files はファイルの一覧を返す。
func (spec Spec) Files() []File { return spec.files }

// Ports はポートの一覧を返す。
func (spec Spec) Ports() []Port { return spec.ports }

// Resources は確保する資源を返す。
func (spec Spec) Resources() Resources { return spec.resources }

// StopGraceSeconds は、止めるときに待つ秒数を返す。
func (spec Spec) StopGraceSeconds() int { return spec.stopGraceSeconds }

// DeployTimeoutSeconds は、反映を待つ秒数を返す。
func (spec Spec) DeployTimeoutSeconds() int { return spec.deployTimeoutSeconds }

// CreatedAt は作った時刻を返す。
func (spec Spec) CreatedAt() time.Time { return spec.createdAt }
