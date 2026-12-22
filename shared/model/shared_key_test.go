package model

import (
	"strings"
	"testing"
)

func TestSharedKey_New(test *testing.T) {
	cases := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "32 文字なら作れる", value: strings.Repeat("a", 32)},
		{name: "31 文字なら断る", value: strings.Repeat("a", 31), wantErr: true},
		{name: "空なら断る", value: "", wantErr: true},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewSharedKey("KEY_NAME", testCase.value)
			if (err != nil) != testCase.wantErr {
				test.Fatalf("エラーの有無が違います: %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), "KEY_NAME") {
				test.Error("エラーに環境変数の名前が入っていません")
			}
			if err != nil && testCase.value != "" && strings.Contains(err.Error(), testCase.value) {
				test.Error("エラーに鍵の中身が入っています")
			}
		})
	}
}

func TestSharedKey_Matches(test *testing.T) {
	key, err := NewSharedKey("KEY_NAME", strings.Repeat("k", 40))
	if err != nil {
		test.Fatal(err)
	}
	if !key.Matches(strings.Repeat("k", 40)) {
		test.Error("同じ鍵なのに合いません")
	}
	for _, token := range []string{"", strings.Repeat("k", 39), strings.Repeat("k", 41), strings.Repeat("x", 40)} {
		if key.Matches(token) {
			test.Errorf("違う鍵 %q が合ってしまいました", token)
		}
	}
}
