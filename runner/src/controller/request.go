package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"
)

// maxRequestBytes は受け付ける本文の大きさの上限。
// Spec の env と files は合わせて 1MiB までなので、JSON の書き方の分を足して 2MiB にする。
// 上限が無いと、大きな本文でメモリを使い切られるため。
const maxRequestBytes = 2 << 20

// requestError は本文を読むときの失敗。HTTP の番号とエラーの code を持つ。
type requestError struct {
	status  int
	code    string
	message string
	details []fieldDetail
}

// Error はエラーの文を返す(error の interface を満たすため)。
func (err *requestError) Error() string {
	return err.message
}

// write はこの失敗をエラーの応答として返す。
func (err *requestError) write(writer http.ResponseWriter) {
	writeError(writer, err.status, err.code, err.message, err.details...)
}

// decodeJSON は本文の JSON を target に読み込む。
//
//   - Content-Type が application/json でなければ 415
//   - 壊れた JSON、知らない項目、型の違い、2つ以上の値、大きすぎる本文は 400
//
// 知らない項目を断るのは、PaaS が項目名を書き間違えたときに、黙って無視されないようにするため。
func decodeJSON(writer http.ResponseWriter, request *http.Request, target any) *requestError {
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return &requestError{status: http.StatusUnsupportedMediaType, code: codeUnsupportedMediaType, message: "Content-Type は application/json にしてください"}
	}

	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return describeDecodeError(err)
	}
	// 1つの値の後ろに、さらに何かが続いていたら断る
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return &requestError{status: http.StatusBadRequest, code: codeInvalidRequest, message: "本文には JSON の値を1つだけ書いてください"}
	}
	return nil
}

// describeKind は、Go の型を、JSON の言葉(文字列、整数など)で言い表す。
func describeKind(kind reflect.Type) string {
	switch kind.Kind() {
	case reflect.String:
		return "文字列"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "整数"
	case reflect.Float32, reflect.Float64:
		return "数"
	case reflect.Bool:
		return "真偽値"
	case reflect.Slice, reflect.Array:
		return "配列"
	case reflect.Struct, reflect.Map:
		return "オブジェクト"
	default:
		return "正しい型"
	}
}

// describeDecodeError は JSON の読み込みの失敗を、PaaS に分かる説明にする。
func describeDecodeError(err error) *requestError {
	invalid := func(message string, details ...fieldDetail) *requestError {
		return &requestError{status: http.StatusBadRequest, code: codeInvalidRequest, message: message, details: details}
	}

	var syntaxError *json.SyntaxError
	var typeError *json.UnmarshalTypeError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return invalid(fmt.Sprintf("本文が大きすぎます(上限 %d バイト)", maxRequestBytes))
	case errors.As(err, &syntaxError), errors.Is(err, io.ErrUnexpectedEOF):
		return invalid("本文が JSON として読めません")
	case errors.Is(err, io.EOF):
		return invalid("本文が空です")
	case errors.As(err, &typeError):
		// Go の型の名前は応答に出さない(内部の名前が見えるため)。JSON の言葉にする
		return invalid("値の型が違います", fieldDetail{Field: typeError.Field, Message: describeKind(typeError.Type) + "にしてください"})
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		// encoding/json は知らない項目を専用の型で返さないので、決まった文言から項目名を取り出す
		field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return invalid("知らない項目があります", fieldDetail{Field: field, Message: "この項目はありません"})
	default:
		return invalid("本文が JSON として読めません")
	}
}
