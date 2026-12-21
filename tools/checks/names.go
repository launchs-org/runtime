package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
)

// checkShortNames は、1つの Go のファイルで、1文字の名前を宣言しているところを探す。
// 使う側ではなく宣言だけを見る(同じ名前を何度も指摘しないため)。`_` は名前ではないので除く。
func checkShortNames(path string) ([]finding, error) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("%s を読めません: %w", path, err)
	}
	var findings []finding
	report := func(ident *ast.Ident, kind string) {
		if ident == nil || ident.Name == "_" || len([]rune(ident.Name)) > 1 {
			return
		}
		findings = append(findings, finding{
			location: fileSet.Position(ident.Pos()).String(),
			message:  fmt.Sprintf("%s %q は1文字の名前(何を表すかが分かる名前にする)", kind, ident.Name),
		})
	}
	reportFields := func(fields *ast.FieldList, kind string) {
		if fields == nil {
			return
		}
		for _, field := range fields.List {
			for _, name := range field.Names {
				report(name, kind)
			}
		}
	}

	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncDecl:
			reportFields(typed.Recv, "レシーバー")
			reportFields(typed.Type.TypeParams, "型引数")
			reportFields(typed.Type.Params, "引数")
			reportFields(typed.Type.Results, "戻り値")
		case *ast.FuncLit:
			reportFields(typed.Type.Params, "引数")
			reportFields(typed.Type.Results, "戻り値")
		case *ast.TypeSpec:
			reportFields(typed.TypeParams, "型引数")
		case *ast.StructType:
			reportFields(typed.Fields, "フィールド")
		case *ast.InterfaceType:
			// メソッドの引数の名前も同じ決まりにする
			for _, method := range typed.Methods.List {
				if funcType, ok := method.Type.(*ast.FuncType); ok {
					reportFields(funcType.Params, "引数")
					reportFields(funcType.Results, "戻り値")
				}
			}
		case *ast.ValueSpec:
			for _, name := range typed.Names {
				report(name, "変数")
			}
		case *ast.AssignStmt:
			if typed.Tok == token.DEFINE {
				for _, left := range typed.Lhs {
					if ident, ok := left.(*ast.Ident); ok {
						report(ident, "変数")
					}
				}
			}
		case *ast.RangeStmt:
			if typed.Tok == token.DEFINE {
				if ident, ok := typed.Key.(*ast.Ident); ok {
					report(ident, "range の変数")
				}
				if ident, ok := typed.Value.(*ast.Ident); ok {
					report(ident, "range の変数")
				}
			}
		case *ast.TypeSwitchStmt:
			if assign, ok := typed.Assign.(*ast.AssignStmt); ok {
				for _, left := range assign.Lhs {
					if ident, ok := left.(*ast.Ident); ok {
						report(ident, "変数")
					}
				}
			}
		}
		return true
	})
	return findings, nil
}
