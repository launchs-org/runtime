package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// featureLayers は、機能のパッケージ(<サービス>/src/<機能>/<層>)の層と、その層が使ってよい、同じ機能の層。
//
//nolint:gochecknoglobals // 書き換えない表
var featureLayers = map[string][]string{
	"model":      {},
	"service":    {"model"},
	"controller": {"model"},
	"repository": {"model"},
	"cluster":    {"model"},
}

// featureOf は、パッケージの経路(サービスの src からの相対)が、機能の層なら、機能と層を返す。
// base は、どの機能も使う部品なので、機能とみなさない。
func featureOf(relative string) (feature, layer string, ok bool) {
	parts := strings.Split(relative, "/")
	if len(parts) != 2 || parts[0] == "base" {
		return "", "", false
	}
	_, known := featureLayers[parts[1]]
	return parts[0], parts[1], known
}

// checkFeatureImports は、機能どうしが直接つながっていないかを確かめる。
// 機能は、自分の model と base だけを使う。機能の外(wire.go のある根を除く)は、機能の中を使わない。
// つながっていると、1つの機能を変えたときに、ほかの機能も読み、確かめることになるため。
// テストは対象外(2つの機能をまたいだ動きは、両方を使って確かめるため)。
func checkFeatureImports(root, path string, services []string) ([]finding, error) {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return nil, fmt.Errorf("%s の経路: %w", path, err)
	}
	service, inner, found := strings.Cut(filepath.ToSlash(relative), "/src/")
	directory := filepath.ToSlash(filepath.Dir(inner))
	if !found || !slices.Contains(services, service) || strings.HasSuffix(path, "_test.go") || directory == "." {
		return nil, nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return nil, fmt.Errorf("%s の読み込み: %w", path, err)
	}
	var findings []finding
	for _, item := range file.Imports {
		name, err := strconv.Unquote(item.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("%s の import: %w", path, err)
		}
		if target, own := strings.CutPrefix(name, "github.com/launchs-org/"+service+"/"); own {
			if message := featureImportProblem(directory, target); message != "" {
				findings = append(findings, finding{location: path, message: message})
			}
		}
	}
	return findings, nil
}

// featureImportProblem は、パッケージ directory が、同じサービスの target を使ってはいけない理由を返す。使ってよければ空。
func featureImportProblem(directory, target string) string {
	feature, layer, isFeature := featureOf(directory)
	targetFeature, targetLayer, targetIsFeature := featureOf(target)
	switch {
	case isFeature && strings.HasPrefix(target, "base/"):
		return ""
	case isFeature && targetFeature == feature && slices.Contains(featureLayers[layer], targetLayer):
		return ""
	case isFeature:
		return fmt.Sprintf("機能 %s の %s が %s を使っている。使ってよいのは base と自分の model だけ。ほかの機能のことは、interface を置いて wire.go でつなぐ", feature, layer, target)
	case targetIsFeature:
		return fmt.Sprintf("機能の中(%s)を、機能の外から使っている。使ってよいのは wire.go だけ", target)
	default:
		return ""
	}
}
