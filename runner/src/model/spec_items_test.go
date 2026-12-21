package model

import (
	"strings"
	"testing"
)

// validatePorts は、ポートだけを確かめて、不正の項目の場所を返す。
func validatePorts(inputs []PortInput) []string {
	input := validSpecInput()
	input.Ports = inputs
	_, err := NewSpec("spec", input, testLimits())
	return problemFields(err)
}

// TestSpec_Ports は、ポートの決まりを確かめる。
func TestSpec_Ports(test *testing.T) {
	cases := []struct {
		name   string
		inputs []PortInput
		want   string // 断る項目。空なら通る
	}{
		{"番号 1 は通る", []PortInput{{Name: "a", Port: 1, Protocol: "tcp"}}, ""},
		{"番号 65535 は通る", []PortInput{{Name: "a", Port: 65535, Protocol: "tcp"}}, ""},
		{"番号 0 は断る", []PortInput{{Name: "a", Port: 0, Protocol: "tcp"}}, "spec.ports[0].port"},
		{"番号 65536 は断る", []PortInput{{Name: "a", Port: 65536, Protocol: "tcp"}}, "spec.ports[0].port"},
		{"知らない protocol は断る", []PortInput{{Name: "a", Port: 80, Protocol: "sctp"}}, "spec.ports[0].protocol"},
		{"name が不正なら断る", []PortInput{{Name: "A", Port: 80, Protocol: "tcp"}}, "spec.ports[0].name"},
		{"name の重複は断る", []PortInput{{Name: "a", Port: 80, Protocol: "tcp"}, {Name: "a", Port: 81, Protocol: "tcp"}}, "spec.ports[1].name"},
		{"http 80 と tcp 80 は同じ TCP なので断る", []PortInput{{Name: "a", Port: 80, Protocol: "http"}, {Name: "b", Port: 80, Protocol: "tcp"}}, "spec.ports[1].port"},
		{"tcp 53 と udp 53 は通る", []PortInput{{Name: "a", Port: 53, Protocol: "tcp"}, {Name: "b", Port: 53, Protocol: "udp"}}, ""},
		{"udp 53 を2つは断る", []PortInput{{Name: "a", Port: 53, Protocol: "udp"}, {Name: "b", Port: 53, Protocol: "udp"}}, "spec.ports[1].port"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fields := validatePorts(testCase.inputs)
			if testCase.want == "" && len(fields) > 0 {
				test.Errorf("通るはずが %v でした", fields)
			}
			if testCase.want != "" && !hasField(fields, testCase.want) {
				test.Errorf("%s が断られるはずが %v でした", testCase.want, fields)
			}
		})
	}
}

// TestName_New は、name の決まりを確かめる(Workload とポートで同じ)。
func TestName_New(test *testing.T) {
	cases := []struct {
		name  string
		raw   string
		valid bool
	}{
		{"1 文字は通る", "a", true},
		{"63 文字は通る", strings.Repeat("a", 63), true},
		{"64 文字は断る", strings.Repeat("a", 64), false},
		{"数字と - を含むものは通る", "api-v2", true},
		{"大文字は断る", "Api", false},
		{"_ は断る", "a_b", false},
		{"数字で始まると断る", "1a", false},
		{"- で終わると断る", "a-", false},
		{"- で始まると断る", "-a", false},
		{"空は断る", "", false},
		{"末尾の改行は断る", "api\n", false},
		{"日本語は断る", "あ", false},
		{"ドットは断る", "a.b", false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			name, err := NewName("name", testCase.raw)
			if (err == nil) != testCase.valid {
				test.Errorf("通るかが %v のはずが %v でした", testCase.valid, err)
			}
			if err == nil && name.String() != testCase.raw {
				test.Errorf("name が変わりました: %s", name)
			}
		})
	}
}

// fillEnvValues は、value を省いた環境変数に空の値を入れる。名前の決まりなど、value 以外を確かめるテストで、
// 「value が必須」の指摘が混ざらないようにするため(必須の確認は TestSpec_ValueRequired が行う)。
func fillEnvValues(inputs []EnvInput) []EnvInput {
	filled := make([]EnvInput, len(inputs))
	for index, input := range inputs {
		if input.Value == nil {
			input.Value = plain("")
		}
		filled[index] = input
	}
	return filled
}

// fillFileContents は、content を省いたファイルに空の中身を入れる(fillEnvValues と同じ理由)。
func fillFileContents(inputs []FileInput) []FileInput {
	filled := make([]FileInput, len(inputs))
	for index, input := range inputs {
		if input.Content == nil {
			input.Content = plain("")
		}
		filled[index] = input
	}
	return filled
}

// validateEnv は、環境変数だけを確かめて、不正の項目の場所を返す。
func validateEnv(inputs []EnvInput) []string {
	input := validSpecInput()
	input.Env = fillEnvValues(inputs)
	_, err := NewSpec("spec", input, testLimits())
	return problemFields(err)
}

// TestSpec_Env は、環境変数の決まりを確かめる。
func TestSpec_Env(test *testing.T) {
	cases := []struct {
		name   string
		inputs []EnvInput
		want   string
	}{
		{"英字、数字、-、_、. は通る", []EnvInput{{Name: "My-Var_1.x"}}, ""},
		{"_ で始まっても通る", []EnvInput{{Name: "_X"}}, ""},
		{"253 文字は通る", []EnvInput{{Name: strings.Repeat("A", 253)}}, ""},
		{"254 文字は断る", []EnvInput{{Name: strings.Repeat("A", 254)}}, "spec.env[0].name"},
		{"数字で始まると断る", []EnvInput{{Name: "1A"}}, "spec.env[0].name"},
		{"空の name は断る", []EnvInput{{Name: ""}}, "spec.env[0].name"},
		{"= を含むと断る", []EnvInput{{Name: "A=B"}}, "spec.env[0].name"},
		{"空白を含むと断る", []EnvInput{{Name: "A B"}}, "spec.env[0].name"},
		{"LAUNCHS_ で始まると断る", []EnvInput{{Name: "LAUNCHS_API_TOKEN"}}, "spec.env[0].name"},
		{"launchs_ は別の名前なので通る", []EnvInput{{Name: "launchs_x"}}, ""},
		{"LAUNCHS だけ(_ なし)は通る", []EnvInput{{Name: "LAUNCHS"}}, ""},
		{"名前が . だけなら断る", []EnvInput{{Name: "."}}, "spec.env[0].name"},
		{"名前が .. で始まると断る", []EnvInput{{Name: "..x"}}, "spec.env[0].name"},
		{"名前が .. だけなら断る", []EnvInput{{Name: ".."}}, "spec.env[0].name"},
		{"名前が . で始まっても、.. でなければ通る", []EnvInput{{Name: ".x"}}, ""},
		{"重複は断る", []EnvInput{{Name: "A"}, {Name: "A"}}, "spec.env[1].name"},
		{"大文字小文字が違えば別の名前", []EnvInput{{Name: "A"}, {Name: "a"}}, ""},
		{"value の NUL は断る", []EnvInput{{Name: "A", Value: plain("x\x00")}}, "spec.env[0].value"},
		{"空の value は通る", []EnvInput{{Name: "A", Value: plain("")}}, ""},
		{"秘密の値の NUL も断る", []EnvInput{{Name: "A", Value: plain("\x00"), Secret: true}}, "spec.env[0].value"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fields := validateEnv(testCase.inputs)
			if testCase.want == "" && len(fields) > 0 {
				test.Errorf("通るはずが %v でした", fields)
			}
			if testCase.want != "" && !hasField(fields, testCase.want) {
				test.Errorf("%s が断られるはずが %v でした", testCase.want, fields)
			}
		})
	}
}

// validateFiles は、ファイルだけを確かめて、不正の項目の場所を返す。
func validateFiles(inputs []FileInput) []string {
	input := validSpecInput()
	input.Files = fillFileContents(inputs)
	_, err := NewSpec("spec", input, testLimits())
	return problemFields(err)
}

// longPath は、要素が 255 バイトを超えない、指定のバイト数の path を作る。
func longPath(total int) string {
	path := ""
	for len(path) < total {
		room := total - len(path)
		element := strings.Repeat("a", min(100, room-1))
		path += "/" + element
	}
	return path
}

// TestSpec_Files は、ファイルの path と中身の決まりを確かめる。
func TestSpec_Files(test *testing.T) {
	cases := []struct {
		name   string
		inputs []FileInput
		want   string
	}{
		{"絶対パスは通る", []FileInput{{Path: "/etc/app/config.yaml"}}, ""},
		{"相対パスは断る", []FileInput{{Path: "etc/app"}}, "spec.files[0].path"},
		{"空は断る", []FileInput{{Path: ""}}, "spec.files[0].path"},
		{".. を含むと断る", []FileInput{{Path: "/etc/../x"}}, "spec.files[0].path"},
		{"// を含むと断る", []FileInput{{Path: "/etc//x"}}, "spec.files[0].path"},
		{"末尾の / は断る", []FileInput{{Path: "/etc/x/"}}, "spec.files[0].path"},
		{"/ だけは断る", []FileInput{{Path: "/"}}, "spec.files[0].path"},
		{": を含むと断る", []FileInput{{Path: "/etc/a:b"}}, "spec.files[0].path"},
		{"/proc の下は断る", []FileInput{{Path: "/proc/x"}}, "spec.files[0].path"},
		{"/sys の下は断る", []FileInput{{Path: "/sys/x"}}, "spec.files[0].path"},
		{"/dev の下は断る", []FileInput{{Path: "/dev/x"}}, "spec.files[0].path"},
		{"/proc 自体も断る", []FileInput{{Path: "/proc"}}, "spec.files[0].path"},
		{"/process は通る(/proc の前方一致ではない)", []FileInput{{Path: "/process/x"}}, ""},
		{"NUL を含む path は断る", []FileInput{{Path: "/a\x00b"}}, "spec.files[0].path"},
		{"4096 バイトちょうどは通る", []FileInput{{Path: longPath(4096)}}, ""},
		{"4097 バイトは断る", []FileInput{{Path: longPath(4097)}}, "spec.files[0].path"},
		{"1つの要素が 255 バイトちょうどなら通る", []FileInput{{Path: "/" + strings.Repeat("a", 255)}}, ""},
		{"1つの要素が 256 バイトなら断る", []FileInput{{Path: "/" + strings.Repeat("a", 256)}}, "spec.files[0].path"},
		{"2つ目の要素が 256 バイトでも断る", []FileInput{{Path: "/a/" + strings.Repeat("b", 256)}}, "spec.files[0].path"},
		{"重複は断る", []FileInput{{Path: "/a"}, {Path: "/a"}}, "spec.files[1].path"},
		{"/a の後に /a/b は断る(親がファイル)", []FileInput{{Path: "/a"}, {Path: "/a/b"}}, "spec.files[1].path"},
		{"/a/b の後に /a は断る(子がある)", []FileInput{{Path: "/a/b"}, {Path: "/a"}}, "spec.files[1].path"},
		{"/a と /ab は別なので通る", []FileInput{{Path: "/a"}, {Path: "/ab"}}, ""},
		{"content の NUL は断る", []FileInput{{Path: "/a", Content: plain("x\x00")}}, "spec.files[0].content"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			fields := validateFiles(testCase.inputs)
			if testCase.want == "" && len(fields) > 0 {
				test.Errorf("通るはずが %v でした", fields)
			}
			if testCase.want != "" && !hasField(fields, testCase.want) {
				test.Errorf("%s が断られるはずが %v でした", testCase.want, fields)
			}
		})
	}
}
