package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// maxFileLines は、テスト以外のファイルの行数の上限。超えたら操作ごとに分ける(dev-docs/conventions.md)。
	maxFileLines = 300
	// maxTestFileLines は、テストのファイルの行数の上限。表で回すテストは長くなりやすいので緩める。
	maxTestFileLines = 500
)

// isLayerPackage は、公開する関数をコンストラクタ(New...)だけにする層のパッケージ名かを返す。
// 層を関数の置き場にせず、構造体とメソッドで作るため(dev-docs/conventions.md の「層の形」)。
func isLayerPackage(name string) bool {
	switch name {
	case "controller", "service", "repository", "cluster":
		return true
	default:
		return false
	}
}

// testNamePattern は、テストの名前の形。Test<型>_<メソッドか場面>(例: TestWorkloadService_Scale)。
var testNamePattern = regexp.MustCompile(`^Test[A-Z][A-Za-z0-9]*_[A-Za-z0-9]+$`)

// packageComments は、パッケージごとに、パッケージのコメントがあるかを覚える。
// パッケージのコメントは1つのファイルにあればよいので、ディレクトリ全体を見てから判断する。
type packageComments struct {
	hasDoc   map[string]bool   // ディレクトリ -> パッケージのコメントがある
	firstGo  map[string]string // ディレクトリ -> 最初に見つけたファイル(指摘の場所にする)
	skipped  map[string]bool   // ディレクトリ -> 生成コードだけなどで、確かめない
	testOnly map[string]bool   // ディレクトリ -> テストのファイルしか無い
}

// newPackageComments は、空の packageComments を作る。
func newPackageComments() *packageComments {
	return &packageComments{
		hasDoc: map[string]bool{}, firstGo: map[string]string{}, skipped: map[string]bool{}, testOnly: map[string]bool{},
	}
}

// findings は、パッケージのコメントが無いディレクトリを指摘にする。
func (packages *packageComments) findings() []finding {
	var findings []finding
	for dir, first := range packages.firstGo {
		if packages.hasDoc[dir] || packages.skipped[dir] || packages.testOnly[dir] {
			continue
		}
		findings = append(findings, finding{location: first, message: "パッケージのコメント(// Package xxx は ...)が無い。どれか1つのファイルに書く"})
	}
	return findings
}

// checkSource は、1つの Go のファイルで、コメント、行数、層の公開関数、テストの名前、DB のテストのタグを確かめる。
// パッケージのコメントは、見つけたかどうかだけ packages に残す。
func checkSource(path string, packages *packageComments) ([]finding, error) {
	// path は、このツールが自分でディレクトリを歩いて見つけたファイル(外から渡されない)
	content, err := os.ReadFile(path) //nolint:gosec // 上のとおり、入力は自分で見つけたパスだけ
	if err != nil {
		return nil, fmt.Errorf("%s を読めません: %w", path, err)
	}
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, content, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("%s を読めません: %w", path, err)
	}
	isTest := strings.HasSuffix(path, "_test.go")
	generated := isGenerated(file)
	packages.record(filepath.Dir(path), path, file, isTest, generated)
	if generated {
		return nil, nil
	}

	findings := checkFileLength(fileSet, file, content, isTest)
	if isTest {
		return append(findings, checkTestFile(file, fileSet, content)...), nil
	}
	return append(findings, checkDeclarations(file, fileSet, isLayerPackage(filepath.Base(filepath.Dir(path))))...), nil
}

// record は、1つのファイルを見て、ディレクトリのパッケージのコメントの状況を覚える。
func (packages *packageComments) record(dir, path string, file *ast.File, isTest, generated bool) {
	if isTest {
		// テストのファイルだけのディレクトリは、パッケージのコメントを求めない
		if _, seen := packages.firstGo[dir]; !seen {
			packages.testOnly[dir] = true
		}
		return
	}
	delete(packages.testOnly, dir)
	if _, seen := packages.firstGo[dir]; !seen {
		packages.firstGo[dir] = path
	}
	if file.Doc != nil {
		packages.hasDoc[dir] = true
	}
	if generated {
		packages.skipped[dir] = true
	}
}

// checkFileLength は、ファイルの行数が上限を超えていないかを確かめる。
func checkFileLength(fileSet *token.FileSet, file *ast.File, content []byte, isTest bool) []finding {
	lines := strings.Count(string(content), "\n")
	position := fileSet.Position(file.Package).String()
	if isTest && lines > maxTestFileLines {
		return []finding{{location: position, message: fmt.Sprintf("テストのファイルが %d 行ある(上限 %d 行)。分ける", lines, maxTestFileLines)}}
	}
	if !isTest && lines > maxFileLines {
		return []finding{{location: position, message: fmt.Sprintf("ファイルが %d 行ある(上限 %d 行)。操作ごとに分ける", lines, maxFileLines)}}
	}
	return nil
}

// checkDeclarations は、型と関数のコメントと、層のパッケージの公開関数を確かめる。
func checkDeclarations(file *ast.File, fileSet *token.FileSet, layer bool) []finding {
	var findings []finding
	add := func(pos token.Pos, message string) {
		findings = append(findings, finding{location: fileSet.Position(pos).String(), message: message})
	}
	for _, declaration := range file.Decls {
		switch typed := declaration.(type) {
		case *ast.FuncDecl:
			checkComment(typed.Doc, typed.Name.Name, typed.Pos(), "関数", add)
			if layer && typed.Recv == nil && typed.Name.IsExported() && !strings.HasPrefix(typed.Name.Name, "New") {
				add(typed.Pos(), fmt.Sprintf("公開関数 %s は New... だけにする。振る舞いは構造体のメソッドにし、補助は非公開にする", typed.Name.Name))
			}
		case *ast.GenDecl:
			checkTypeComments(typed, add)
		}
	}
	return findings
}

// checkTypeComments は、型の宣言のコメントを確かめる(type ( ... ) のまとまりも見る)。
func checkTypeComments(declaration *ast.GenDecl, add func(token.Pos, string)) {
	if declaration.Tok != token.TYPE {
		return
	}
	for _, spec := range declaration.Specs {
		typeSpec, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		doc := typeSpec.Doc
		if doc == nil && len(declaration.Specs) == 1 {
			doc = declaration.Doc
		}
		checkComment(doc, typeSpec.Name.Name, typeSpec.Pos(), "型", add)
	}
}

// checkComment は、コメントがあり、名前で始まっていることを確かめる(godoc の形)。
func checkComment(doc *ast.CommentGroup, name string, pos token.Pos, kind string, add func(token.Pos, string)) {
	if doc == nil {
		add(pos, fmt.Sprintf("%s %s にコメントが無い。名前から始めて、何をするかとなぜそうするかを書く", kind, name))
		return
	}
	if !strings.HasPrefix(doc.Text(), name) {
		add(pos, fmt.Sprintf("%s %s のコメントは、名前(%s)から始める", kind, name, name))
	}
}

// checkTestFile は、テストの名前と、DB のテストの build タグを確かめる。
func checkTestFile(file *ast.File, fileSet *token.FileSet, content []byte) []finding {
	var findings []finding
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Recv != nil || !strings.HasPrefix(function.Name.Name, "Test") || function.Name.Name == "TestMain" {
			continue
		}
		if !testNamePattern.MatchString(function.Name.Name) {
			findings = append(findings, finding{
				location: fileSet.Position(function.Pos()).String(),
				message:  fmt.Sprintf("テスト %s の名前は Test<型>_<メソッドか場面>(例: TestWorkloadService_Scale)にする", function.Name.Name),
			})
		}
	}
	if usesTestDatabase(file) && !hasBuildTag(content, "dbtest") {
		findings = append(findings, finding{
			location: fileSet.Position(file.Package).String(),
			message:  "DB を使うテスト(testdb を import している)には //go:build dbtest を付ける。Docker の test ステージで DB を使わずに動かすため",
		})
	}
	return findings
}

// usesTestDatabase は、使い捨てのデータベース(testdb)を import しているファイルかを返す。
func usesTestDatabase(file *ast.File) bool {
	for _, spec := range file.Imports {
		if strings.HasSuffix(strings.Trim(spec.Path.Value, `"`), "/testdb") {
			return true
		}
	}
	return false
}

// hasBuildTag は、ファイルの先頭の //go:build 行に、タグが入っているかを返す。
func hasBuildTag(content []byte, tag string) bool {
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return false
		}
		if strings.HasPrefix(line, "//go:build") && strings.Contains(line, tag) {
			return true
		}
	}
	return false
}

// isGenerated は、生成されたコード(Code generated ... DO NOT EDIT.)かを返す。
func isGenerated(file *ast.File) bool {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if strings.HasPrefix(comment.Text, "// Code generated") && strings.HasSuffix(comment.Text, "DO NOT EDIT.") {
				return true
			}
		}
	}
	return false
}
