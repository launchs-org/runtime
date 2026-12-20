// checks は、golangci-lint では確かめられない決まり事(dev-docs/rules.md)を確かめる。
//
//   - 1文字の名前(変数、引数、戻り値、レシーバー、型引数、range の変数)を使っていないか。
//     golangci-lint の varnamelen は、使う範囲が短い名前を見逃す作りなので、ここで全部止める。
//   - ディレクトリの形(`internal/` を作らない、各サービスに Dockerfile、docs/、src/main.go がある)。
//   - カバレッジの下限(model と service のパッケージ。dev-docs/testing.md)。
//
// 使い方:
//
//	go run . rules <リポジトリの根>           1文字の名前とディレクトリの形
//	go test -cover ./... | go run . coverage  カバレッジの下限
//
// 決まりに合わないものがあれば、場所と理由を出して 1 で終わる。
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// services は、Dockerfile、docs/、src/main.go を持つサービス。サービスを足したらここにも足す。
var services = []string{"migrate", "runner", "reconciler", "watcher"}

// skippedDirs は、Go のコードを探さないディレクトリ。
var skippedDirs = map[string]bool{".git": true, ".tools": true, ".k3s": true, ".task": true, "node_modules": true}

// finding は、決まりに合わなかった1か所。
type finding struct {
	location string // ファイルと行
	message  string // 何が決まりに合わないか
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "使い方: checks rules <リポジトリの根> | checks coverage")
		os.Exit(2)
	}
	var findings []finding
	var err error
	switch os.Args[1] {
	case "rules":
		root := "."
		if len(os.Args) > 2 {
			root = os.Args[2]
		}
		findings, err = run(root)
	case "coverage":
		findings, err = checkCoverage(os.Stdin, minimumCoverage)
	default:
		err = fmt.Errorf("知らないコマンドです: %s", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "確かめられませんでした: %v\n", err)
		os.Exit(2)
	}
	if len(findings) == 0 {
		return
	}
	sort.Slice(findings, func(left, right int) bool { return findings[left].location < findings[right].location })
	for _, item := range findings {
		fmt.Fprintf(os.Stderr, "%s: %s\n", item.location, item.message)
	}
	fmt.Fprintf(os.Stderr, "決まりに合わないものが %d か所あります(dev-docs/rules.md、dev-docs/testing.md)\n", len(findings))
	os.Exit(1)
}

// run はリポジトリの根から、すべての決まりを確かめる。
func run(root string) ([]finding, error) {
	findings := checkLayout(root)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if skippedDirs[entry.Name()] {
				return filepath.SkipDir
			}
			if entry.Name() == "internal" {
				findings = append(findings, finding{location: path, message: "internal/ は作らない"})
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		found, err := checkShortNames(path)
		if err != nil {
			return err
		}
		findings = append(findings, found...)
		return nil
	})
	return findings, err
}

// checkLayout は、各サービスのディレクトリの形を確かめる。
func checkLayout(root string) []finding {
	var findings []finding
	for _, service := range services {
		for _, required := range []string{"Dockerfile", "docs", filepath.Join("src", "main.go")} {
			path := filepath.Join(root, service, required)
			if _, err := os.Stat(path); err != nil {
				findings = append(findings, finding{location: path, message: "サービスには Dockerfile、docs/、src/main.go を置く"})
			}
		}
	}
	return findings
}
