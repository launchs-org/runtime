package secret

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// plainText は、出力に出てはいけない値。
const plainText = "super-secret-value"

// holder は、Value を非公開のフィールドと公開のフィールドに持つ構造体。
// fmt は非公開のフィールドの String() を呼べないので、そこから漏れないことを確かめる。
type holder struct {
	hidden  Value
	hiddens []Value
	Shown   Value
}

// newHolder は、値を持つ holder を作る。
func newHolder() holder {
	value := NewValue(plainText)
	return holder{hidden: value, hiddens: []Value{value}, Shown: value}
}

// TestValue_NeverLeaks は、どの出力の方法でも、値が出ないことを確かめる(非公開のフィールドに持つ構造体も含む)。
func TestValue_NeverLeaks(test *testing.T) {
	value := NewValue(plainText)
	asJSON, err := json.Marshal(map[string]any{"value": value, "holder": newHolder()})
	if err != nil {
		test.Fatal(err)
	}
	var textLog, jsonLog bytes.Buffer
	slog.New(slog.NewTextHandler(&textLog, nil)).Info("確認", "value", value, "holder", newHolder())
	slog.New(slog.NewJSONHandler(&jsonLog, nil)).Info("確認", "value", value, "holder", newHolder())

	outputs := map[string]string{}
	for _, verb := range []string{"%s", "%v", "%+v", "%#v"} {
		outputs[verb+" の Value"] = fmt.Sprintf(verb, value)
		outputs[verb+" の構造体"] = fmt.Sprintf(verb, newHolder())
		outputs[verb+" の構造体へのポインター"] = fmt.Sprintf(verb, &[]holder{newHolder()})
	}
	outputs["エラーに包む"] = fmt.Errorf("失敗: %v", newHolder()).Error()
	outputs["JSON"] = string(asJSON)
	outputs["slog の Text"] = textLog.String()
	outputs["slog の JSON"] = jsonLog.String()
	for name, output := range outputs {
		if strings.Contains(output, plainText) {
			test.Errorf("%s に値が出ています: %s", name, output)
		}
	}
	if value.Reveal() != plainText {
		test.Error("Reveal で値が取れません")
	}
	text, err := value.MarshalText()
	if err != nil || strings.Contains(string(text), plainText) {
		test.Errorf("MarshalText に値が出ています: %s %v", text, err)
	}
}

// TestValue_ZeroValue は、ゼロ値の Reveal が空で、出力にも値が出ないことを確かめる。
func TestValue_ZeroValue(test *testing.T) {
	var value Value
	if value.Reveal() != "" {
		test.Errorf("ゼロ値は空のはずが %q でした", value.Reveal())
	}
	if value.String() == "" {
		test.Error("ゼロ値の String も印を返すはずです")
	}
}

// TestValue_UnmarshalJSON は、JSON の文字列から読めることと、文字列でないものを型の違いとして断ることを確かめる。
// 要求の本文をこの型で受ければ、丸ごとログに出しても値が漏れない。
func TestValue_UnmarshalJSON(test *testing.T) {
	var body struct {
		Value *Value `json:"value"`
	}
	if err := json.Unmarshal([]byte(`{"value":"`+plainText+`"}`), &body); err != nil || body.Value == nil || body.Value.Reveal() != plainText {
		test.Fatalf("文字列が読めるはずが %v でした", err)
	}
	if output := fmt.Sprintf("%+v %v", body, body.Value); strings.Contains(output, plainText) {
		test.Errorf("読んだ後の構造体を出力しても、値が出ないはずが %s でした", output)
	}
	if err := json.Unmarshal([]byte(`{"value":""}`), &body); err != nil || body.Value == nil || body.Value.Reveal() != "" {
		test.Errorf("空文字は読めるはずが %v でした", err)
	}
	if err := json.Unmarshal([]byte(`{"value":null}`), &body); err != nil || body.Value != nil {
		test.Errorf("null は nil のはずが %v でした", err)
	}
	var typeErr *json.UnmarshalTypeError
	for _, raw := range []string{`{"value":1}`, `{"value":true}`, `{"value":["a"]}`} {
		if err := json.Unmarshal([]byte(raw), &body); !errors.As(err, &typeErr) || typeErr.Type.Kind().String() != "string" {
			test.Errorf("%s は string の型の違いのはずが %v でした", raw, err)
		}
	}
}
