// Package httpauth は、HTTP の認証の、サービスで共通の部品を持つ。
package httpauth

import "strings"

// BearerToken は Authorization ヘッダーから鍵を取り出す。形が違えば found が false。
// runner と logger が同じ読み方をするよう、shared に置く。
func BearerToken(header string) (token string, found bool) {
	scheme, value, ok := strings.Cut(header, " ")
	// 方式の名前は大文字と小文字を区別しない(RFC 9110)
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	value = strings.TrimSpace(value)
	return value, value != ""
}
