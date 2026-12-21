// Package secret は、秘密の値(env と files の secret: true の項目)を扱う。
// 値を包む型(Value)と、DB に保存するときの暗号化(Cipher)を持つ。
// runner(暗号化)と reconciler(復号)の両方が使うので、shared に置く。
package secret

import (
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
)

// redacted は、秘密の値の代わりに出す文字列。
const redacted = "[秘密の値]"

// Value は秘密の値を包む型。文字列として出力しても、ログやエラーの文に入れても、JSON にしても、
// 値は出ない。値が要るのは暗号化と Kubernetes の Secret に入れるときだけなので、
// 取り出すときは Reveal を明示して呼ぶ(うっかり出力に混ざらないようにするため)。
//
// 中身を文字列そのものではなく、文字列へのポインターで持つ。fmt は、非公開のフィールドに入った値の
// String() を呼べず、中身をそのまま書き出す。文字列のままだと、Value を非公開のフィールドに持つ構造体を
// %v で出したときに、値が漏れる。ポインターなら、書き出されるのはアドレスだけになる。
type Value struct {
	plain *string
}

// NewValue は文字列を秘密の値として包む。
func NewValue(plain string) Value {
	return Value{plain: &plain}
}

// Reveal は、包んだ値を返す。暗号化と Secret の作成だけで使い、ログやエラーには渡さない。ゼロ値なら空。
func (value Value) Reveal() string {
	if value.plain == nil {
		return ""
	}
	return *value.plain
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

// UnmarshalJSON は、JSON の文字列を秘密の値として読む。要求の本文を、秘密かどうかに関係なく
// この型で受ければ、本文を丸ごとログに出しても値が漏れない。文字列以外は型の違いとして断る。
func (value *Value) UnmarshalJSON(data []byte) error {
	var plain string
	if err := json.Unmarshal(data, &plain); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return &json.UnmarshalTypeError{Value: typeErr.Value, Type: reflect.TypeOf(plain), Offset: typeErr.Offset}
		}
		return err
	}
	value.plain = &plain
	return nil
}
