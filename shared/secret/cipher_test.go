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

// testSlot は、テストに使う置き場所。
func testSlot() Slot {
	return Slot{WorkloadID: "w-1", Version: 1, Kind: SlotEnv, Name: "TOKEN"}
}

// TestCipher_SealOpen は、暗号化と復号の往復と、同じ値でも暗号文が毎回違うことを確かめる。
func TestCipher_SealOpen(test *testing.T) {
	cipher := newTestCipher(test, 1)
	for _, plain := range []string{"", "p@ssw0rd", "日本語の値", strings.Repeat("x", 1<<20)} {
		sealed, err := cipher.Seal(NewValue(plain), testSlot())
		if err != nil {
			test.Fatal(err)
		}
		if plain == "p@ssw0rd" && strings.Contains(sealed.Ciphertext, plain) {
			test.Error("暗号文に平文が含まれています")
		}
		opened, err := cipher.Open(sealed, testSlot())
		if err != nil || opened.Reveal() != plain {
			test.Errorf("往復で戻りません: %v", err)
		}
		if sealed.KeyID != cipher.KeyID() {
			test.Errorf("鍵の ID が付いていません: %q", sealed.KeyID)
		}
	}
	first, _ := cipher.Seal(NewValue("same"), testSlot())
	second, _ := cipher.Seal(NewValue("same"), testSlot())
	if first.Ciphertext == second.Ciphertext {
		test.Error("同じ値の暗号文が同じです(nonce が毎回違うはずです)")
	}
}

// TestCipher_OpenFailure は、改ざん、短すぎる暗号文、知らない鍵、壊れた base64 で失敗し、panic しないことを確かめる。
func TestCipher_OpenFailure(test *testing.T) {
	cipher := newTestCipher(test, 1)
	other := newTestCipher(test, 2)
	sealed, err := cipher.Seal(NewValue("value"), testSlot())
	if err != nil {
		test.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(sealed.Ciphertext)
	if err != nil {
		test.Fatal(err)
	}
	flipped := append([]byte{}, raw...)
	flipped[len(flipped)-1] ^= 1
	badNonce := append([]byte{raw[0] ^ 1}, raw[1:]...)

	cases := []struct {
		name   string
		sealed Sealed
		want   error
	}{
		{"暗号文を1バイト変えると失敗する", Sealed{Ciphertext: base64.StdEncoding.EncodeToString(flipped), KeyID: sealed.KeyID}, ErrDecrypt},
		{"nonce を変えると失敗する", Sealed{Ciphertext: base64.StdEncoding.EncodeToString(badNonce), KeyID: sealed.KeyID}, ErrDecrypt},
		{"短い暗号文でも panic せず失敗する", Sealed{Ciphertext: base64.StdEncoding.EncodeToString([]byte("abc")), KeyID: sealed.KeyID}, ErrDecrypt},
		{"空の暗号文は失敗する", Sealed{Ciphertext: "", KeyID: sealed.KeyID}, ErrDecrypt},
		{"base64 でない暗号文は失敗する", Sealed{Ciphertext: "***", KeyID: sealed.KeyID}, ErrDecrypt},
		{"知らない鍵の ID は失敗する", Sealed{Ciphertext: sealed.Ciphertext, KeyID: other.KeyID()}, ErrUnknownKey},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			if _, err := cipher.Open(testCase.sealed, testSlot()); !errors.Is(err, testCase.want) {
				test.Errorf("%v のはずが %v でした", testCase.want, err)
			}
		})
	}
}

// TestCipher_SlotBinding は、暗号文を別の置き場所に写すと復号に失敗することを確かめる。
func TestCipher_SlotBinding(test *testing.T) {
	cipher := newTestCipher(test, 1)
	sealed, err := cipher.Seal(NewValue("value"), testSlot())
	if err != nil {
		test.Fatal(err)
	}
	cases := []struct {
		name string
		slot Slot
	}{
		{"別の Workload", Slot{WorkloadID: "w-2", Version: 1, Kind: SlotEnv, Name: "TOKEN"}},
		{"別の版", Slot{WorkloadID: "w-1", Version: 2, Kind: SlotEnv, Name: "TOKEN"}},
		{"別の種類", Slot{WorkloadID: "w-1", Version: 1, Kind: SlotFile, Name: "TOKEN"}},
		{"別の名前", Slot{WorkloadID: "w-1", Version: 1, Kind: SlotEnv, Name: "OTHER"}},
		{"区切り文字をずらした組(w-1 と TOKEN を w と -1TOKEN にする)", Slot{WorkloadID: "w", Version: 1, Kind: SlotEnv, Name: "-1TOKEN"}},
	}
	for _, testCase := range cases {
		test.Run(testCase.name+"では復号に失敗する", func(test *testing.T) {
			if _, err := cipher.Open(sealed, testCase.slot); !errors.Is(err, ErrDecrypt) {
				test.Errorf("ErrDecrypt のはずが %v でした", err)
			}
		})
	}
	// 項目の境界をずらしても、同じ列にならない(長さを前に付けているため)
	boundaries := []struct{ left, right Slot }{
		{Slot{WorkloadID: "ab", Version: 1, Kind: SlotEnv, Name: "c"}, Slot{WorkloadID: "a", Version: 1, Kind: SlotEnv, Name: "bc"}},
		{Slot{WorkloadID: "w", Version: 1, Kind: "env", Name: "x"}, Slot{WorkloadID: "w", Version: 1, Kind: "en", Name: "vx"}},
		{Slot{WorkloadID: "w", Version: 1, Kind: "env", Name: ""}, Slot{WorkloadID: "w", Version: 1, Kind: "en", Name: "v"}},
	}
	for _, pair := range boundaries {
		if bytes.Equal(pair.left.encode(), pair.right.encode()) {
			test.Errorf("項目の境界が違う組の符号が同じです: %+v、%+v", pair.left, pair.right)
		}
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

// TestCipher_KeyID は、鍵の ID が、鍵の SHA-256 の先頭 8 バイトの 16 進数に固定されていることを確かめる。
// 期待値は、0x01 を 32 個並べた鍵の SHA-256 を、別に計算したもの。ID の決め方が変わると、DB の暗号文が読めなくなる。
func TestCipher_KeyID(test *testing.T) {
	first, second, third := newTestCipher(test, 1), newTestCipher(test, 1), newTestCipher(test, 2)
	if first.KeyID() != "72cd6e8422c407fb" {
		test.Errorf("鍵の ID が固定の値のはずが %q でした", first.KeyID())
	}
	if first.KeyID() != second.KeyID() || first.KeyID() == third.KeyID() {
		test.Error("鍵の ID が鍵から決まっていません")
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
	if _, err := cipher.Seal(NewValue("value"), testSlot()); err == nil {
		test.Error("乱数が取れないのに暗号化できてしまいました")
	}
}
