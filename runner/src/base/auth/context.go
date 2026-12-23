package auth

import "context"

// principalContextKey は context に呼び出し元を入れるときの鍵。
// 他のパッケージの値とぶつからないよう、外から作れない型にする。
type principalContextKey struct{}

// WithPrincipal は、鍵を確かめ終えた呼び出し元を context に入れる。
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

// PrincipalFrom は、context から呼び出し元を取り出す。入っていなければ、何もできない呼び出し元になる。
func PrincipalFrom(ctx context.Context) Principal {
	principal, _ := ctx.Value(principalContextKey{}).(Principal) // 無ければゼロ値で、どの権限も持たない
	return principal
}
