package model

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/launchs-org/runner/base/rule"
)

// maxTenantNameLength は、Tenant の name の最大の文字数。
const maxTenantNameLength = 255

// TenantName は Tenant の表示用の name。重複してよい(PaaS が表示に使うだけで、名前では引かない)。
type TenantName string

// NewTenantName は name を確かめて作る。前後の空白は削り、1〜255 文字を通す。
// 空白だけの name は、表示したときに見えないので断る。
func NewTenantName(raw string) (TenantName, error) {
	trimmed := strings.TrimSpace(raw)
	length := utf8.RuneCountInString(trimmed)
	if length < 1 || length > maxTenantNameLength {
		return "", rule.NewInputError("name", "1 文字以上 255 文字以下にしてください")
	}
	// 制御文字(NUL を含む)は、表示に使えず、PostgreSQL の text に入らない(入れると保存が失敗して 500 になる)ので、先に断る
	if strings.ContainsFunc(trimmed, unicode.IsControl) {
		return "", rule.NewInputError("name", "制御文字は使えません")
	}
	return TenantName(trimmed), nil
}

// String は name の文字列を返す。
func (name TenantName) String() string {
	return string(name)
}
