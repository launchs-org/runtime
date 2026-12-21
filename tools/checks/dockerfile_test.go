package main

import (
	"strings"
	"testing"
)

const digest = "@sha256:0000000000000000000000000000000000000000000000000000000000000000"

// dockerfileFor は、サービスの名前だけが違う、決まりどおりの Dockerfile を作る。
func dockerfileFor(service string) string {
	return "# コメント\nFROM golang:1.27.5-alpine" + digest + " AS build\nCOPY " + service + "/src/ " + service + "/src/\n" +
		"RUN cd " + service + "/src && go build -o /" + service + " .\n" +
		"FROM build AS test\nRUN cd " + service + "/src && go test ./...\n" +
		"FROM gcr.io/distroless/static-debian12:nonroot" + digest + "\nCOPY --from=test /" + service + " /" + service + "\n" +
		"HEALTHCHECK CMD [\"/" + service + "\", \"healthcheck\"]\nENTRYPOINT [\"/" + service + "\"]\n"
}

// dockerRepository は、2つのサービスの Dockerfile と、go.mod を作る。
func dockerRepository(test *testing.T) string {
	test.Helper()
	root := test.TempDir()
	writeFile(test, root, "shared/go.mod", "module x\n\ngo 1.27.5\n")
	writeFile(test, root, "alpha/Dockerfile", dockerfileFor("alpha"))
	writeFile(test, root, "beta/Dockerfile", dockerfileFor("beta"))
	return root
}

// TestCheckDockerfiles_Rules は、digest、Go の版、ステージ、ヘルスチェック、同じ形を確かめる。
func TestCheckDockerfiles_Rules(test *testing.T) {
	cases := []struct {
		name     string
		content  string // alpha の Dockerfile を置き換える。空なら置き換えない
		wantPart string
	}{
		{name: "決まりどおりなら通る"},
		{name: "サービスごとに違う EXPOSE があっても同じ形", content: dockerfileFor("alpha") + "EXPOSE 8080\n"},
		{name: "ベースイメージに digest が無ければ指摘する", content: strings.Replace(dockerfileFor("alpha"), digest+" AS build", " AS build", 1), wantPart: "digest"},
		{name: "Go の版が go.mod と違えば指摘する", content: strings.Replace(dockerfileFor("alpha"), "golang:1.27.5-", "golang:1.27.4-", 1), wantPart: "go.mod の Go 1.27.5"},
		{name: "test ステージが無ければ指摘する", content: strings.NewReplacer("FROM build AS test\n", "", "COPY --from=test", "COPY --from=build").Replace(dockerfileFor("alpha")), wantPart: `"test"`},
		{name: "HEALTHCHECK が無ければ指摘する", content: strings.Replace(dockerfileFor("alpha"), "HEALTHCHECK CMD [\"/alpha\", \"healthcheck\"]\n", "", 1), wantPart: "HEALTHCHECK"},
		{name: "他と形が違えば指摘する", content: dockerfileFor("alpha") + "RUN echo extra\n", wantPart: "形が"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := dockerRepository(test)
			if testCase.content != "" {
				writeFile(test, root, "alpha/Dockerfile", testCase.content)
			}
			findings := checkDockerfiles(root, []string{"alpha", "beta"})
			if testCase.wantPart == "" && len(findings) != 0 {
				test.Fatalf("指摘なしのはずが %v でした", findings)
			}
			if testCase.wantPart != "" && !strings.Contains(messages(findings), testCase.wantPart) {
				test.Fatalf("%q を含む指摘のはずが %v でした", testCase.wantPart, findings)
			}
		})
	}
}
