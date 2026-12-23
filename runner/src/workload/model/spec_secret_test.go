package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/launchs-org/shared/secret"
)

// leakText は、出力に出てはいけない秘密の値。
const leakText = "leak-canary-9f3a"

// secretWorkloadInput は、env と files の秘密の値(leakText)を持つ作成の入力を作る。
func secretWorkloadInput() WorkloadInput {
	spec := validSpecInput()
	spec.Env = []EnvInput{{Name: "TOKEN", Value: plain(leakText), Secret: true}, {Name: "PLAIN", Value: plain("visible")}}
	spec.Files = []FileInput{{Path: "/etc/key", Content: plain(leakText), Secret: true}}
	return WorkloadInput{Name: "api", Type: "long_running", Count: intPtr(1), Spec: spec}
}

// assertNoLeak は、どの出力の方法でも、値が出ていないことを確かめる。
func assertNoLeak(test *testing.T, label string, value any) {
	test.Helper()
	var textLog, jsonLog bytes.Buffer
	slog.New(slog.NewTextHandler(&textLog, nil)).Info("確認", "value", value)
	slog.New(slog.NewJSONHandler(&jsonLog, nil)).Info("確認", "value", value)
	outputs := map[string]string{"slog の Text": textLog.String(), "slog の JSON": jsonLog.String()}
	for _, verb := range []string{"%s", "%v", "%+v", "%#v"} {
		outputs[verb] = fmt.Sprintf(verb, value)
	}
	outputs["エラーに包む"] = fmt.Errorf("失敗: %v", value).Error()
	if encoded, err := json.Marshal(value); err == nil {
		outputs["JSON"] = string(encoded)
	}
	for name, output := range outputs {
		if strings.Contains(output, leakText) {
			test.Errorf("%s の %s に秘密の値が出ています: %s", label, name, output)
		}
	}
}

// TestWorkloadRequest_NoLeak は、秘密の値を非公開のフィールドに持つ型(入力、EnvVar、File、Spec、WorkloadRequest、Workload)を
// どの方法で出力しても、値が出ないことを確かめる。
func TestWorkloadRequest_NoLeak(test *testing.T) {
	input := secretWorkloadInput()
	request, err := NewWorkloadRequest(input, testLimits())
	if err != nil {
		test.Fatal(err)
	}
	spec := request.Spec()
	published := spec.Publish(1, "docker.io/library/nginx@sha256:abc", testNow())
	record, err := published.Record("workload-1", (&fakeSealer{}).Seal)
	if err != nil {
		test.Fatal(err)
	}
	targets := map[string]any{
		"WorkloadInput":   input,
		"SpecInput":       input.Spec,
		"EnvInput":        input.Spec.Env[0],
		"FileInput":       input.Spec.Files[0],
		"EnvVar":          spec.Env()[0],
		"File":            spec.Files()[0],
		"Spec":            spec,
		"公開した Spec":       published,
		"WorkloadRequest": request,
		"Workload":        NewWorkload("id-1", "tenant-1", request, testNow()),
		"SpecRecord":      record,
	}
	for label, target := range targets {
		assertNoLeak(test, label, target)
		assertNoLeak(test, label+" へのポインター", &target)
	}
}

// TestWorkloadRequest_NoLeakInErrors は、不正な入力のエラーの文に、秘密の値が入らないことを確かめる。
func TestWorkloadRequest_NoLeakInErrors(test *testing.T) {
	input := secretWorkloadInput()
	input.Name = "BAD"
	input.Spec.Env = append(input.Spec.Env, EnvInput{Name: "1BAD", Value: plain(leakText + "\x00"), Secret: true})
	input.Spec.Files = append(input.Spec.Files, FileInput{Path: "relative", Content: plain(leakText)})
	_, err := NewWorkloadRequest(input, testLimits())
	if err == nil {
		test.Fatal("断られるはずです")
	}
	if strings.Contains(err.Error(), leakText) {
		test.Errorf("エラーの文に値が入っています: %v", err)
	}
	assertNoLeak(test, "入力のエラー", err)
}

// TestSpec_ValueRequired は、value と content が必須で、空文字は通ることを確かめる。
func TestSpec_ValueRequired(test *testing.T) {
	cases := []struct {
		name  string
		env   []EnvInput
		files []FileInput
		want  string // 断る項目。空なら通る
	}{
		{"value を省くと断る", []EnvInput{{Name: "A"}}, nil, "spec.env[0].value"},
		{"秘密の value を省いても断る", []EnvInput{{Name: "A", Secret: true}}, nil, "spec.env[0].value"},
		{"2つ目の value を省くと、その場所で断る", []EnvInput{{Name: "A", Value: plain("x")}, {Name: "B"}}, nil, "spec.env[1].value"},
		{"value が空文字なら通る", []EnvInput{{Name: "A", Value: plain("")}}, nil, ""},
		{"content を省くと断る", nil, []FileInput{{Path: "/a"}}, "spec.files[0].content"},
		{"秘密の content を省いても断る", nil, []FileInput{{Path: "/a", Secret: true}}, "spec.files[0].content"},
		{"content が空文字なら通る", nil, []FileInput{{Path: "/a", Content: plain("")}}, ""},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			input.Env, input.Files = testCase.env, testCase.files
			_, err := NewSpec("spec", input, testLimits())
			fields := problemFields(err)
			if testCase.want == "" && err != nil {
				test.Errorf("通るはずが %v でした", err)
			}
			if testCase.want != "" && !hasField(fields, testCase.want) {
				test.Errorf("%s が断られるはずが %v でした", testCase.want, fields)
			}
		})
	}
}

// TestSpec_EnvEntryLimit は、「名前=値」が 131071 バイトまでで、名前の長さも数えることを確かめる。
func TestSpec_EnvEntryLimit(test *testing.T) {
	cases := []struct {
		name   string
		envKey string
		value  string
		valid  bool
	}{
		{"名前 1 文字と値で、ちょうど 131071 バイトなら通る", "A", strings.Repeat("x", 131071-2), true},
		{"1 バイト超えると断る", "A", strings.Repeat("x", 131071-1), false},
		{"名前が長ければ、値の分が減る", strings.Repeat("A", 100), strings.Repeat("x", 131071-101), true},
		{"名前が長ければ、1 バイト超えで断る", strings.Repeat("A", 100), strings.Repeat("x", 131071-100), false},
		{"秘密の値も同じ上限", "A", strings.Repeat("x", 131071-1), false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			input.Env = []EnvInput{{Name: testCase.envKey, Value: plain(testCase.value), Secret: strings.HasPrefix(testCase.name, "秘密")}}
			_, err := NewSpec("spec", input, testLimits())
			if (err == nil) != testCase.valid {
				test.Errorf("通るかが %v のはずが %v でした", testCase.valid, err)
			}
			if !testCase.valid && !hasField(problemFields(err), "spec.env[0].value") {
				test.Errorf("spec.env[0].value で断られるはずが %v でした", err)
			}
		})
	}
}

// TestSpec_CommandItemLimit は、command と args を合わせて 1000 個までであることを確かめる。
func TestSpec_CommandItemLimit(test *testing.T) {
	items := func(count int) []string { return make([]string, count) }
	cases := []struct {
		name    string
		command []string
		args    []string
		valid   bool
	}{
		{"合わせて 1000 個なら通る", items(400), items(600), true},
		{"command だけで 1000 個なら通る", items(1000), nil, true},
		{"合わせて 1001 個なら断る", items(400), items(601), false},
		{"args だけで 1001 個なら断る", nil, items(1001), false},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			input := validSpecInput()
			input.Command, input.Args = testCase.command, testCase.args
			_, err := NewSpec("spec", input, testLimits())
			if (err == nil) != testCase.valid {
				test.Errorf("通るかが %v のはずが %v でした", testCase.valid, err)
			}
			if !testCase.valid && !hasField(problemFields(err), "spec.command") {
				test.Errorf("spec.command で断られるはずが %v でした", err)
			}
		})
	}
}

// TestSpec_RecordSlots は、暗号化の置き場所に、Workload の ID、版、種類、名前が入ることを確かめる。
func TestSpec_RecordSlots(test *testing.T) {
	fake := &fakeSealer{}
	if _, err := secretSpec(test).Record("workload-1", fake.Seal); err != nil {
		test.Fatal(err)
	}
	want := []secret.Slot{
		{WorkloadID: "workload-1", Version: 1, Kind: secret.SlotEnv, Name: "TOKEN"},
		{WorkloadID: "workload-1", Version: 1, Kind: secret.SlotFile, Name: "/etc/b"},
	}
	if len(fake.slots) != len(want) || fake.slots[0] != want[0] || fake.slots[1] != want[1] {
		test.Errorf("置き場所が %+v のはずが %+v でした", want, fake.slots)
	}
}
