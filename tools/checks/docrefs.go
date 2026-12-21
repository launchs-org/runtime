package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// docReferencePattern は、文書の中でバッククォートで囲んだファイルの経路(拡張子つきで、/ を含むもの)。
var docReferencePattern = regexp.MustCompile("`([A-Za-z0-9_.][A-Za-z0-9_./-]*/[A-Za-z0-9_.-]+\\.(?:md|ya?ml|go|py|http|txt|sql|drawio))`")

// checkDocReferences は、CLAUDE.md と dev-docs の文書が指すファイルが実在するかを確かめる。
// ファイルを移したり消したりしても文書が古い経路のままだと、読む人が迷うため。
// <番号> や * を含む経路(ひな形)は、実在の確認ができないので見ない。
func checkDocReferences(root string, services []string) ([]finding, error) {
	documents := []string{filepath.Join(root, "CLAUDE.md")}
	err := filepath.WalkDir(filepath.Join(root, "dev-docs"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && filepath.Ext(path) == ".md" {
			documents = append(documents, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("文書の検索: %w", err)
	}
	var findings []finding
	for _, document := range documents {
		found, err := checkDocumentReferences(root, document, services)
		if err != nil {
			return nil, err
		}
		findings = append(findings, found...)
	}
	return findings, nil
}

// referenceExists は、経路がリポジトリの根の下か、どれかのサービスの下に実在するかを返す。
// 「各サービスの中は docs/ と src/」のように、サービスの中の相対の経路で書く文があるため。
func referenceExists(root, reference string, services []string) bool {
	candidates := []string{filepath.Join(root, reference)}
	for _, service := range services {
		candidates = append(candidates, filepath.Join(root, service, reference))
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return true
		}
	}
	return false
}

// checkDocumentReferences は、1つの文書の中の経路を確かめる。
func checkDocumentReferences(root, document string, services []string) ([]finding, error) {
	content, err := os.ReadFile(document) //nolint:gosec // document は root の下を歩いて見つけた文書
	if err != nil {
		return nil, fmt.Errorf("%s の読み込み: %w", document, err)
	}
	var findings []finding
	for index, line := range strings.Split(string(content), "\n") {
		for _, match := range docReferencePattern.FindAllStringSubmatch(line, -1) {
			reference := match[1]
			if strings.ContainsAny(reference, "<>*") {
				continue
			}
			if referenceExists(root, reference, services) {
				continue
			}
			findings = append(findings, finding{
				location: fmt.Sprintf("%s:%d", document, index+1),
				message:  fmt.Sprintf("文書が指している %s が無い。経路を直すか、文を消す", reference),
			})
		}
	}
	return findings, nil
}
