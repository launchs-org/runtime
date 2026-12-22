package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// fingerprintLength は、版ごとの ConfigMap と Secret の名前に足す、SHA-256 の 16 進数の桁数。
const fingerprintLength = 8

// Fingerprint は、保存した Spec の行(暗号文のまま、作った時刻を含む)の SHA-256 の先頭 8 文字を返す。
// ConfigMap と Secret の名前に足すための値。DB を古いバックアップから戻すと、同じ版の番号が違う中身で使われることがあり、
// 名前が同じだと、クラスタに残っている古い ConfigMap と Secret を「作ってある」と取り違えるため。
// 秘密の値の平文からは作らない(名前から推測されないように)。暗号文は、秘密の値ごとに毎回違うので、同じ値でも名前は変わる。
//
// 符号化は、構造体の順番どおりの JSON にする(map の順番に頼らず、読むたびに同じ結果になる)。
// env や files の並び順は、保存された順のまま(並べ替えない)。DB の jsonb は並び順を変えない。
func (record SpecRecord) Fingerprint(version int) string {
	encoded, err := json.Marshal(struct {
		Version   int
		Row       SpecRecord
		CreatedAt string
	}{version, record.withoutTime(), record.CreatedAt.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		// 文字列と数だけの構造体なので、起きない。起きても、名前に何も足さないより、固定の値にして続ける
		return "00000000"
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])[:fingerprintLength]
}

// withoutTime は、作った時刻を除いた行を返す(時刻は、別の項目に決まった書き方で入れるため)。
func (record SpecRecord) withoutTime() SpecRecord {
	record.CreatedAt = time.Time{}
	return record
}
