package secret

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

const testKeyID = "0190a1b2-0000-7000-8000-0000000000e1"

// tokenCipher は、同じ文字を 32 個並べた鍵の Cipher。
func tokenCipher(test *testing.T, letter string) *Cipher {
	test.Helper()
	cipher, err := NewCipher(base64.StdEncoding.EncodeToString([]byte(strings.Repeat(letter, 32))))
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// TestCipher_APIToken は、同じ ID なら同じ鍵、ID か暗号化の鍵が違えば違う鍵になり、出力に鍵が出ないことを確かめる。
func TestCipher_APIToken(test *testing.T) {
	cipher := tokenCipher(test, "a")
	value := cipher.APIToken(testKeyID)
	token := value.Reveal()
	if token != tokenCipher(test, "a").APIToken(testKeyID).Reveal() {
		test.Error("同じ ID と鍵なら、同じ鍵のはずです")
	}
	if token == tokenCipher(test, "b").APIToken(testKeyID).Reveal() {
		test.Error("暗号化の鍵が違えば、違う鍵のはずです")
	}
	other := cipher.APIToken("0190a1b2-0000-7000-8000-0000000000e2").Reveal()
	if token[len(token)-43:] == other[len(other)-43:] {
		test.Error("ID が違えば、後ろも違うはずです")
	}
	if printed := fmt.Sprintf("%v %+v", value, value); strings.Contains(printed, token) {
		test.Error("出力に鍵が出ています")
	}
	if printed := fmt.Sprintf("%v %+v", cipher, *cipher); strings.Contains(printed, cipher.tokenKey.Reveal()) ||
		strings.Contains(printed, fmt.Sprintf("%d", []byte(cipher.tokenKey.Reveal()))) {
		test.Error("Cipher の出力に、鍵を作るための鍵が出ています")
	}
	if id, ok := ParseAPIToken(token); !ok || id != testKeyID {
		test.Errorf("鍵の ID を取り出せるはずが %q、%v でした", id, ok)
	}
	if !MatchesAPIToken(token, HashAPIToken(token)) || MatchesAPIToken(token, HashAPIToken(other)) || MatchesAPIToken(token, nil) {
		test.Error("自分のハッシュにだけ合うはずです")
	}
}

// TestCipher_ParseAPIToken は、形の違う文字列を断ることを確かめる。
func TestCipher_ParseAPIToken(test *testing.T) {
	body := strings.Repeat("A", 43)
	for name, token := range map[string]string{
		"空": "", "先頭が違う": "xx_" + testKeyID + "_" + body, "ID が UUID でない": "lk_1_" + body,
		"ID が大文字": "lk_" + strings.ToUpper(testKeyID) + "_" + body, "ID が別の書き方": "lk_{" + testKeyID + "}_" + body,
		"後ろが無い": "lk_" + testKeyID, "後ろが短い": "lk_" + testKeyID + "_AAAA", "base64url でない": "lk_" + testKeyID + "_" + strings.Repeat("+", 43),
	} {
		if id, ok := ParseAPIToken(token); ok || id != "" {
			test.Errorf("%s: 断るはずが %q でした", name, id)
		}
	}
}
