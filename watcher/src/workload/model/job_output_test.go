package model

import (
	"strings"
	"testing"
	"time"
)

// TestJob_Output は、終了メッセージを保存できる形にすることを確かめる。
func TestJob_Output(test *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"そのまま", "sha256:abc", "sha256:abc"},
		{"NUL を除く", "a\x00b", "ab"},
		{"UTF-8 でないバイトを置き換える", "a\xffb", "a\uFFFDb"},
		{"上限ちょうど", strings.Repeat("a", 4096), strings.Repeat("a", 4096)},
		{"上限を超えたら、文字の切れ目で切る", strings.Repeat("a", 4095) + "あ", strings.Repeat("a", 4095)},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			got := jobOutput(testCase.raw)
			if got == nil || *got != testCase.want {
				test.Errorf("長さ %d のはずが %v", len(testCase.want), got)
			}
		})
	}
	if got := jobOutput(""); got != nil {
		test.Errorf("空なら nil のはずが %q", *got)
	}
}

// TestJob_OutputOfLastInstance は、成功した job の結果が、最後に終わった Instance のものになることを確かめる。
func TestJob_OutputOfLastInstance(test *testing.T) {
	now := time.Now()
	failedCode, succeededCode := 1, 0
	observation := JobObservation{Found: true, Complete: true, Instances: []InstanceObservation{
		{ExitCode: &succeededCode, ExitedAt: now, Message: "new"},
		{ExitCode: &failedCode, ExitedAt: now.Add(-time.Minute), Message: "old"},
	}}
	state, known := observation.Judge(Job{}, now)
	if !known || state.Output == nil || *state.Output != "new" {
		test.Errorf("new のはずが %v", state.Output)
	}
}

// TestJob_OutputOfSucceededOnly は、成功した job が、失敗した回の Instance の文字列を返さないことを確かめる。
func TestJob_OutputOfSucceededOnly(test *testing.T) {
	failedCode := 1
	observation := JobObservation{Found: true, Complete: true, Instances: []InstanceObservation{
		{ExitCode: &failedCode, ExitedAt: time.Now(), Message: "failed attempt"},
	}}
	state, _ := observation.Judge(Job{}, time.Now())
	if state.Output != nil {
		test.Errorf("nil のはずが %q", *state.Output)
	}
}
