package model

import (
	"fmt"
	"path"
	"strings"

	"github.com/launchs-org/shared/secret"
)

const (
	// maxFiles は、1つの Spec のファイルの最大の数。
	maxFiles = 100
	// maxFilePathBytes は、ファイルの path の最大のバイト数(Linux の PATH_MAX)。
	maxFilePathBytes = 1024
	// maxPathElementBytes は、path の1つの要素の最大のバイト数(Linux の NAME_MAX)。
	maxPathElementBytes = 255
)

// reservedPath は、path が置けない場所(の中)にあるとき、その場所を返す。無ければ空。
// カーネルとデバイスの仮想のファイルシステムなので、置こうとしても意味が無く、コンテナの起動に失敗する元になる。
func reservedPath(raw string) string {
	for _, reserved := range []string{"/proc", "/sys", "/dev"} {
		if raw == reserved || strings.HasPrefix(raw, reserved+"/") {
			return reserved
		}
	}
	return ""
}

// FileInput は、API で受け取ったファイル。
// 中身は秘密の型で受ける(nil は「送られていない」)。
type FileInput struct {
	Path    string
	Content *secret.Value
	Secret  bool
}

// File は、コンテナにファイルとしてマウントする中身。中身は秘密の型で持ち、秘密でないものだけが PlainContent で取り出せる。
type File struct {
	path    string
	content secret.Value
	secret  bool
}

// Path はコンテナの中の path を返す。
func (file File) Path() string { return file.path }

// IsSecret は、秘密の値かを返す。
func (file File) IsSecret() bool { return file.secret }

// PlainContent は、秘密でないファイルの中身を返す。秘密の値なら false で、中身は返さない。
func (file File) PlainContent() (string, bool) {
	if file.secret {
		return "", false
	}
	return file.content.Reveal(), true
}

// Secret は、秘密の中身を返す。暗号化と Kubernetes の Secret の作成だけで使う。
func (file File) Secret() secret.Value { return file.content }

// filePathProblem は、ファイルの path の決まりを破っている理由を返す。守っていれば空。
func filePathProblem(raw string) string {
	switch {
	case raw == "" || raw[0] != '/':
		return "/ で始まる絶対パスにしてください"
	case len(raw) > maxFilePathBytes:
		return "1024 バイト以下にしてください"
	case strings.ContainsRune(raw, 0):
		return "NUL 文字は使えません"
	case strings.Contains(raw, ":"):
		return ": は使えません(マウントの指定と区別できないため)"
	case raw == "/":
		return "/ は指定できません"
	case path.Clean(raw) != raw:
		return "`..`、`//`、末尾の / を含まない、整えた形にしてください"
	case hasLongElement(raw):
		return "/ で区切った1つの名前は 255 バイト以下にしてください"
	}
	if reserved := reservedPath(raw); reserved != "" {
		return reserved + " の下には置けません"
	}
	return ""
}

// hasLongElement は、path の / で区切った要素に、255 バイトを超えるものがあるかを返す。
func hasLongElement(raw string) bool {
	for _, element := range strings.Split(raw, "/") {
		if len(element) > maxPathElementBytes {
			return true
		}
	}
	return false
}

// newFiles は、ファイルの一覧を確かめて作る。path の重複と、片方がもう片方の親になる組(/a と /a/b)は断る
// (ファイルとディレクトリが同じ場所に要るので、コンテナが起動しない)。
func newFiles(list *problemList, prefix string, inputs []FileInput) []File {
	if len(inputs) > maxFiles {
		list.Add(prefix, fmt.Sprintf("%d 個までにしてください", maxFiles))
		return nil
	}
	files := make([]File, 0, len(inputs))
	for index, input := range inputs {
		field := fmt.Sprintf("%s[%d]", prefix, index)
		valid := true
		if message := filePathProblem(input.Path); message != "" {
			list.Add(field+".path", message)
			valid = false
		} else if conflict := findPathConflict(files, input.Path); conflict != "" {
			list.Add(field+".path", conflict)
			valid = false
		}
		content, message := requiredValue(input.Content, 0)
		if message != "" {
			list.Add(field+".content", message)
			valid = false
		}
		if valid {
			files = append(files, File{path: input.Path, content: content, secret: input.Secret})
		}
	}
	return files
}

// findPathConflict は、これまでのファイルと path がぶつかる理由を返す。ぶつからなければ空。
func findPathConflict(files []File, candidate string) string {
	for _, file := range files {
		switch {
		case file.path == candidate:
			return "同じ path の指定があります"
		case strings.HasPrefix(candidate, file.path+"/"):
			return file.path + " の中には置けません(files と mounts の path は重ねられません)"
		case strings.HasPrefix(file.path, candidate+"/"):
			return candidate + " は、他の指定の親の場所です"
		}
	}
	return ""
}
