package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckShortNames は、1文字の名前を宣言のどの場所でも見つけ、長い名前と `_` は指摘しないことを確かめる。
func TestCheckShortNames(test *testing.T) {
	source := `package sample

import "testing"

type box[T any] struct{ v T }

type runner interface{ Run(x int) (e error) }

func (s box[T]) Get(n int) (r int) {
	for i, value := range []int{1} {
		_ = i + value
	}
	k := 1
	var m int
	switch typed := any(k).(type) {
	case int:
		_ = typed
	}
	fn := func(y int) {}
	fn(m)
	_ = n
	return
}

func TestSample(t *testing.T) {}

func ok(name string, _ int) (count int) { return len(name) }
`
	path := filepath.Join(test.TempDir(), "sample.go")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		test.Fatal(err)
	}
	findings, err := checkShortNames(path)
	if err != nil {
		test.Fatal(err)
	}
	var names []string
	for _, item := range findings {
		names = append(names, item.message)
	}
	joined := strings.Join(names, "\n")
	for _, want := range []string{
		`型引数 "T"`, `フィールド "v"`, `引数 "x"`, `戻り値 "e"`, `レシーバー "s"`, `引数 "n"`, `戻り値 "r"`,
		`range の変数 "i"`, `変数 "k"`, `変数 "m"`, `引数 "y"`, `引数 "t"`,
	} {
		if !strings.Contains(joined, want) {
			test.Errorf("%s を指摘するはずが、指摘がありません\n指摘:\n%s", want, joined)
		}
	}
	if len(findings) != 12 {
		test.Errorf("指摘は 12 か所のはずが %d か所でした\n%s", len(findings), joined)
	}
}

// TestCheckLayout は、internal/ と、サービスに要るファイルの不足を見つけることを確かめる。
func TestCheckLayout(test *testing.T) {
	root := test.TempDir()
	for _, service := range services {
		for _, dir := range []string{filepath.Join(service, "docs"), filepath.Join(service, "src")} {
			if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
				test.Fatal(err)
			}
		}
		for _, file := range []string{filepath.Join(service, "Dockerfile"), filepath.Join(service, "src", "main.go")} {
			if err := os.WriteFile(filepath.Join(root, file), []byte("package main\n"), 0o600); err != nil {
				test.Fatal(err)
			}
		}
	}
	findings, err := run(root)
	if err != nil {
		test.Fatal(err)
	}
	if len(findings) != 0 {
		test.Fatalf("決まりどおりの形なのに指摘がありました: %v", findings)
	}

	if err := os.MkdirAll(filepath.Join(root, "runner", "src", "internal"), 0o750); err != nil {
		test.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "watcher", "Dockerfile")); err != nil {
		test.Fatal(err)
	}
	findings, err = run(root)
	if err != nil {
		test.Fatal(err)
	}
	if len(findings) != 2 {
		test.Fatalf("internal/ と Dockerfile の不足の 2 か所のはずが %d か所でした: %v", len(findings), findings)
	}
}
