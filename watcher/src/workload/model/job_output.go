package model

import (
	"strings"
	"unicode/utf8"
)

// maxOutputBytes は、job の結果として残す文字列の上限。Kubernetes の終了メッセージの上限と同じ。
const maxOutputBytes = 4096

// jobOutput は、コンテナが書いた終了メッセージを、DB に保存できる形にする。無ければ nil。
// 中身は利用者のコンテナが自由に書くので、解釈しない。ログにも出さない。
// NUL は PostgreSQL の text に入らないので除き、UTF-8 でないバイトは置き換える(保存に失敗して、結果そのものが記録できなくなるのを防ぐ)。
func jobOutput(message string) *string {
	cleaned := strings.ReplaceAll(strings.ToValidUTF8(message, "\uFFFD"), "\x00", "")
	if len(cleaned) > maxOutputBytes {
		cut := maxOutputBytes
		for !utf8.RuneStart(cleaned[cut]) {
			cut--
		}
		cleaned = cleaned[:cut]
	}
	if cleaned == "" {
		return nil
	}
	return &cleaned
}
