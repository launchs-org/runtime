package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// goDirective は、go.mod の `go 1.27.5` の行。
	goDirective = regexp.MustCompile(`(?m)^go (\d+\.\d+(?:\.\d+)?)\s*$`)
	// fromLine は、Dockerfile の FROM の行。
	fromLine = regexp.MustCompile(`(?m)^FROM\s+(\S+)(?:\s+AS\s+(\S+))?\s*$`)
)

// checkDockerfiles は、すべてのサービスの Dockerfile が、同じ形で、再現できる作りかを確かめる。
//   - ベースイメージは digest(@sha256:...)で固定する。タグは後から中身が変わるため。
//   - Go のイメージの版は、go.mod の Go の版と同じにする。
//   - build と test のステージがあり、ヘルスチェック(HEALTHCHECK)を持つ。
//   - サービスの名前と、サービスごとに違う行(EXPOSE、HEALTHCHECK)を除いて、4つが同じ中身。
func checkDockerfiles(root string, services []string) []finding {
	goVersion, err := readGoVersion(root)
	if err != nil {
		return []finding{{location: filepath.Join(root, "shared", "go.mod"), message: err.Error()}}
	}
	var findings []finding
	var reference, referenceService string
	for _, service := range services {
		path := filepath.Join(root, service, "Dockerfile")
		data, err := os.ReadFile(path) //nolint:gosec // サービス名は services.txt の値
		if err != nil {
			continue // 無いことは checkLayout が指摘する
		}
		content := string(data)
		findings = append(findings, checkDockerfileBase(path, content, goVersion)...)
		shape := dockerfileShape(content, service)
		if reference == "" {
			reference, referenceService = shape, service
		} else if shape != reference {
			findings = append(findings, finding{location: path, message: fmt.Sprintf("Dockerfile の形が %s と違う(サービスの名前と EXPOSE、HEALTHCHECK を除いて同じにする)", referenceService)})
		}
	}
	return findings
}

// checkDockerfileBase は、1つの Dockerfile のベースイメージとステージを確かめる。
func checkDockerfileBase(path, content, goVersion string) []finding {
	var findings []finding
	stages := map[string]bool{}
	for _, match := range fromLine.FindAllStringSubmatch(content, -1) {
		image, stage := match[1], match[2]
		fromEarlierStage := stages[image] // FROM build AS test のように、前のステージから続けるもの
		stages[stage] = true
		if fromEarlierStage {
			continue
		}
		if !strings.Contains(image, "@sha256:") {
			findings = append(findings, finding{location: path, message: fmt.Sprintf("ベースイメージ %s は digest(@sha256:...)で固定する", image)})
		}
		if strings.HasPrefix(image, "golang:") && !strings.HasPrefix(image, "golang:"+goVersion+"-") {
			findings = append(findings, finding{location: path, message: fmt.Sprintf("Go のイメージ %s の版が go.mod の Go %s と違う", image, goVersion)})
		}
	}
	for _, required := range []string{"build", "test"} {
		if !stages[required] {
			findings = append(findings, finding{location: path, message: fmt.Sprintf("ステージ %q が無い(build、test、実行用の3つにする)", required)})
		}
	}
	if !regexp.MustCompile(`(?m)^HEALTHCHECK\s`).MatchString(content) {
		findings = append(findings, finding{location: path, message: "HEALTHCHECK が無い(動かし続けないサービスは HEALTHCHECK NONE)"})
	}
	return findings
}

// dockerfileShape は、Dockerfile を比べるために、コメント、空行、サービスごとに違う行を除き、サービスの名前を置き換える。
func dockerfileShape(content, service string) string {
	var lines []string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "EXPOSE") || strings.HasPrefix(line, "HEALTHCHECK") {
			continue
		}
		// migrate/migration は、どのサービスも同じ場所にある SQL なので、名前の置き換えの前に避ける
		line = strings.ReplaceAll(line, "migrate/migration", "MIGRATION")
		lines = append(lines, strings.ReplaceAll(line, service, "SERVICE"))
	}
	return strings.Join(lines, "\n")
}

// readGoVersion は、shared/go.mod の Go の版を返す。どのモジュールも同じ版にしている。
func readGoVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "shared", "go.mod")) //nolint:gosec // 固定のファイル名
	if err != nil {
		return "", fmt.Errorf("Go の版を確かめる shared/go.mod を読めません: %w", err)
	}
	match := goDirective.FindStringSubmatch(string(data))
	if match == nil {
		return "", fmt.Errorf("shared/go.mod に go の行がありません")
	}
	return match[1], nil
}
