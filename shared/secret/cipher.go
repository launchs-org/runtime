package secret

import (
	"crypto/aes"
	stdcipher "crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// keyLength は、暗号化の鍵の長さ(バイト)。AES-256。
const keyLength = 32

// keyIDLength は、鍵の ID に使う、鍵の SHA-256 の先頭のバイト数。
const keyIDLength = 8

var (
	// ErrInvalidKey は、鍵が base64 で 32 バイトでないことを表す。エラーの文に鍵の値は入れない。
	ErrInvalidKey = errors.New("暗号化の鍵は base64 で 32 バイトにしてください")
	// ErrUnknownKey は、暗号文が、この鍵とは違う鍵(鍵の ID が違う)で暗号化されていることを表す。
	ErrUnknownKey = errors.New("知らない鍵で暗号化された値です")
	// ErrDecrypt は、暗号文が壊れているか、改ざんされていて、復号できないことを表す。
	ErrDecrypt = errors.New("暗号文を復号できません")
)

// Sealed は、暗号化した値。DB にはこの形で保存する。
type Sealed struct {
	Ciphertext string // nonce を先頭に付けた暗号文を base64 にしたもの
	KeyID      string // 暗号化に使った鍵の ID。鍵の入れ替えを後で足せるようにするため
}

// Cipher は AES-GCM で秘密の値を暗号化と復号する。
type Cipher struct {
	aead     stdcipher.AEAD
	keyID    string
	tokenKey Value     // Workload の鍵(APIToken)を作るための鍵。Cipher を出力しても見えないよう、秘密の値の型で持つ
	random   io.Reader // nonce の元になる乱数。本番は crypto/rand
}

// NewCipher は、base64 の鍵から Cipher を作る。32 バイトでなければ ErrInvalidKey。
// 鍵の ID は鍵の SHA-256 の先頭 8 バイトの 16 進数にする。ID を別に設定させると鍵と食い違う設定ができてしまうため。
// 鍵は無作為な 32 バイトなので、ハッシュの一部が見えても鍵は分からない。
func NewCipher(encodedKey string) (*Cipher, error) {
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != keyLength {
		return nil, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalidKey
	}
	aead, err := stdcipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("AES-GCM の準備: %w", err)
	}
	digest := sha256.Sum256(key)
	return &Cipher{aead: aead, keyID: hex.EncodeToString(digest[:keyIDLength]), tokenKey: deriveTokenKey(key), random: rand.Reader}, nil
}

// KeyID は、この鍵の ID を返す。
func (cipher *Cipher) KeyID() string {
	return cipher.keyID
}

// Seal は値を、置き場所に結び付けて暗号化する。nonce は毎回乱数で作るので、同じ値でも暗号文は毎回違う(同じ値かが暗号文から分からないようにするため)。
func (cipher *Cipher) Seal(value Value, slot Slot) (Sealed, error) {
	nonce := make([]byte, cipher.aead.NonceSize())
	if _, err := io.ReadFull(cipher.random, nonce); err != nil {
		return Sealed{}, fmt.Errorf("nonce の作成: %w", err)
	}
	// nonce を先頭に付けると、復号のときに別に持たなくてよい
	sealed := cipher.aead.Seal(nonce, nonce, []byte(value.Reveal()), cipher.additionalData(slot))
	return Sealed{Ciphertext: base64.StdEncoding.EncodeToString(sealed), KeyID: cipher.keyID}, nil
}

// additionalData は、暗号文の認証の対象に入れる値(鍵の ID と置き場所)を返す。
// 置き場所が違えば認証に失敗するので、暗号文を別の場所に写しても復号できない。
func (cipher *Cipher) additionalData(slot Slot) []byte {
	return append([]byte(cipher.keyID), slot.encode()...)
}

// Open は暗号文を、置き場所を確かめて復号する。鍵の ID が違えば ErrUnknownKey、壊れているか置き場所が違えば ErrDecrypt。
// どちらのエラーにも、値も鍵も入れない。
func (cipher *Cipher) Open(sealed Sealed, slot Slot) (Value, error) {
	if sealed.KeyID != cipher.keyID {
		return Value{}, ErrUnknownKey
	}
	raw, err := base64.StdEncoding.DecodeString(sealed.Ciphertext)
	if err != nil || len(raw) < cipher.aead.NonceSize()+cipher.aead.Overhead() {
		return Value{}, ErrDecrypt
	}
	nonce, body := raw[:cipher.aead.NonceSize()], raw[cipher.aead.NonceSize():]
	plain, err := cipher.aead.Open(nil, nonce, body, cipher.additionalData(slot))
	if err != nil {
		return Value{}, ErrDecrypt
	}
	return NewValue(string(plain)), nil
}
