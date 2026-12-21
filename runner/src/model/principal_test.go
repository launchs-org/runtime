package model

import (
	"strings"
	"testing"
)

func TestPaaSKey_New(test *testing.T) {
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
			_, err := NewPaaSKey(testCase.value)
			if (err != nil) != testCase.wantErr {
				test.Fatalf("エラーの有無が違います: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), testCase.value) && testCase.value != "" {
				test.Error("エラーに鍵の中身が入っています")
			}
		})
	}
}

func TestPaaSKey_Matches(test *testing.T) {
	key, err := NewPaaSKey(strings.Repeat("k", 40))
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

func TestPrincipal_NewPaaSPrincipal(test *testing.T) {
	principal := NewPaaSPrincipal()
	if !principal.IsPaaS() {
		test.Error("PaaS の呼び出し元のはずが、PaaS ではありません")
	}
	if (Principal{}).IsPaaS() {
		test.Error("何も設定していない呼び出し元が PaaS になっています")
	}
}
