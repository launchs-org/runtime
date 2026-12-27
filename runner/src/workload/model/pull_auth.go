package model

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/launchs-org/runner/base/rule"
	"github.com/launchs-org/shared/secret"
)

const (
	// maxPullUsernameBytes は、image_pull_auth の username の最大の長さ。
	maxPullUsernameBytes = 1024
	// maxPullPasswordBytes は、image_pull_auth の password の最大の長さ。JWT などのトークンが入るので、大きめにする。
	maxPullPasswordBytes = 16 << 10
)

// ImagePullAuthInput は、API で受け取った image_pull_auth。password は秘密の型で受ける(nil は「送られていない」)。
type ImagePullAuthInput struct {
	Username string
	Password *secret.Value
}

// newPullAuth は、image_pull_auth を確かめて作る。省かれていれば nil。指摘の文には、送られた値を入れない。
// username の `:` を断るのは、レジストリの Basic 認証が `username:password` を最初の `:` で分けるため。
func newPullAuth(list *problemList, field string, input *ImagePullAuthInput) *rule.RegistryAuth {
	if input == nil {
		return nil
	}
	switch {
	case input.Username == "":
		list.Add(field+".username", "必須です")
	case len(input.Username) > maxPullUsernameBytes:
		list.Add(field+".username", fmt.Sprintf("%d バイト以下にしてください", maxPullUsernameBytes))
	case strings.ContainsRune(input.Username, ':') || strings.ContainsFunc(input.Username, unicode.IsControl):
		list.Add(field+".username", "`:` と制御文字は使えません")
	}
	var password secret.Value
	if input.Password != nil {
		password = *input.Password
	}
	switch {
	case password.Reveal() == "":
		list.Add(field+".password", "必須です")
	case len(password.Reveal()) > maxPullPasswordBytes:
		list.Add(field+".password", fmt.Sprintf("%d バイト以下にしてください", maxPullPasswordBytes))
	case strings.ContainsRune(password.Reveal(), 0):
		list.Add(field+".password", "NUL 文字は使えません")
	}
	return &rule.RegistryAuth{Username: input.Username, Password: password}
}

// PullAuth は、イメージを取る認証情報を返す。指定が無ければ nil。
func (spec Spec) PullAuth() *rule.RegistryAuth { return spec.pullAuth }

// pullAuthSlot は、image_pull_auth の password の暗号文を置く場所。
func pullAuthSlot(workloadID string, version int, username string) secret.Slot {
	return secret.Slot{WorkloadID: workloadID, Version: version, Kind: secret.SlotImagePullAuth, Name: username}
}

// samePullAuth は、認証情報が同じかを返す。secrets が false なら、password は比べない(有無と username だけ)。
func samePullAuth(left, right *rule.RegistryAuth, secrets bool) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Username == right.Username && (!secrets || sameValue(left.Password, right.Password))
}
