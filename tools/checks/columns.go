package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// columnWriters は、テーブルごとの、列を書いてよいサービスの一覧(dev-docs/database.md の「書く」の列)。
type columnWriters map[string]map[string]map[string]bool // テーブル -> 列 -> サービス

var (
	// tableHeadingPattern は database.md のテーブルの見出し(### tenants)。
	tableHeadingPattern = regexp.MustCompile("^### `?([a-z_]+)`?$")
	// backtickPattern は、セルの中のバッククォートで囲んだ名前。
	backtickPattern = regexp.MustCompile("`([a-z_]+)`")
	// wordPattern は、セルの中の単語。サービスの名前を拾うのに使う。
	wordPattern = regexp.MustCompile("[a-z]+")
)

// readColumnWriters は database.md の表から、列ごとに書いてよいサービスを読む。
// 「書く」の列が無い表(logs など)は、読まない。
func readColumnWriters(root string, services []string) (columnWriters, error) {
	content, err := os.ReadFile(filepath.Join(root, "dev-docs", "database.md")) //nolint:gosec // root はコマンドの引数で、固定のファイル名を足しただけ
	if err != nil {
		return nil, fmt.Errorf("database.md の読み込み: %w", err)
	}
	known := map[string]bool{}
	for _, service := range services {
		known[service] = true
	}
	writers := columnWriters{}
	table := ""
	writerIndex := -1
	for _, line := range strings.Split(string(content), "\n") {
		if match := tableHeadingPattern.FindStringSubmatch(line); match != nil {
			table, writerIndex = match[1], -1
			continue
		}
		if !strings.HasPrefix(line, "|") || table == "" {
			continue
		}
		cells := splitRow(line)
		if index := indexOf(cells, "書く"); index >= 0 {
			writerIndex = index
			continue
		}
		if writerIndex < 0 || len(cells) <= writerIndex {
			continue
		}
		recordWriters(writers, table, cells[0], cells[writerIndex], known)
	}
	return writers, nil
}

// splitRow は、表の1行をセルに分ける。
func splitRow(line string) []string {
	cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
	for index := range cells {
		cells[index] = strings.TrimSpace(cells[index])
	}
	return cells
}

// indexOf は、items の中の target の位置を返す。無ければ -1。
func indexOf(items []string, target string) int {
	for index, item := range items {
		if item == target {
			return index
		}
	}
	return -1
}

// recordWriters は、1行分(「`a` / `b`」のように複数の列を持つこともある)の書くサービスを記録する。
func recordWriters(writers columnWriters, table, columnCell, writerCell string, known map[string]bool) {
	for _, match := range backtickPattern.FindAllStringSubmatch(columnCell, -1) {
		if writers[table] == nil {
			writers[table] = map[string]map[string]bool{}
		}
		if writers[table][match[1]] == nil {
			writers[table][match[1]] = map[string]bool{}
		}
		for _, word := range wordPattern.FindAllString(writerCell, -1) {
			if known[word] {
				writers[table][match[1]][word] = true
			}
		}
	}
}

// checkColumnWriters は、各サービスの repository にある、テーブルの行の構造体(TableName メソッドを持つもの)が、
// そのサービスが書いてよい列だけを持つかを確かめる。同じ列を2つのサービスが書いて競合しないようにするため。
func checkColumnWriters(root string, services []string) ([]finding, error) {
	writers, err := readColumnWriters(root, services)
	if err != nil {
		return nil, err
	}
	var findings []finding
	for _, service := range services {
		files, err := filepath.Glob(filepath.Join(root, service, "src", "repository", "*.go"))
		if err != nil {
			return nil, fmt.Errorf("repository の検索: %w", err)
		}
		// 機能ごとに分けたもの(src/volume/repository など)
		featureFiles, err := filepath.Glob(filepath.Join(root, service, "src", "*", "repository", "*.go"))
		if err != nil {
			return nil, fmt.Errorf("機能の repository の検索: %w", err)
		}
		files = append(files, featureFiles...)
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			found, err := checkRowStructs(path, service, writers)
			if err != nil {
				return nil, err
			}
			findings = append(findings, found...)
		}
	}
	return findings, nil
}

// checkRowStructs は1つのファイルの、行の構造体の列を確かめる。
func checkRowStructs(path, service string, writers columnWriters) ([]finding, error) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("%s の解析: %w", path, err)
	}
	tables := tableNames(file)
	var findings []finding
	for _, declaration := range file.Decls {
		general, ok := declaration.(*ast.GenDecl)
		if !ok || general.Tok != token.TYPE {
			continue
		}
		for _, spec := range general.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			table, hasTable := tables[typeSpec.Name.Name]
			if !ok || !hasTable {
				continue
			}
			for _, field := range structType.Fields.List {
				findings = append(findings, checkRowField(fileSet, field, service, table, writers)...)
			}
		}
	}
	return findings, nil
}

// checkRowField は、行の構造体の1つのフィールドが、書いてよい列かを確かめる。
func checkRowField(fileSet *token.FileSet, field *ast.Field, service, table string, writers columnWriters) []finding {
	var findings []finding
	for _, name := range field.Names {
		column := columnName(name.Name, field.Tag)
		if column == "" {
			continue
		}
		allowed := writers[table][column][service]
		if allowed {
			continue
		}
		message := fmt.Sprintf("%s は %s テーブルの %s 列を書けない(dev-docs/database.md の「書く」に無い)。自分が書く列だけを持つ構造体にする", service, table, column)
		if _, known := writers[table][column]; !known {
			message = fmt.Sprintf("%s テーブルに %s 列が無い(dev-docs/database.md にも書く)", table, column)
		}
		findings = append(findings, finding{location: fileSet.Position(name.Pos()).String(), message: message})
	}
	return findings
}

// tableNames は、TableName() が文字列を返す型を探し、型の名前からテーブルの名前への対応を返す。
func tableNames(file *ast.File) map[string]string {
	tables := map[string]string{}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "TableName" || function.Recv == nil || function.Body == nil {
			continue
		}
		typeName := receiverTypeName(function.Recv.List[0].Type)
		for _, statement := range function.Body.List {
			result, ok := statement.(*ast.ReturnStmt)
			if !ok || len(result.Results) != 1 {
				continue
			}
			if literal, ok := result.Results[0].(*ast.BasicLit); ok && literal.Kind == token.STRING {
				if value, err := strconv.Unquote(literal.Value); err == nil {
					tables[typeName] = value
				}
			}
		}
	}
	return tables
}

// receiverTypeName は、メソッドのレシーバーの型の名前(ポインターは外す)を返す。
func receiverTypeName(expression ast.Expr) string {
	if star, ok := expression.(*ast.StarExpr); ok {
		expression = star.X
	}
	if identifier, ok := expression.(*ast.Ident); ok {
		return identifier.Name
	}
	return ""
}

var (
	gormColumnPattern = regexp.MustCompile(`column:([a-z_0-9]+)`)
	upperPattern      = regexp.MustCompile(`([a-z0-9])([A-Z])`)
)

// columnName は、フィールドが対応する列の名前を返す。`gorm:"-"` なら空(DB の列ではない)。
// タグに column: があればそれを、無ければフィールド名をスネークケースにしたもの(GORM の既定)を使う。
func columnName(fieldName string, tag *ast.BasicLit) string {
	if tag != nil {
		raw, err := strconv.Unquote(tag.Value)
		if err == nil {
			value := reflectTag(raw, "gorm")
			if value == "-" {
				return ""
			}
			if match := gormColumnPattern.FindStringSubmatch(value); match != nil {
				return match[1]
			}
		}
	}
	return strings.ToLower(upperPattern.ReplaceAllString(fieldName, "${1}_${2}"))
}

// reflectTag は、構造体のタグから key の値を取り出す(reflect.StructTag の Get と同じ)。
func reflectTag(tag, key string) string {
	for _, part := range strings.Split(tag, " ") {
		if strings.HasPrefix(part, key+`:"`) {
			return strings.TrimSuffix(strings.TrimPrefix(part, key+`:"`), `"`)
		}
	}
	return ""
}
