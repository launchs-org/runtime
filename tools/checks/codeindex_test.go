package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCodeIndex_Write は、型、関数、メソッドが、コメントの最初の文つきで載り、テストのファイルは載らないことを確かめる。
func TestCodeIndex_Write(test *testing.T) {
	root := test.TempDir()
	files := map[string]string{
		"demo/src/a.go": "// Package main は、見本。\npackage main\n\n// Foo は、型 a|b(見本。例)を表す。\n// なぜなら。\ntype Foo struct{}\n\n" +
			"// Run は動かす。\nfunc (foo *Foo) Run() {}\n\n// Reader は読む側。\ntype Reader interface{}\n\n// help は助ける\nfunc help() {}\n",
		"demo/src/a_test.go":        "package main\n\nfunc hidden() {}\n",
		"shared/doc.go":             "// Package shared は、共通。\npackage shared\n",
		"tools/checks/unrelated.go": "package main\n",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			test.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			test.Fatal(err)
		}
	}
	if err := writeCodeIndex(root, []string{"demo"}, time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)); err != nil {
		test.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(root, codeIndexDir, "demo.md")) //nolint:gosec // テストが作ったファイル
	if err != nil {
		test.Fatal(err)
	}
	document := string(content)
	for _, want := range []string{
		"最終更新: 2026-12-22 09:00 UTC", "- [demo/src](#demosrc)", "## demo/src\n\n見本\n", "### [a.go](../../../demo/src/a.go)",
		`| ` + "`Foo`" + ` | 構造体 | 型 a\|b(見本。例)を表す |`, "| `Foo.Run` | メソッド | 動かす |",
		"| `Reader` | interface | 読む側 |", "| `help` | 関数 | 助ける |",
	} {
		if !strings.Contains(document, want) {
			test.Errorf("%q が入るはずが、ありません:\n%s", want, document)
		}
	}
	if strings.Contains(document, "hidden") {
		test.Error("テストのファイルの関数は載らないはずです")
	}
	index, err := os.ReadFile(filepath.Join(root, codeIndexDir, "README.md")) //nolint:gosec // テストが作ったファイル
	if err != nil || !strings.Contains(string(index), "| [demo](demo.md) | `demo/` | 1 | 4 |") {
		test.Errorf("目次に、ファイル 1、型と関数 4 が載るはずが %v:\n%s", err, index)
	}
}

// TestWriteDocument_Updated は、更新日時が、中身が変わったときだけ変わることを確かめる。
func TestWriteDocument_Updated(test *testing.T) {
	path := filepath.Join(test.TempDir(), "a.md")
	start := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		content string
		now     time.Time
		want    string
	}{
		{"初めて書く", "最終更新: -\n中身1\n", start, "最終更新: 2026-12-22 09:00 UTC\n中身1\n"},
		{"中身が同じなら、日時は前のまま", "最終更新: -\n中身1\n", start.Add(time.Hour), "最終更新: 2026-12-22 09:00 UTC\n中身1\n"},
		{"中身が変われば、日時も変わる", "最終更新: -\n中身2\n", start.Add(time.Hour), "最終更新: 2026-12-22 10:00 UTC\n中身2\n"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if err := writeDocument(path, testCase.content, testCase.now); err != nil {
				test.Fatal(err)
			}
			got, err := os.ReadFile(path) //nolint:gosec // テストが作ったファイル
			if err != nil || string(got) != testCase.want {
				test.Errorf("%q のはずが %q、%v でした", testCase.want, got, err)
			}
		})
	}
}
