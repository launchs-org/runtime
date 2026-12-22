package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// readServices は、リポジトリの根の services.txt から、サービスの一覧を読む。
// 一覧を1か所に置くのは、サービスを足したときに、足す場所を間違えたり忘れたりしないため。
func readServices(root string) ([]string, error) {
	content, err := os.ReadFile(filepath.Join(root, "services.txt")) //nolint:gosec // root はコマンドの引数で、固定のファイル名を足しただけ
	if err != nil {
		return nil, fmt.Errorf("services.txt を読めません: %w", err)
	}
	var services []string
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			services = append(services, line)
		}
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("services.txt にサービスがありません")
	}
	return services, nil
}

// checkLayout は、各サービスのディレクトリの形を確かめる。
func checkLayout(root string, services []string) []finding {
	var findings []finding
	for _, service := range services {
		for _, required := range []string{"Dockerfile", "docs", filepath.Join("src", "main.go")} {
			path := filepath.Join(root, service, required)
			if _, err := os.Stat(path); err != nil {
				findings = append(findings, finding{location: path, message: "サービスには Dockerfile、docs/、src/main.go を置く"})
			}
		}
	}
	return findings
}

// registration は、サービスを足したときに、足し忘れてはいけない場所と、その確かめ方。
type registration struct {
	file    string                      // リポジトリの根からのパス
	pattern func(service string) string // サービスの名前から、ファイルの中で探す正規表現を作る
	where   string                      // 指摘に書く、足す場所の説明
}

// registrations は、サービスの足し忘れを確かめる場所の一覧。
func registrations() []registration {
	return []registration{
		{file: "compose.yaml", pattern: func(service string) string { return `(?m)^  ` + service + `:\s*$` }, where: "services に足す"},
		{file: "Taskfile.yml", pattern: func(service string) string { return `(?m)^  PLATFORM_IMAGES:.*\b` + service + `\b` }, where: "PLATFORM_IMAGES に足す(検証用の k3s に入れるイメージ)"},
		{file: "deploy/k3s/services/kustomization.yaml", pattern: func(service string) string { return `(?m)^  - name: launchs\.invalid/` + service + `$` }, where: "images に足す"},
		{file: "deploy/base/system/service-accounts.yaml", pattern: func(service string) string { return `(?m)^  name: ` + service + `$` }, where: "ServiceAccount を足す"},
		{file: "Taskfile.yml", pattern: func(service string) string { return `(?m)^  ` + service + `:run:` }, where: "<サービス>:run のタスクを足す"},
		{file: "Taskfile.yml", pattern: func(service string) string { return `(?m)^  GO_MODULES:.*\b` + service + `/src\b` }, where: "GO_MODULES に <サービス>/src を足す"},
		{file: "Taskfile.yml", pattern: func(service string) string { return `(?m)for: \[[^\]]*\b` + service + `\b[^\]]*\]` }, where: "image:scan の for に足す"},
		{file: "dev-docs/architecture.md", pattern: func(service string) string { return `(?m)^\| ` + service + ` \|` }, where: "サービスの表に足す"},
	}
}

// checkRegistrations は、services.txt のサービスが、compose、Taskfile、architecture.md に足されているかを確かめる。
func checkRegistrations(root string, services []string) []finding {
	var findings []finding
	contents := map[string]string{}
	for _, service := range services {
		for _, item := range registrations() {
			content, loaded := contents[item.file]
			if !loaded {
				data, err := os.ReadFile(filepath.Join(root, item.file)) //nolint:gosec // 固定のファイル名
				if err != nil {
					findings = append(findings, finding{location: filepath.Join(root, item.file), message: "サービスの足し忘れを確かめるファイルを読めません"})
					contents[item.file] = ""
					continue
				}
				content = string(data)
				contents[item.file] = content
			}
			if !regexp.MustCompile(item.pattern(service)).MatchString(content) {
				findings = append(findings, finding{
					location: filepath.Join(root, item.file),
					message:  fmt.Sprintf("サービス %s が足されていない(%s)。services.txt のサービスは全部の場所に要る", service, item.where),
				})
			}
		}
	}
	return findings
}
