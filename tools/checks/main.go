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
	"time"
)

// isSkippedDir は、Go のコードを探さないディレクトリかを返す。
func isSkippedDir(name string) bool {
	switch name {
	case ".git", ".tools", ".k3s", ".task", "node_modules":
		return true
	default:
		return false
	}
}

// finding は、決まりに合わなかった1か所。
type finding struct {
	location string // ファイルと行
	message  string // 何が決まりに合わないか
}

// main は、引数のコマンド(rules、coverage、codeindex)を動かし、指摘があれば場所と理由を出して 1 で終わる。
func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "使い方: checks rules <リポジトリの根> | checks coverage | checks codeindex <リポジトリの根>")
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
	case "codeindex":
		root := "."
		if len(os.Args) > 2 {
			root = os.Args[2]
		}
		var services []string
		if services, err = readServices(root); err == nil {
			err = writeCodeIndex(root, services, time.Now())
		}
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
	services, err := readServices(root)
	if err != nil {
		return nil, err
	}
	findings := checkLayout(root, services)
	findings = append(findings, checkRegistrations(root, services)...)
	findings = append(findings, checkDockerfiles(root, services)...)
	columnFindings, err := checkColumnWriters(root, services)
	if err != nil {
		return nil, err
	}
	findings = append(findings, columnFindings...)
	referenceFindings, err := checkDocReferences(root, services)
	if err != nil {
		return nil, err
	}
	findings = append(findings, referenceFindings...)
	fileFindings, err := checkSingleFiles(root)
	if err != nil {
		return nil, err
	}
	findings = append(findings, fileFindings...)
	packages := newPackageComments()
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if isSkippedDir(entry.Name()) {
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
		if found, err = checkFeatureImports(root, path, services); err != nil {
			return err
		}
		findings = append(findings, found...)
		source, err := checkSource(path, packages)
		if err != nil {
			return err
		}
		findings = append(findings, source...)
		return nil
	})
	findings = append(findings, packages.findings()...)
	return findings, err
}

// checkSingleFiles は、決まったファイルだけを読む確認(毎回読む文書の大きさ、seccomp のプロファイル)をまとめて行う。
func checkSingleFiles(root string) ([]finding, error) {
	sizeFindings, err := checkAlwaysReadSize(root)
	if err != nil {
		return nil, err
	}
	seccompFindings, err := checkSeccomp(root)
	if err != nil {
		return nil, err
	}
	return append(sizeFindings, seccompFindings...), nil
}
