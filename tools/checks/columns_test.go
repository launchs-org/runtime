package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// columnDocument は、テストで使う database.md の見本。
const columnDocument = `# DB

### tenants

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| ` + "`id`" + ` | uuid | runner | |
| ` + "`status`" + ` | text | watcher | |
| ` + "`created_at` / `updated_at`" + ` | timestamptz | runner、migrate | |

### logs

| 列 | 型 | 内容 |
|---|---|---|
| ` + "`message`" + ` | text | 書くのは logger だけ |
`

// columnRepository は、tenants テーブルの行の構造体を repository に持つ、サービス runner のリポジトリを作る。
func columnRepository(test *testing.T, fields string) string {
	test.Helper()
	root := test.TempDir()
	writeFile(test, root, "dev-docs/database.md", columnDocument)
	source := "// Package repository はテストの見本。\npackage repository\n\n// tenantRow は tenants の行。\ntype tenantRow struct {\n" + fields + "}\n\n// TableName はテーブルの名前を返す。\nfunc (tenantRow) TableName() string { return \"tenants\" }\n"
	writeFile(test, root, "runner/src/repository/tenant.go", source)
	return root
}

// TestReadColumnWriters_Parse は、複数の列を持つ行と複数のサービスを読み、「書く」の無い表は読まないことを確かめる。
func TestReadColumnWriters_Parse(test *testing.T) {
	root := columnRepository(test, "")
	writers, err := readColumnWriters(root, []string{"runner", "watcher", "migrate"})
	if err != nil {
		test.Fatal(err)
	}
	if !writers["tenants"]["updated_at"]["migrate"] || !writers["tenants"]["updated_at"]["runner"] {
		test.Errorf("updated_at は runner と migrate が書くはずが %v でした", writers["tenants"]["updated_at"])
	}
	if writers["tenants"]["status"]["runner"] {
		test.Error("status を runner は書かないはずが書けることになっています")
	}
	if _, found := writers["logs"]; found {
		test.Error("「書く」の列が無い表を読んでいます")
	}
}

// TestCheckColumnWriters_Fields は、書いてよい列だけを持つ構造体は通り、他のサービスの列と無い列は指摘することを確かめる。
func TestCheckColumnWriters_Fields(test *testing.T) {
	cases := []struct {
		name     string
		fields   string
		wantPart string
	}{
		{name: "書いてよい列だけなら通る", fields: "\tID string\n\tCreatedAt int `gorm:\"column:created_at\"`\n"},
		{name: "DB の列ではないフィールドは見ない", fields: "\tID string\n\tNote string `gorm:\"-\"`\n"},
		{name: "他のサービスが書く列を持てば指摘する", fields: "\tID string\n\tStatus string\n", wantPart: "runner は tenants テーブルの status 列を書けない"},
		{name: "database.md に無い列は指摘する", fields: "\tID string\n\tNickname string\n", wantPart: "nickname 列が無い"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := columnRepository(test, testCase.fields)
			findings, err := checkColumnWriters(root, []string{"runner"})
			if err != nil {
				test.Fatal(err)
			}
			if testCase.wantPart == "" {
				if len(findings) != 0 {
					test.Fatalf("指摘は無いはずが %v でした", findings)
				}
				return
			}
			if len(findings) != 1 || !strings.Contains(findings[0].message, testCase.wantPart) {
				test.Fatalf("%q を含む指摘が1つのはずが %v でした", testCase.wantPart, findings)
			}
		})
	}
}

// TestCheckColumnWriters_Feature は、機能ごとに分けた repository(src/volume/repository など)も見ることを確かめる。
func TestCheckColumnWriters_Feature(test *testing.T) {
	root := columnRepository(test, "\tID string\n\tStatus string\n")
	if err := os.Mkdir(filepath.Join(root, "runner", "src", "tenant"), 0o750); err != nil {
		test.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "runner", "src", "repository"), filepath.Join(root, "runner", "src", "tenant", "repository")); err != nil {
		test.Fatal(err)
	}
	findings, err := checkColumnWriters(root, []string{"runner"})
	if err != nil {
		test.Fatal(err)
	}
	if len(findings) != 1 {
		test.Errorf("書けない列の指摘が1つのはずが %v でした", findings)
	}
}
