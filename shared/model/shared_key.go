package model

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
)

// MinSharedKeyLength は、共有の鍵の最小の長さ。
// 推測や総当たりで当てられないよう、ランダムな 32 文字以上を求める。
const MinSharedKeyLength = 32

// SharedKey は、機械どうしの認証に使う、環境変数で1つ渡される鍵(PaaS の鍵、logger の受け取りの鍵)。
// 比べるときに時間の差から中身を推測されないよう、値はハッシュにして持ち、一定時間で比べる。
// 同じ決まりを、鍵ごとに写さないよう、全員が使う shared に置く。
type SharedKey struct {
	digest [sha256.Size]byte
}

// NewSharedKey は共有の鍵を作る。短すぎる鍵は、当てられやすいので断る。
// envName は、エラーの文で、どの環境変数が間違いかを伝えるための名前。鍵そのものはエラーに入れない(ログに出さないため)。
func NewSharedKey(envName, value string) (SharedKey, error) {
	if len(value) < MinSharedKeyLength {
		return SharedKey{}, fmt.Errorf("%s は %d 文字以上にしてください(今は %d 文字)", envName, MinSharedKeyLength, len(value))
	}
	return SharedKey{digest: sha256.Sum256([]byte(value))}, nil
}

// Matches は送られた鍵が同じかを返す。
// 長さが違っても比べる時間が変わらないよう、ハッシュどうしを一定時間で比べる。
// 空の鍵は、鍵が送られていないということなので、常に一致しない。
func (key SharedKey) Matches(token string) bool {
	if token == "" {
		return false
	}
	tokenDigest := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(key.digest[:], tokenDigest[:]) == 1
}
