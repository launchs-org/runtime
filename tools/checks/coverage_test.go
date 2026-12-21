package main

import (
	"strings"
	"testing"
)

// TestCheckCoverage_Minimum は、model と service だけを数え、下限を下回るものとテストの無いものを指摘することを確かめる。
func TestCheckCoverage_Minimum(test *testing.T) {
	output := strings.Join([]string{
		"ok  	github.com/launchs-org/runner/model	0.007s	coverage: 83.3% of statements",
		"ok  	github.com/launchs-org/runner/service	0.006s	coverage: 79.9% of statements",
		"ok  	github.com/launchs-org/runner/controller	0.006s	coverage: 10.0% of statements",
		"?   	github.com/launchs-org/watcher/service	[no test files]",
		"?   	github.com/launchs-org/watcher/config	[no test files]",
		"	github.com/launchs-org/runner/cluster		coverage: 0.0% of statements",
		"ok  	github.com/launchs-org/shared/model	(cached)	coverage: 80.0% of statements",
	}, "\n")
	findings, err := checkCoverage(strings.NewReader(output), 80)
	if err != nil {
		test.Fatal(err)
	}
	if len(findings) != 2 {
		test.Fatalf("runner/service(79.9%%)と watcher/service(テスト無し)の 2 つのはずが %d でした: %v", len(findings), findings)
	}
	if findings[0].location != "github.com/launchs-org/runner/service" || findings[1].location != "github.com/launchs-org/watcher/service" {
		test.Fatalf("指摘したパッケージが違います: %v", findings)
	}
}
