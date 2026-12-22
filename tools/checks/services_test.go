package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile は、root の下に、途中のディレクトリごとファイルを作る。
func writeFile(test *testing.T, root, name, content string) {
	test.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		test.Fatal(err)
	}
}

// fullRepository は、サービス alpha がすべての場所に足されたリポジトリを作る。
func fullRepository(test *testing.T) string {
	test.Helper()
	root := test.TempDir()
	writeFile(test, root, "services.txt", "# 一覧\nalpha\n")
	writeFile(test, root, "compose.yaml", "services:\n  alpha:\n    build: .\n")
	writeFile(test, root, "deploy/base/system/service-accounts.yaml", "metadata:\n  name: alpha\n")
	writeFile(test, root, "deploy/k3s/services/kustomization.yaml", "images:\n  - name: launchs.invalid/alpha\n")
	writeFile(test, root, "Taskfile.yml", "vars:\n  PLATFORM_IMAGES: alpha\n  GO_MODULES: shared alpha/src\ntasks:\n  alpha:run:\n    cmds: []\n  scan:\n    cmds:\n      - for: [alpha, beta]\n")
	writeFile(test, root, "dev-docs/architecture.md", "| サービス | 役割 |\n|---|---|\n| alpha | 例 |\n")
	writeFile(test, root, "dev-docs/database.md", "# DB\n")
	writeFile(test, root, "CLAUDE.md", "# 見本\n")
	return root
}

// TestReadServices_Parse は、コメントと空行を除いて、サービスの一覧を読むことを確かめる。
func TestReadServices_Parse(test *testing.T) {
	root := test.TempDir()
	writeFile(test, root, "services.txt", "# 一覧\n\nalpha\n  beta  \n")
	services, err := readServices(root)
	if err != nil {
		test.Fatal(err)
	}
	if strings.Join(services, ",") != "alpha,beta" {
		test.Fatalf("alpha,beta のはずが %v でした", services)
	}
	if _, err := readServices(test.TempDir()); err == nil {
		test.Fatal("services.txt が無ければエラーのはずが成功しました")
	}
}

// TestCheckRegistrations_Missing は、足されている場所は通り、足し忘れた場所は指摘することを確かめる。
func TestCheckRegistrations_Missing(test *testing.T) {
	cases := []struct {
		name     string
		file     string // 壊すファイル。空なら壊さない
		content  string
		wantPart string
	}{
		{name: "全部の場所に足されていれば通る"},
		{name: "compose.yaml に無ければ指摘する", file: "compose.yaml", content: "services:\n  beta:\n", wantPart: "compose.yaml"},
		{name: "ServiceAccount が無ければ指摘する", file: "deploy/base/system/service-accounts.yaml", content: "metadata:\n", wantPart: "service-accounts.yaml"},
		{name: "検証用の k3s の images に無ければ指摘する", file: "deploy/k3s/services/kustomization.yaml", content: "images:\n", wantPart: "deploy/k3s/services/kustomization.yaml"},
		{name: "PLATFORM_IMAGES に無ければ指摘する", file: "Taskfile.yml", content: "vars:\n  PLATFORM_IMAGES: beta\n  GO_MODULES: alpha/src\ntasks:\n  alpha:run:\n  - for: [alpha]\n", wantPart: "PLATFORM_IMAGES"},
		{name: "run のタスクが無ければ指摘する", file: "Taskfile.yml", content: "vars:\n  GO_MODULES: shared alpha/src\n  scan: for: [alpha]\n", wantPart: "<サービス>:run"},
		{name: "GO_MODULES に無ければ指摘する", file: "Taskfile.yml", content: "vars:\n  GO_MODULES: shared\ntasks:\n  alpha:run:\n  - for: [alpha]\n", wantPart: "GO_MODULES"},
		{name: "image:scan の for に無ければ指摘する", file: "Taskfile.yml", content: "vars:\n  GO_MODULES: alpha/src\ntasks:\n  alpha:run:\n  - for: [beta]\n", wantPart: "image:scan"},
		{name: "architecture.md の表に無ければ指摘する", file: "dev-docs/architecture.md", content: "| beta | 例 |\n", wantPart: "architecture.md"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := fullRepository(test)
			if testCase.file != "" {
				writeFile(test, root, testCase.file, testCase.content)
			}
			findings := checkRegistrations(root, []string{"alpha"})
			if testCase.wantPart == "" && len(findings) != 0 {
				test.Fatalf("指摘なしのはずが %v でした", findings)
			}
			if testCase.wantPart != "" && !strings.Contains(messages(findings)+locations(findings), testCase.wantPart) {
				test.Fatalf("%q を含む指摘のはずが %v でした", testCase.wantPart, findings)
			}
		})
	}
}

// locations は、指摘の場所を1つにつなぐ。
func locations(findings []finding) string {
	var texts []string
	for _, item := range findings {
		texts = append(texts, item.location)
	}
	return strings.Join(texts, "\n")
}
