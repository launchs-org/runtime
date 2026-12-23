package main

import (
	"path/filepath"
	"testing"
)

// TestCheckFeatureImports_Boundaries は、機能の中と base への import だけを通し、ほかの機能と、外からの import を止めることを確かめる。
func TestCheckFeatureImports_Boundaries(test *testing.T) {
	cases := []struct {
		name   string
		file   string
		target string
		want   int
	}{
		{name: "自分の model は使える", file: "alpha/src/volume/service/a.go", target: "alpha/volume/model"},
		{name: "base は使える", file: "alpha/src/volume/model/a.go", target: "alpha/base/rule"},
		{name: "共通のものは使える", file: "alpha/src/volume/model/a.go", target: "shared/model"},
		{name: "ほかの機能は使えない", file: "alpha/src/volume/service/a.go", target: "alpha/route/model", want: 1},
		{name: "分ける前の層は使えない", file: "alpha/src/volume/service/a.go", target: "alpha/model", want: 1},
		{name: "service から repository は使えない", file: "alpha/src/volume/service/a.go", target: "alpha/volume/repository", want: 1},
		{name: "model から service は使えない", file: "alpha/src/volume/model/a.go", target: "alpha/volume/service", want: 1},
		{name: "外の層から機能は使えない", file: "alpha/src/service/a.go", target: "alpha/volume/model", want: 1},
		{name: "base から機能は使えない", file: "alpha/src/base/web/a.go", target: "alpha/volume/model", want: 1},
		{name: "分ける前の層どうしは対象外", file: "alpha/src/service/a.go", target: "alpha/model"},
		{name: "組み立ては使える", file: "alpha/src/wire.go", target: "alpha/volume/service"},
		{name: "テストは対象外", file: "alpha/src/repository/a_test.go", target: "alpha/volume/repository"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := test.TempDir()
			writeFile(test, root, testCase.file, "package a\n\nimport _ \"github.com/launchs-org/"+testCase.target+"\"\n")
			findings, err := checkFeatureImports(root, filepath.Join(root, testCase.file), []string{"alpha"})
			if err != nil {
				test.Fatal(err)
			}
			if len(findings) != testCase.want {
				test.Errorf("指摘は %d 件のはずが %v でした", testCase.want, findings)
			}
		})
	}
}
