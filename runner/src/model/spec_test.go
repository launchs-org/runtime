package model

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/launchs-org/shared/secret"
)

// testLimits は、既定の上限(dev-docs/concepts.md の「指定できる値の上限」)。
func testLimits() Limits {
	return Limits{MaxCount: 100, MaxCPUMillis: 4000, MaxMemoryMiB: 8192, MaxEphemeralStorageMiB: 10240, MaxDeployTimeoutSeconds: 3600,
		MaxJobRetries: 10, MaxJobTimeoutSeconds: 86400}
}

// plain は、テストに使う、秘密の型の値の指す先を作る。
func plain(text string) *secret.Value {
	value := secret.NewValue(text)
	return &value
}

// intPtr は、整数の指す先を作る。
func intPtr(value int) *int { return &value }

// validSpecInput は、決まりを守っている最小の Spec の入力。
func validSpecInput() SpecInput {
	return SpecInput{Image: "nginx:1.27"}
}

// problemFields は、InputError の項目の場所を集める。InputError でなければ nil。
func problemFields(err error) []string {
	var inputErr *InputError
	if !errors.As(err, &inputErr) {
		return nil
	}
	fields := make([]string, 0, len(inputErr.Problems))
	for _, problem := range inputErr.Problems {
		fields = append(fields, problem.Field)
	}
	return fields
}

// hasField は、項目の場所の一覧に field があるかを返す。
func hasField(fields []string, field string) bool {
	for _, item := range fields {
		if item == field {
			return true
		}
	}
	return false
}

// TestNewSpec_Defaults は、省いた項目に既定値が入ることを確かめる。
func TestNewSpec_Defaults(test *testing.T) {
	spec, err := NewSpec("spec", validSpecInput(), testLimits())
	if err != nil {
		test.Fatal(err)
	}
	want := Resources{CPUMillis: 250, MemoryMiB: 256, EphemeralStorageMiB: 1024}
	if spec.Resources() != want {
		test.Errorf("資源の既定値が %+v のはずが %+v でした", want, spec.Resources())
	}
	if spec.StopGraceSeconds() != 30 || spec.DeployTimeoutSeconds() != 300 {
		test.Errorf("猶予 30、反映の待ち 300 のはずが %d、%d でした", spec.StopGraceSeconds(), spec.DeployTimeoutSeconds())
	}
}

// TestNewSpec_DefaultsCappedByLimits は、省いた項目の既定値が上限より大きいとき上限の値になり、
// 上限が既定値以上なら既定値のままであることを確かめる(MAX_* を下げた環境で、上限を超える値が通らないようにするため)。
func TestNewSpec_DefaultsCappedByLimits(test *testing.T) {
	cases := []struct {
		name   string
		limits Limits
		want   Resources
		grace  int
		wait   int
	}{
		{
			"4 つの上限が既定値より小さければ、省いた項目は上限の値になる",
			Limits{MaxCount: 100, MaxCPUMillis: 100, MaxMemoryMiB: 128, MaxEphemeralStorageMiB: 512, MaxDeployTimeoutSeconds: 60},
			Resources{CPUMillis: 100, MemoryMiB: 128, EphemeralStorageMiB: 512}, 30, 60,
		},
		{
			"上限が既定値ちょうどなら既定値のまま",
			Limits{MaxCount: 100, MaxCPUMillis: 250, MaxMemoryMiB: 256, MaxEphemeralStorageMiB: 1024, MaxDeployTimeoutSeconds: 300},
			Resources{CPUMillis: 250, MemoryMiB: 256, EphemeralStorageMiB: 1024}, 30, 300,
		},
		{
			"上限が既定値より大きければ既定値のまま",
			testLimits(),
			Resources{CPUMillis: 250, MemoryMiB: 256, EphemeralStorageMiB: 1024}, 30, 300,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			spec, err := NewSpec("spec", validSpecInput(), testCase.limits)
			if err != nil {
				test.Fatal(err)
			}
			if spec.Resources() != testCase.want {
				test.Errorf("資源が %+v のはずが %+v でした", testCase.want, spec.Resources())
			}
			if spec.StopGraceSeconds() != testCase.grace || spec.DeployTimeoutSeconds() != testCase.wait {
				test.Errorf("猶予 %d、反映の待ち %d のはずが %d、%d でした",
					testCase.grace, testCase.wait, spec.StopGraceSeconds(), spec.DeployTimeoutSeconds())
			}
		})
	}
}

// TestNewSpec_Numbers は、資源と秒数の境界の値を確かめる。
func TestNewSpec_Numbers(test *testing.T) {
	cases := []struct {
		name  string
		apply func(input *SpecInput)
		field string // 断る項目。空なら通る
	}{
		{"cpu_millis が上限ちょうどなら通る", func(input *SpecInput) { input.Resources.CPUMillis = intPtr(4000) }, ""},
		{"cpu_millis が 1 なら通る", func(input *SpecInput) { input.Resources.CPUMillis = intPtr(1) }, ""},
		{"cpu_millis が 0 なら断る", func(input *SpecInput) { input.Resources.CPUMillis = intPtr(0) }, "spec.resources.cpu_millis"},
		{"cpu_millis が負なら断る", func(input *SpecInput) { input.Resources.CPUMillis = intPtr(-1) }, "spec.resources.cpu_millis"},
		{"cpu_millis が上限 + 1 なら断る", func(input *SpecInput) { input.Resources.CPUMillis = intPtr(4001) }, "spec.resources.cpu_millis"},
		{"memory_mib が上限 + 1 なら断る", func(input *SpecInput) { input.Resources.MemoryMiB = intPtr(8193) }, "spec.resources.memory_mib"},
		{"memory_mib が 15 なら断る(コンテナが起動できない小ささ)", func(input *SpecInput) { input.Resources.MemoryMiB = intPtr(15) }, "spec.resources.memory_mib"},
		{"memory_mib が 16 なら通る", func(input *SpecInput) { input.Resources.MemoryMiB = intPtr(16) }, ""},
		{"memory_mib が上限ちょうどなら通る", func(input *SpecInput) { input.Resources.MemoryMiB = intPtr(8192) }, ""},
		{"ephemeral_storage_mib が 0 なら断る", func(input *SpecInput) { input.Resources.EphemeralStorageMiB = intPtr(0) }, "spec.resources.ephemeral_storage_mib"},
		{"ephemeral_storage_mib が上限 + 1 なら断る", func(input *SpecInput) { input.Resources.EphemeralStorageMiB = intPtr(10241) }, "spec.resources.ephemeral_storage_mib"},
		{"stop_grace_seconds が 0 なら通る", func(input *SpecInput) { input.StopGraceSeconds = intPtr(0) }, ""},
		{"stop_grace_seconds が 300 なら通る", func(input *SpecInput) { input.StopGraceSeconds = intPtr(300) }, ""},
		{"stop_grace_seconds が 301 なら断る", func(input *SpecInput) { input.StopGraceSeconds = intPtr(301) }, "spec.stop_grace_seconds"},
		{"stop_grace_seconds が負なら断る", func(input *SpecInput) { input.StopGraceSeconds = intPtr(-1) }, "spec.stop_grace_seconds"},
		{"deploy_timeout_seconds が下限の 30 なら通る", func(input *SpecInput) { input.DeployTimeoutSeconds = intPtr(30) }, ""},
		{"deploy_timeout_seconds が 29 なら断る", func(input *SpecInput) { input.DeployTimeoutSeconds = intPtr(29) }, "spec.deploy_timeout_seconds"},
		{"deploy_timeout_seconds が 0 なら断る", func(input *SpecInput) { input.DeployTimeoutSeconds = intPtr(0) }, "spec.deploy_timeout_seconds"},
		{"deploy_timeout_seconds が上限ちょうどなら通る", func(input *SpecInput) { input.DeployTimeoutSeconds = intPtr(3600) }, ""},
		{"deploy_timeout_seconds が上限 + 1 なら断る", func(input *SpecInput) { input.DeployTimeoutSeconds = intPtr(3601) }, "spec.deploy_timeout_seconds"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			testCase.apply(&input)
			_, err := NewSpec("spec", input, testLimits())
			if testCase.field == "" {
				if err != nil {
					test.Errorf("通るはずが %v でした", err)
				}
				return
			}
			if !hasField(problemFields(err), testCase.field) {
				test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
			}
		})
	}
}

// TestNewSpec_LimitsFromEnvironment は、上限を変えると、通る値と断る値が変わることを確かめる。
func TestNewSpec_LimitsFromEnvironment(test *testing.T) {
	input := validSpecInput()
	input.Resources.CPUMillis = intPtr(8000)
	if _, err := NewSpec("spec", input, testLimits()); err == nil {
		test.Error("既定の上限では断られるはずです")
	}
	limits := testLimits()
	limits.MaxCPUMillis = 8000
	if _, err := NewSpec("spec", input, limits); err != nil {
		test.Errorf("上限を上げれば通るはずが %v でした", err)
	}
}

// TestNewSpec_Image は、イメージの決まりを確かめる。
func TestNewSpec_Image(test *testing.T) {
	cases := []struct {
		name  string
		image string
		valid bool
	}{
		{"タグ付きは通る", "nginx:1.27", true},
		{"空は断る", "", false},
		{"NUL を含むと断る", "nginx\x00", false},
		{"1024 バイトちょうどは通る", strings.Repeat("a", 1024), true},
		{"1025 バイトは断る", strings.Repeat("a", 1025), false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewSpec("spec", SpecInput{Image: testCase.image}, testLimits())
			if (err == nil) != testCase.valid {
				test.Errorf("通るかが %v のはずが %v でした", testCase.valid, err)
			}
		})
	}
}

// TestNewSpec_Command は、command と args の NUL と大きさの決まりを確かめる。
func TestNewSpec_Command(test *testing.T) {
	cases := []struct {
		name  string
		apply func(input *SpecInput)
		field string
	}{
		{"command に NUL があると断る", func(input *SpecInput) { input.Command = []string{"a", "b\x00"} }, "spec.command[1]"},
		{"args に NUL があると断る", func(input *SpecInput) { input.Args = []string{"a\x00"} }, "spec.args[0]"},
		{"合わせて 64KiB ちょうどは通る", func(input *SpecInput) {
			input.Command, input.Args = []string{strings.Repeat("a", 32<<10)}, []string{strings.Repeat("a", 32<<10)}
		}, ""},
		{"合わせて 64KiB + 1 バイトは断る", func(input *SpecInput) {
			input.Command, input.Args = []string{strings.Repeat("a", 32<<10)}, []string{strings.Repeat("a", 32<<10+1)}
		}, "spec.command"},
		{"$ を含んでも通る(渡すときに処理する)", func(input *SpecInput) { input.Args = []string{"$(NAME)"} }, ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			testCase.apply(&input)
			_, err := NewSpec("spec", input, testLimits())
			if testCase.field == "" {
				if err != nil {
					test.Errorf("通るはずが %v でした", err)
				}
				return
			}
			if !hasField(problemFields(err), testCase.field) {
				test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
			}
		})
	}
}

// spreadEnv は、長い値を、1つが 100000 バイトを超えない環境変数に分ける(環境変数1つの上限は 131071 バイトのため)。
func spreadEnv(content string) []EnvInput {
	var inputs []EnvInput
	for index := 0; len(content) > 0; index++ {
		size := min(len(content), 100000)
		// マルチバイトの文字の途中で切らないよう、文字の切れ目まで戻す
		for size < len(content) && size > 0 && !utf8.RuneStart(content[size]) {
			size--
		}
		inputs = append(inputs, EnvInput{Name: fmt.Sprintf("E%d", index), Value: plain(content[:size])})
		content = content[size:]
	}
	return inputs
}

// TestNewSpec_Size は、env と files の合計の境界(ちょうど 1MiB は通る)と、バイト数で数えることを確かめる。
func TestNewSpec_Size(test *testing.T) {
	const megabyte = 1 << 20
	cases := []struct {
		name     string
		env      string
		file     string
		tooLarge bool
	}{
		{"合計がちょうど 1MiB なら通る", strings.Repeat("a", megabyte-10), strings.Repeat("b", 10), false},
		{"1 バイト超えると断る", strings.Repeat("a", megabyte-10), strings.Repeat("b", 11), true},
		{"マルチバイトの文字はバイト数で数える(3 バイトの文字)", strings.Repeat("あ", megabyte/3), "a", false},
		{"マルチバイトで 1 バイト超えると断る", strings.Repeat("あ", megabyte/3), "ab", true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			input.Env = spreadEnv(testCase.env)
			input.Files = []FileInput{{Path: "/data/a", Content: plain(testCase.file), Secret: true}}
			_, err := NewSpec("spec", input, testLimits())
			if testCase.tooLarge != errors.Is(err, ErrSpecTooLarge) {
				test.Errorf("ErrSpecTooLarge が %v のはずが %v でした", testCase.tooLarge, err)
			}
			if !testCase.tooLarge && err != nil {
				test.Errorf("通るはずが %v でした", err)
			}
		})
	}
}

// TestNewSpec_MultipleProblems は、複数の誤りを、項目の場所つきで一度に返すことを確かめる。
func TestNewSpec_MultipleProblems(test *testing.T) {
	input := SpecInput{
		Image: "",
		Ports: []PortInput{{Name: "web", Port: 0, Protocol: "http"}, {Name: "web", Port: 80, Protocol: "ftp"}},
		Env:   []EnvInput{{Name: "1BAD"}},
		Files: []FileInput{{Path: "relative"}},
	}
	input.Resources.MemoryMiB = intPtr(0)
	_, err := NewSpec("spec", input, testLimits())
	fields := problemFields(err)
	for _, want := range []string{"spec.image", "spec.ports[0].port", "spec.ports[1].protocol", "spec.env[0].name", "spec.files[0].path", "spec.resources.memory_mib"} {
		if !hasField(fields, want) {
			test.Errorf("%s が含まれるはずが %v でした", want, fields)
		}
	}
	// 項目の場所の接頭辞を変えると、場所も変わる(Spec の送信では spec を付けない)
	_, err = NewSpec("", SpecInput{}, testLimits())
	if !hasField(problemFields(err), "image") || hasField(problemFields(err), ".image") {
		test.Errorf("接頭辞が空のときの場所が image(先頭に . が付かない)のはずが %v でした", problemFields(err))
	}
}

// TestNewSpec_Unsupported は、まだ使えない項目を、受け取った上で断ることを確かめる。空の配列の mounts などは、送られていないものとして通す。
func TestNewSpec_Unsupported(test *testing.T) {
	cases := []struct {
		name  string
		apply func(input *SpecInput)
		field string
	}{
		{"空でない mounts", func(input *SpecInput) { input.MountsGiven = true }, "spec.mounts"},
		{"空でない api_permissions", func(input *SpecInput) { input.APIPermissionsGiven = true }, "spec.api_permissions"},
		{"image_pull_auth", func(input *SpecInput) { input.ImagePullAuthGiven = true }, "spec.image_pull_auth"},
		{"retries は long_running では常に断る", func(input *SpecInput) { input.Retries = intPtr(3) }, "spec.retries"},
		{"retries が 0 でも断る", func(input *SpecInput) { input.Retries = intPtr(0) }, "spec.retries"},
		{"timeout_seconds は long_running では常に断る", func(input *SpecInput) { input.TimeoutSeconds = intPtr(60) }, "spec.timeout_seconds"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"は 400", func(test *testing.T) {
			input := validSpecInput()
			testCase.apply(&input)
			_, err := NewSpec("spec", input, testLimits())
			if !hasField(problemFields(err), testCase.field) {
				test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
			}
		})
	}
}

// TestSpec_Publish は、版と digest と時刻(DB の精度)が決まることを確かめる。
func TestSpec_Publish(test *testing.T) {
	spec, err := NewSpec("spec", validSpecInput(), testLimits())
	if err != nil {
		test.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 1, 2, 3, 123456789, time.FixedZone("JST", 9*3600))
	published := spec.Publish(1, "docker.io/library/nginx@sha256:abc", now)
	if published.Version() != 1 || published.ImageDigest() != "docker.io/library/nginx@sha256:abc" || published.Image() != "nginx:1.27" {
		test.Errorf("版、digest、送られた image が違います: %d %s %s", published.Version(), published.ImageDigest(), published.Image())
	}
	if published.CreatedAt().Nanosecond() != 123456000 || published.CreatedAt().Location() != time.UTC {
		test.Errorf("時刻は UTC のマイクロ秒にそろうはずが %v でした", published.CreatedAt())
	}
	if spec.Version() != 0 {
		test.Error("元の Spec は変わらないはずです")
	}
}

// TestNewSpec_ManyItems は、個数の上限を確かめる(ports 50、env 1000、files 100)。
func TestNewSpec_ManyItems(test *testing.T) {
	cases := []struct {
		name  string
		apply func(input *SpecInput, count int)
		field string
		limit int
	}{
		{"ports", func(input *SpecInput, count int) {
			for index := range count {
				input.Ports = append(input.Ports, PortInput{Name: fmt.Sprintf("p%d", index), Port: 1000 + index, Protocol: "tcp"})
			}
		}, "spec.ports", 50},
		{"env", func(input *SpecInput, count int) {
			for index := range count {
				input.Env = append(input.Env, EnvInput{Name: fmt.Sprintf("E%d", index), Value: plain("")})
			}
		}, "spec.env", 1000},
		{"files", func(input *SpecInput, count int) {
			for index := range count {
				input.Files = append(input.Files, FileInput{Path: fmt.Sprintf("/data/f%d", index), Content: plain("")})
			}
		}, "spec.files", 100},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"は上限ちょうどなら通り、1 つ超えると断る", func(test *testing.T) {
			atLimit := validSpecInput()
			testCase.apply(&atLimit, testCase.limit)
			if _, err := NewSpec("spec", atLimit, testLimits()); err != nil {
				test.Errorf("上限ちょうどは通るはずが %v でした", err)
			}
			over := validSpecInput()
			testCase.apply(&over, testCase.limit+1)
			_, err := NewSpec("spec", over, testLimits())
			if !hasField(problemFields(err), testCase.field) {
				test.Errorf("%s が断られるはずが %v でした", testCase.field, err)
			}
		})
	}
}
