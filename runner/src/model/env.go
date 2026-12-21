package model

import (
	"fmt"
	"strings"

	"github.com/launchs-org/shared/secret"
)

const (
	// maxEnvVars は、1つの Spec の環境変数の最大の数。
	maxEnvVars = 1000
	// maxEnvNameLength は、環境変数の名前の最大の長さ。
	maxEnvNameLength = 253
	// reservedEnvPrefix は、実行基盤が使う環境変数の名前の先頭。
	// 段階 8 の LAUNCHS_API_TOKEN などを、利用者の Spec で上書きされないようにする。
	reservedEnvPrefix = "LAUNCHS_"
)

// EnvInput は、API で受け取った環境変数。
type EnvInput struct {
	Name   string
	Value  string
	Secret bool
}

// EnvVar は、コンテナに渡す環境変数。値は秘密の型で持ち、秘密でないものだけが PlainValue で取り出せる。
type EnvVar struct {
	name   string
	value  secret.Value
	secret bool
}

// Name は環境変数の名前を返す。
func (env EnvVar) Name() string { return env.name }

// IsSecret は、秘密の値かを返す。
func (env EnvVar) IsSecret() bool { return env.secret }

// PlainValue は、秘密でない環境変数の値を返す。秘密の値なら false で、値は返さない(応答に値が混ざらないようにするため)。
func (env EnvVar) PlainValue() (string, bool) {
	if env.secret {
		return "", false
	}
	return env.value.Reveal(), true
}

// Secret は、秘密の値を返す。暗号化と Kubernetes の Secret の作成だけで使う。
func (env EnvVar) Secret() secret.Value { return env.value }

// envNameProblem は、環境変数の名前の決まりを破っている理由を返す。守っていれば空。
// Kubernetes の従来の決まり(英字、数字、-、_、. だけで、数字で始まらない)に合わせる。
func envNameProblem(raw string) string {
	if raw == "" || len(raw) > maxEnvNameLength {
		return "1 文字以上 253 文字以下にしてください"
	}
	if raw[0] >= '0' && raw[0] <= '9' {
		return "数字で始めないでください"
	}
	for index := range len(raw) {
		if !isEnvNameChar(raw[index]) {
			return "英字、数字、-、_、. だけを使ってください"
		}
	}
	if strings.HasPrefix(raw, reservedEnvPrefix) {
		return reservedEnvPrefix + " で始まる名前は、実行基盤が使うので指定できません"
	}
	return ""
}

// isEnvNameChar は、環境変数の名前に使える文字(英字、数字、-、_、.)かを返す。
func isEnvNameChar(char byte) bool {
	isLetter := char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
	return isLetter || char >= '0' && char <= '9' || char == '-' || char == '_' || char == '.'
}

// newEnvVars は、環境変数の一覧を確かめて作る。名前の重複と、NUL を含む値は断る。
func newEnvVars(list *problemList, prefix string, inputs []EnvInput) []EnvVar {
	if len(inputs) > maxEnvVars {
		list.add(prefix, fmt.Sprintf("%d 個までにしてください", maxEnvVars))
		return nil
	}
	envs := make([]EnvVar, 0, len(inputs))
	seen := map[string]bool{}
	for index, input := range inputs {
		field := fmt.Sprintf("%s[%d]", prefix, index)
		valid := true
		if message := envNameProblem(input.Name); message != "" {
			list.add(field+".name", message)
			valid = false
		} else if seen[input.Name] {
			list.add(field+".name", "同じ name の環境変数があります")
			valid = false
		}
		seen[input.Name] = true
		if strings.ContainsRune(input.Value, 0) {
			list.add(field+".value", "NUL 文字は使えません")
			valid = false
		}
		if valid {
			envs = append(envs, EnvVar{name: input.Name, value: secret.NewValue(input.Value), secret: input.Secret})
		}
	}
	return envs
}
