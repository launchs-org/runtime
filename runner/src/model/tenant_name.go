package model

import (
	"strings"
	"unicode/utf8"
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
		return "", newInputError("name", "1 文字以上 255 文字以下にしてください")
	}
	return TenantName(trimmed), nil
}

// String は name の文字列を返す。
func (name TenantName) String() string {
	return string(name)
}
