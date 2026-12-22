package secret

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"github.com/google/uuid"
)

const (
	// apiTokenPrefix は、Workload の鍵の文字列の先頭。漏れたときに、何の鍵かが見て分かるようにするため。
	apiTokenPrefix = "lk"
	// derivationPurpose は、暗号化の鍵から、Workload の鍵を作るための鍵を導くときの、用途の名前。
	// 同じ鍵を、暗号化と鍵作りの両方にそのまま使わないため。
	derivationPurpose = "launchs.org/workload-api-token/v1"
)

// APIToken は、鍵の ID から、Workload の鍵の文字列 `lk_<鍵の ID>_<32 バイトの base64url>` を作る。
//
// 同じ ID なら、いつも同じ鍵になる。reconciler は Kubernetes の Secret を読めないので、乱数にすると、Secret を作れなかったときや
// 消されたときに、同じ鍵を渡し直せないため。暗号化の鍵を知らなければ、鍵の ID が分かっても作れない。
func (cipher *Cipher) APIToken(id string) Value {
	mac := hmac.New(sha256.New, []byte(cipher.tokenKey.Reveal()))
	mac.Write([]byte(id)) // hash への書き込みは失敗しない
	return NewValue(strings.Join([]string{apiTokenPrefix, id, base64.RawURLEncoding.EncodeToString(mac.Sum(nil))}, "_"))
}

// deriveTokenKey は、暗号化の鍵から、Workload の鍵を作るための鍵を導く。
func deriveTokenKey(key []byte) Value {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(derivationPurpose)) // hash への書き込みは失敗しない
	return NewValue(string(mac.Sum(nil)))
}

// ParseAPIToken は、送られた文字列から鍵の ID を取り出す。Workload の鍵の形でなければ false。
// 形だけを見るので、正しい鍵かは、ID で探した行のハッシュと MatchesAPIToken で確かめる。
func ParseAPIToken(token string) (id string, ok bool) {
	// base64url には _ が入るので、前から2つだけで区切る
	parts := strings.SplitN(token, "_", 3)
	if len(parts) != 3 || parts[0] != apiTokenPrefix {
		return "", false
	}
	// uuid.Parse は、波括弧つきなどほかの書き方も通すので、決まった形に戻して同じかを見る
	parsed, err := uuid.Parse(parts[1])
	if err != nil || parsed.String() != parts[1] {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(raw) != sha256.Size {
		return "", false
	}
	return parts[1], true
}

// HashAPIToken は、DB に持つ、鍵のハッシュを返す。鍵は十分に長く、推測できない値なので、遅いハッシュは使わない。
func HashAPIToken(token string) []byte {
	digest := sha256.Sum256([]byte(token))
	return digest[:]
}

// MatchesAPIToken は、鍵が、DB にあるハッシュのものかを、一定の時間で比べる。
func MatchesAPIToken(token string, hash []byte) bool {
	return subtle.ConstantTimeCompare(HashAPIToken(token), hash) == 1
}
