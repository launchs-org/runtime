package main

import (
	"strings"
	"testing"
)

// TestCheckDocReferences_Paths は、実在する経路とサービスの中の相対の経路は通し、無い経路と、ひな形は扱いを分けることを確かめる。
func TestCheckDocReferences_Paths(test *testing.T) {
	cases := []struct {
		name     string
		document string
		wantPart string
	}{
		{name: "実在する経路は通る", document: "`dev-docs/real.md` を見る"},
		{name: "サービスの中の相対の経路は通る", document: "各サービスの `src/main.go`"},
		{name: "ひな形の経路は見ない", document: "`dev-docs/specs/<番号>-<名前>.md`"},
		{name: "ファイルの経路でないものは見ない", document: "`task check` と `internal/` を使う"},
		{name: "無い経路は指摘する", document: "`dev-docs/gone.md` を見る", wantPart: "dev-docs/gone.md が無い"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := test.TempDir()
			writeFile(test, root, "CLAUDE.md", testCase.document+"\n")
			writeFile(test, root, "dev-docs/real.md", "実在\n")
			writeFile(test, root, "alpha/src/main.go", "package main\n")
			findings, err := checkDocReferences(root, []string{"alpha"})
			if err != nil {
				test.Fatal(err)
			}
			if testCase.wantPart == "" {
				if len(findings) != 0 {
					test.Fatalf("指摘は無いはずが %v でした", findings)
				}
				return
			}
			if len(findings) != 1 || !strings.Contains(findings[0].message, testCase.wantPart) {
				test.Fatalf("%q を含む指摘が1つのはずが %v でした", testCase.wantPart, findings)
			}
		})
	}
}
