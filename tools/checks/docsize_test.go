package main

import (
	"strings"
	"testing"
)

// TestCheckAlwaysReadSize_Limit は、読み込む文書も合わせて数え、上限を超えたときだけ指摘することを確かめる。
func TestCheckAlwaysReadSize_Limit(test *testing.T) {
	cases := []struct {
		name     string
		document string
		imported string
		want     int
	}{
		{name: "上限ちょうどは通る", document: strings.Repeat("あ", maxAlwaysRead)},
		{name: "1文字でも超えたら指摘する", document: strings.Repeat("あ", maxAlwaysRead+1), want: 1},
		{name: "読み込む文書も数える", document: "@dev-docs/rules.md\n", imported: strings.Repeat("あ", maxAlwaysRead), want: 1},
		{name: "指しているだけの文書は数えない", document: "`dev-docs/rules.md` を見る\n", imported: strings.Repeat("あ", maxAlwaysRead)},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := test.TempDir()
			writeFile(test, root, "CLAUDE.md", testCase.document)
			writeFile(test, root, "dev-docs/rules.md", testCase.imported)
			findings, err := checkAlwaysReadSize(root)
			if err != nil {
				test.Fatal(err)
			}
			if len(findings) != testCase.want {
				test.Errorf("指摘は %d 件のはずが %v でした", testCase.want, findings)
			}
		})
	}
}
