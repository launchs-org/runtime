package secret

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// TestValue_NeverLeaks は、どの出力の方法でも、値が出ないことを確かめる。
func TestValue_NeverLeaks(test *testing.T) {
	const plain = "super-secret-value"
	value := NewValue(plain)
	asJSON, err := json.Marshal(map[string]any{"value": value})
	if err != nil {
		test.Fatal(err)
	}
	var logBuffer bytes.Buffer
	slog.New(slog.NewJSONHandler(&logBuffer, nil)).Info("確認", "value", value)

	outputs := map[string]string{
		"%s":       fmt.Sprintf("[%s]", value),
		"%v":       fmt.Sprintf("%v", value),
		"%+v":      fmt.Sprintf("%+v", value),
		"%#v":      fmt.Sprintf("%#v", value),
		"構造体の %+v": fmt.Sprintf("%+v", struct{ Value Value }{value}),
		"エラーに包む":   fmt.Errorf("失敗: %v", value).Error(),
		"JSON":     string(asJSON),
		"slog":     logBuffer.String(),
	}
	for name, output := range outputs {
		if strings.Contains(output, plain) {
			test.Errorf("%s に値が出ています: %s", name, output)
		}
	}
	if value.Reveal() != plain {
		test.Error("Reveal で値が取れません")
	}
	text, err := value.MarshalText()
	if err != nil || strings.Contains(string(text), plain) {
		test.Errorf("MarshalText に値が出ています: %s %v", text, err)
	}
}
