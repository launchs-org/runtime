package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf8"
)

// maxAlwaysRead は、Claude が毎回読む文書(CLAUDE.md と、そこから @ で読み込むもの)の文字数の合計の上限。
// 毎回読むものは、操作のたびに読み直されるので、長いと、どの作業も遅く、高くなるため。
const maxAlwaysRead = 9000

// importPattern は、CLAUDE.md が別の文書を丸ごと読み込む行(@dev-docs/rules.md など)。
var importPattern = regexp.MustCompile(`(?m)^@(\S+)\s*$`)

// checkAlwaysReadSize は、Claude が毎回読む文書が長くなりすぎていないかを確かめる。CLAUDE.md が無ければ何もしない。
func checkAlwaysReadSize(root string) ([]finding, error) {
	path := filepath.Join(root, "CLAUDE.md")
	content, err := os.ReadFile(path) //nolint:gosec // 確かめるリポジトリの中の、決まった名前の文書
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("CLAUDE.md の読み込み: %w", err)
	}
	total := utf8.RuneCount(content)
	for _, match := range importPattern.FindAllStringSubmatch(string(content), -1) {
		imported, err := os.ReadFile(filepath.Join(root, match[1])) //nolint:gosec // CLAUDE.md が指す、リポジトリの中の文書
		if err != nil {
			return nil, fmt.Errorf("CLAUDE.md が読み込む %s の読み込み: %w", match[1], err)
		}
		total += utf8.RuneCount(imported)
	}
	if total <= maxAlwaysRead {
		return nil, nil
	}
	return []finding{{
		location: path,
		message:  fmt.Sprintf("毎回読む文書が %d 文字ある(上限 %d)。長い方の文書に移し、CLAUDE.md の表から指す", total, maxAlwaysRead),
	}}, nil
}
