// Package secret は、秘密の値(env と files の secret: true の項目)を扱う。
// 値を包む型(Value)と、DB に保存するときの暗号化(Cipher)を持つ。
// runner(暗号化)と reconciler(復号)の両方が使うので、shared に置く。
package secret

import "log/slog"

// redacted は、秘密の値の代わりに出す文字列。
const redacted = "[秘密の値]"

// Value は秘密の値を包む型。文字列として出力しても、ログやエラーの文に入れても、JSON にしても、
// 値は出ない。値が要るのは暗号化と Kubernetes の Secret に入れるときだけなので、
// 取り出すときは Reveal を明示して呼ぶ(うっかり出力に混ざらないようにするため)。
type Value struct {
	plain string
}

// NewValue は文字列を秘密の値として包む。
func NewValue(plain string) Value {
	return Value{plain: plain}
}

// Reveal は、包んだ値を返す。暗号化と Secret の作成だけで使い、ログやエラーには渡さない。
func (value Value) Reveal() string {
	return value.plain
}

// String は、fmt の %s と %v で値が出ないようにする。
func (value Value) String() string {
	return redacted
}

// GoString は、fmt の %#v で値が出ないようにする。
func (value Value) GoString() string {
	return redacted
}

// MarshalJSON は、JSON にしても値が出ないようにする。
func (value Value) MarshalJSON() ([]byte, error) {
	return []byte(`"` + redacted + `"`), nil
}

// MarshalText は、テキストとして書き出す先(YAML など)でも値が出ないようにする。
func (value Value) MarshalText() ([]byte, error) {
	return []byte(redacted), nil
}

// LogValue は、slog に渡しても値が出ないようにする。
func (value Value) LogValue() slog.Value {
	return slog.StringValue(redacted)
}
