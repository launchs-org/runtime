package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// testKey は、テストに使う、32 バイトの鍵(base64)。本番の鍵ではない。
func testKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

// newTestCipher は、テストに使う Cipher を作る。
func newTestCipher(test *testing.T, fill byte) *Cipher {
	test.Helper()
	cipher, err := NewCipher(testKey(fill))
	if err != nil {
		test.Fatal(err)
	}
	return cipher
}

// TestCipher_SealOpen は、暗号化と復号の往復と、同じ値でも暗号文が毎回違うことを確かめる。
func TestCipher_SealOpen(test *testing.T) {
	cipher := newTestCipher(test, 1)
	for _, plain := range []string{"", "p@ssw0rd", "日本語の値", strings.Repeat("x", 1<<20)} {
		sealed, err := cipher.Seal(NewValue(plain))
		if err != nil {
			test.Fatal(err)
		}
		if strings.Contains(sealed.Ciphertext, "p@ssw0rd") {
			test.Error("暗号文に平文が含まれています")
		}
		opened, err := cipher.Open(sealed)
		if err != nil || opened.Reveal() != plain {
			test.Errorf("往復で戻りません: %v", err)
		}
		if sealed.KeyID != cipher.KeyID() {
			test.Errorf("鍵の ID が付いていません: %q", sealed.KeyID)
		}
	}
	first, _ := cipher.Seal(NewValue("same"))
	second, _ := cipher.Seal(NewValue("same"))
	if first.Ciphertext == second.Ciphertext {
		test.Error("同じ値の暗号文が同じです(nonce が毎回違うはずです)")
	}
}

// TestCipher_OpenFailure は、改ざん、短すぎる暗号文、知らない鍵、壊れた base64 で失敗し、panic しないことを確かめる。
func TestCipher_OpenFailure(test *testing.T) {
	cipher := newTestCipher(test, 1)
	other := newTestCipher(test, 2)
	sealed, err := cipher.Seal(NewValue("value"))
	if err != nil {
		test.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(sealed.Ciphertext)
	flipped := append([]byte{}, raw...)
	flipped[len(flipped)-1] ^= 1

	cases := []struct {
		name   string
		sealed Sealed
		want   error
	}{
		{"暗号文を1バイト変えると失敗する", Sealed{Ciphertext: base64.StdEncoding.EncodeToString(flipped), KeyID: sealed.KeyID}, ErrDecrypt},
		{"nonce を変えると失敗する", Sealed{Ciphertext: base64.StdEncoding.EncodeToString(append([]byte{raw[0] ^ 1}, raw[1:]...)), KeyID: sealed.KeyID}, ErrDecrypt},
		{"短い暗号文でも panic せず失敗する", Sealed{Ciphertext: base64.StdEncoding.EncodeToString([]byte("abc")), KeyID: sealed.KeyID}, ErrDecrypt},
		{"空の暗号文は失敗する", Sealed{Ciphertext: "", KeyID: sealed.KeyID}, ErrDecrypt},
		{"base64 でない暗号文は失敗する", Sealed{Ciphertext: "***", KeyID: sealed.KeyID}, ErrDecrypt},
		{"知らない鍵の ID は失敗する", Sealed{Ciphertext: sealed.Ciphertext, KeyID: other.KeyID()}, ErrUnknownKey},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if _, err := cipher.Open(testCase.sealed); !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
		})
	}
}

// TestNewCipher_InvalidKey は、鍵の長さの誤りを断り、エラーの文に鍵の値が出ないことを確かめる。
func TestNewCipher_InvalidKey(test *testing.T) {
	cases := []struct {
		name string
		key  string
	}{
		{"空", ""},
		{"base64 でない", "not-base64-@@@"},
		{"31 バイト", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 31))},
		{"33 バイト", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 33))},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			_, err := NewCipher(testCase.key)
			if !errors.Is(err, ErrInvalidKey) {
				test.Fatalf("ErrInvalidKey のはずが %v でした", err)
			}
			if testCase.key != "" && strings.Contains(err.Error(), testCase.key) {
				test.Error("エラーの文に鍵の値が入っています")
			}
		})
	}
}

// TestCipher_KeyID は、鍵の ID が鍵から決まる(同じ鍵なら同じ、違う鍵なら違う)ことを確かめる。
func TestCipher_KeyID(test *testing.T) {
	first, second, third := newTestCipher(test, 1), newTestCipher(test, 1), newTestCipher(test, 2)
	if first.KeyID() != second.KeyID() || first.KeyID() == third.KeyID() {
		test.Error("鍵の ID が鍵から決まっていません")
	}
	if len(first.KeyID()) != 16 {
		test.Errorf("鍵の ID は 16 文字の 16 進数のはずが %q でした", first.KeyID())
	}
}

// failingReader は、必ず失敗する乱数の偽物。
type failingReader struct{}

// Read は必ず失敗する。
func (failingReader) Read([]byte) (int, error) { return 0, errors.New("乱数が取れません") }

// TestCipher_SealRandomFailure は、乱数が取れなければ暗号化が失敗することを確かめる(固定の nonce で暗号化しない)。
func TestCipher_SealRandomFailure(test *testing.T) {
	cipher := newTestCipher(test, 1)
	cipher.random = failingReader{}
	if _, err := cipher.Seal(NewValue("value")); err == nil {
		test.Error("乱数が取れないのに暗号化できてしまいました")
	}
}
