package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
)

// nameChecker は、1つの Go のファイルで、1文字の名前の宣言を集める。
type nameChecker struct {
	fileSet  *token.FileSet
	findings []finding
}

// checkShortNames は、1つの Go のファイルで、1文字の名前を宣言しているところを探す。
// 使う側ではなく宣言だけを見る(同じ名前を何度も指摘しないため)。`_` は名前ではないので除く。
func checkShortNames(path string) ([]finding, error) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("%s を読めません: %w", path, err)
	}
	checker := &nameChecker{fileSet: fileSet}
	ast.Inspect(file, func(node ast.Node) bool {
		checker.visit(node)
		return true
	})
	return checker.findings, nil
}

// report は、名前が1文字なら指摘に足す。
func (checker *nameChecker) report(ident *ast.Ident, kind string) {
	if ident == nil || ident.Name == "_" || len([]rune(ident.Name)) > 1 {
		return
	}
	checker.findings = append(checker.findings, finding{
		location: checker.fileSet.Position(ident.Pos()).String(),
		message:  fmt.Sprintf("%s %q は1文字の名前(何を表すかが分かる名前にする)", kind, ident.Name),
	})
}

// reportFields は、引数や構造体のフィールドの名前を確かめる。
func (checker *nameChecker) reportFields(fields *ast.FieldList, kind string) {
	if fields == nil {
		return
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			checker.report(name, kind)
		}
	}
}

// visit は、構文木の1つの節について、名前を宣言する場所なら確かめる。
func (checker *nameChecker) visit(node ast.Node) {
	switch typed := node.(type) {
	case *ast.FuncDecl:
		checker.reportFields(typed.Recv, "レシーバー")
		checker.reportFields(typed.Type.TypeParams, "型引数")
		checker.visitSignature(typed.Type)
	case *ast.FuncLit:
		checker.visitSignature(typed.Type)
	case *ast.TypeSpec:
		checker.reportFields(typed.TypeParams, "型引数")
	case *ast.StructType:
		checker.reportFields(typed.Fields, "フィールド")
	case *ast.InterfaceType:
		// メソッドの引数の名前も同じ決まりにする
		for _, method := range typed.Methods.List {
			if funcType, ok := method.Type.(*ast.FuncType); ok {
				checker.visitSignature(funcType)
			}
		}
	default:
		checker.visitVariable(node)
	}
}

// visitVariable は、変数を宣言する節(var、:=、range、type switch)の名前を確かめる。
func (checker *nameChecker) visitVariable(node ast.Node) {
	switch typed := node.(type) {
	case *ast.ValueSpec:
		for _, name := range typed.Names {
			checker.report(name, "変数")
		}
	case *ast.AssignStmt:
		if typed.Tok == token.DEFINE {
			checker.reportIdents(typed.Lhs, "変数")
		}
	case *ast.RangeStmt:
		if typed.Tok == token.DEFINE {
			checker.reportIdents([]ast.Expr{typed.Key, typed.Value}, "range の変数")
		}
	case *ast.TypeSwitchStmt:
		if assign, ok := typed.Assign.(*ast.AssignStmt); ok {
			checker.reportIdents(assign.Lhs, "変数")
		}
	}
}

// visitSignature は、関数の引数と戻り値の名前を確かめる。
func (checker *nameChecker) visitSignature(signature *ast.FuncType) {
	checker.reportFields(signature.Params, "引数")
	checker.reportFields(signature.Results, "戻り値")
}

// reportIdents は、式の並びのうち、名前のものを確かめる。
func (checker *nameChecker) reportIdents(exprs []ast.Expr, kind string) {
	for _, expr := range exprs {
		if ident, ok := expr.(*ast.Ident); ok {
			checker.report(ident, kind)
		}
	}
}
