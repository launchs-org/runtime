package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// codeIndexDir は、関数の一覧の文書を置くディレクトリ(リポジトリの根から)。
const codeIndexDir = "dev-docs/guide/code"

// codeIndexNotice は、作った文書の先頭に付ける注意。手で直しても、次に作ったときに消えるため。
const codeIndexNotice = "<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->\n\n"

// indexGroup は、1つの文書にまとめるコードの範囲。
type indexGroup struct {
	name string // 文書のファイル名と見出し
	root string // コードのディレクトリ(リポジトリの根から)
}

// indexEntry は、一覧の1行(型か関数)。
type indexEntry struct {
	name    string
	kind    string
	summary string
}

// writeCodeIndex は、サービスごとの関数の一覧と、その目次を作る。
// 手で書いた一覧はすぐ古くなるので、必ず付いているコメント(checkSource が確かめる)から作る。
func writeCodeIndex(root string, services []string, now time.Time) error {
	groups := make([]indexGroup, 0, len(services)+2)
	for _, service := range services {
		groups = append(groups, indexGroup{name: service, root: service})
	}
	groups = append(groups, indexGroup{name: "shared", root: "shared"}, indexGroup{name: "tools", root: "tools/checks"})
	if err := os.MkdirAll(filepath.Join(root, codeIndexDir), 0o750); err != nil {
		return fmt.Errorf("一覧のディレクトリの作成: %w", err)
	}
	contents := codeIndexNotice + "# コードの索引\n\n最終更新: -\n\nどのファイルに、どの型と関数があり、何をするか。テストのコードは載せない。\n\n[← 開発ガイドの目次](../README.md)\n\n| 文書 | 範囲 | ファイル | 型と関数 |\n|---|---|---|---|\n"
	for _, group := range groups {
		document, files, entries, err := renderGroup(root, group)
		if err != nil {
			return err
		}
		if err := writeDocument(filepath.Join(root, codeIndexDir, group.name+".md"), document, now); err != nil {
			return err
		}
		contents += fmt.Sprintf("| [%s](%s.md) | `%s/` | %d | %d |\n", group.name, group.name, group.root, files, entries)
	}
	return writeDocument(filepath.Join(root, codeIndexDir, "README.md"), contents, now)
}

// updatedPattern は、文書の更新日時の行。
var updatedPattern = regexp.MustCompile(`(?m)^最終更新: .*$`)

// writeDocument は、文書を1つ、更新日時を付けて書く。
// 日時のほかに変わった所が無ければ書かない(作り直すたびに日時だけが変わると、いつ中身が変わったか分からなくなるため)。
func writeDocument(path, content string, now time.Time) error {
	content = updatedPattern.ReplaceAllString(content, "最終更新: "+now.Format("2006-01-02 15:04 MST"))
	previous, err := os.ReadFile(path) //nolint:gosec // path は codeIndexDir の下の、決まった名前のファイル
	if err == nil && updatedPattern.ReplaceAllString(string(previous), "") == updatedPattern.ReplaceAllString(content, "") {
		return nil
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return fmt.Errorf("%s の書き込み: %w", path, err)
	}
	return nil
}

// goSources は、ディレクトリの下の、テストでない Go のファイルを、ディレクトリごとにまとめて返す(リポジトリの根からの経路)。
// 歩いた順のままだと、下のディレクトリの前と後にファイルがあるとき、同じディレクトリの見出しが2回出るため。
func goSources(root, directory string) ([]string, error) {
	var sources []string
	err := filepath.WalkDir(filepath.Join(root, directory), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		relative, err := filepath.Rel(root, path)
		sources = append(sources, filepath.ToSlash(relative))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("%s の Go のファイルの検索: %w", directory, err)
	}
	sort.SliceStable(sources, func(left, right int) bool { return filepath.Dir(sources[left]) < filepath.Dir(sources[right]) })
	return sources, nil
}

// renderGroup は、1つの範囲の文書を組み立て、文書、ファイルの数、型と関数の数を返す。
func renderGroup(root string, group indexGroup) (string, int, int, error) {
	sources, err := goSources(root, group.root)
	if err != nil {
		return "", 0, 0, err
	}
	var contents, body strings.Builder
	count, previous := 0, ""
	for _, source := range sources {
		entries, err := fileEntries(filepath.Join(root, source))
		if err != nil {
			return "", 0, 0, err
		}
		if directory := filepath.ToSlash(filepath.Dir(source)); directory != previous {
			previous = directory
			fmt.Fprintf(&contents, "- [%s](#%s)\n", directory, headingAnchor(directory))
			fmt.Fprintf(&body, "\n## %s\n\n%s\n", directory, packageSummary(filepath.Join(root, directory)))
		}
		count += len(entries)
		fmt.Fprintf(&body, "\n### [%s](../../../%s)\n\n%s", filepath.Base(source), source, renderEntries(entries))
	}
	header := codeIndexNotice + "# " + group.name + " のコード\n\n最終更新: -\n\n[← コードの索引](README.md)\n\n"
	return header + contents.String() + body.String(), len(sources), count, nil
}

// renderEntries は、1つのファイルの型と関数を表にする。
func renderEntries(entries []indexEntry) string {
	if len(entries) == 0 {
		return "型と関数は無い(定数、変数、パッケージの説明だけ)。\n"
	}
	table := "| 名前 | 種類 | 何をするか |\n|---|---|---|\n"
	for _, entry := range entries {
		table += fmt.Sprintf("| `%s` | %s | %s |\n", entry.name, entry.kind, entry.summary)
	}
	return table
}

// fileEntries は、1つのファイルの型と関数を、書かれた順に返す。
func fileEntries(path string) ([]indexEntry, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("%s の読み取り: %w", path, err)
	}
	var entries []indexEntry
	for _, declaration := range file.Decls {
		switch typed := declaration.(type) {
		case *ast.FuncDecl:
			name, kind := typed.Name.Name, "関数"
			if typed.Recv != nil && len(typed.Recv.List) > 0 {
				name, kind = receiverName(typed.Recv.List[0].Type)+"."+name, "メソッド"
			}
			entries = append(entries, indexEntry{name: name, kind: kind, summary: summarize(typed.Doc, typed.Name.Name)})
		case *ast.GenDecl:
			entries = append(entries, typeEntries(typed)...)
		}
	}
	return entries, nil
}

// typeEntries は、宣言の中の型を返す(定数、変数、import は載せない)。
func typeEntries(declaration *ast.GenDecl) []indexEntry {
	var entries []indexEntry
	for _, spec := range declaration.Specs {
		typed, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		kind := "型"
		switch typed.Type.(type) {
		case *ast.StructType:
			kind = "構造体"
		case *ast.InterfaceType:
			kind = "interface"
		}
		doc := typed.Doc
		if doc == nil {
			doc = declaration.Doc
		}
		entries = append(entries, indexEntry{name: typed.Name.Name, kind: kind, summary: summarize(doc, typed.Name.Name)})
	}
	return entries
}

// receiverName は、レシーバーの型の名前を返す(ポインターと型引数は除く)。
func receiverName(expression ast.Expr) string {
	switch typed := expression.(type) {
	case *ast.StarExpr:
		return receiverName(typed.X)
	case *ast.IndexExpr:
		return receiverName(typed.X)
	case *ast.Ident:
		return typed.Name
	default:
		return "?"
	}
}

// packageSummary は、ディレクトリのパッケージの説明の、最初の文を返す。無ければ空。
func packageSummary(directory string) string {
	paths, err := filepath.Glob(filepath.Join(directory, "*.go"))
	if err != nil {
		return ""
	}
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.PackageClauseOnly)
		if err == nil && file.Doc != nil && !strings.HasSuffix(path, "_test.go") {
			return summarize(file.Doc, "Package "+file.Name.Name)
		}
	}
	return ""
}

// summarize は、コメントの最初の文を、表に入る1行にする。先頭の名前(「Foo は、」)は、表の名前の列と重なるので除く。
func summarize(doc *ast.CommentGroup, name string) string {
	text := strings.TrimSpace(doc.Text())
	text, _, _ = strings.Cut(text, "\n\n")
	text = strings.ReplaceAll(text, "\n", "")
	text = firstSentence(text)
	for _, prefix := range []string{name + " は、", name + " は"} {
		if rest, found := strings.CutPrefix(text, prefix); found {
			text = strings.TrimSpace(rest)
			break
		}
	}
	return strings.NewReplacer("|", "\\|", "<", "&lt;", ">", "&gt;").Replace(text)
}

// firstSentence は、最初の「。」までを返す。括弧の中の「。」では切らない(文の途中で切れるのを避けるため)。
func firstSentence(text string) string {
	depth := 0
	for index, char := range text {
		switch char {
		case '(', '「', '\uFF08':
			depth++
		case ')', '」', '\uFF09':
			depth--
		case '。':
			if depth <= 0 {
				return text[:index]
			}
		}
	}
	return text
}

// anchorRemoved は、GitHub が見出しのアンカーを作るときに除く文字。
var anchorRemoved = regexp.MustCompile(`[^\p{L}\p{N}_ -]`)

// headingAnchor は、GitHub が見出しに付けるアンカーを返す。
func headingAnchor(heading string) string {
	return strings.ReplaceAll(anchorRemoved.ReplaceAllString(strings.ToLower(heading), ""), " ", "-")
}
