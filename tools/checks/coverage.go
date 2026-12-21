package main

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// minimumCoverage は、model と service のパッケージに求めるカバレッジの下限(%)。
// ルールが集まる層なので下限を設ける。controller、repository、cluster は E2E と DB のテストで確かめるので数えない。
const minimumCoverage = 80.0

// isCoveredName は、カバレッジの下限を求めるパッケージ名(model か service)かを返す。
func isCoveredName(name string) bool {
	return name == "model" || name == "service"
}

// coverageLine は `go test -cover` の1行から、パッケージとカバレッジを取り出す。
// 例: "ok  	github.com/launchs-org/runner/model	0.007s	coverage: 83.3% of statements"
var coverageLine = regexp.MustCompile(`^(?:ok\s+)?(\S+)\s.*coverage: ([0-9.]+)% of statements`)

// noTestLine は、テストの無いパッケージの行。
// 例: "?   	github.com/launchs-org/runner/model	[no test files]"
var noTestLine = regexp.MustCompile(`^\?\s+(\S+)\s+\[no test files\]`)

// checkCoverage は `go test -cover` の出力を読み、model と service のパッケージが下限を下回っていないか、
// テストが無くないかを確かめる。出力はそのまま書き戻さないので、テストの失敗は go test の終了コードで止める。
func checkCoverage(reader io.Reader, minimum float64) ([]finding, error) {
	var findings []finding
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if match := noTestLine.FindStringSubmatch(line); match != nil {
			if isCoveredLayer(match[1]) {
				findings = append(findings, finding{location: match[1], message: "テストがありません(model と service はテストを書く)"})
			}
			continue
		}
		match := coverageLine.FindStringSubmatch(line)
		if match == nil || !isCoveredLayer(match[1]) {
			continue
		}
		percent, err := strconv.ParseFloat(match[2], 64)
		if err != nil {
			return nil, fmt.Errorf("カバレッジを読めません: %s: %w", line, err)
		}
		if percent < minimum {
			findings = append(findings, finding{
				location: match[1],
				message:  fmt.Sprintf("カバレッジが %.1f%% で、下限の %.0f%% を下回っています", percent, minimum),
			})
		}
	}
	return findings, scanner.Err()
}

// isCoveredLayer は、パッケージが下限を求める層(model、service)かを返す。
func isCoveredLayer(packagePath string) bool {
	parts := strings.Split(packagePath, "/")
	return isCoveredName(parts[len(parts)-1])
}
