package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	sharedmodel "github.com/launchs-org/shared/model"
)

// fingerprintLength は、版ごとの ConfigMap と Secret の名前に足す、SHA-256 の 16 進数の桁数。
const fingerprintLength = 8

// Fingerprint は、版、作った時刻、env、files(暗号文のまま)の SHA-256 の先頭 8 文字を返す。
// ConfigMap と Secret の名前に足すための値。DB を古いバックアップから戻すと、同じ版の番号が違う中身で使われることがあり、
// 名前が同じだと、クラスタに残っている古い ConfigMap と Secret を「作ってある」と取り違えるため。
// 秘密の値の平文からは作らない(名前から推測されないように)。暗号文は、秘密の値ごとに毎回違うので、同じ値でも名前は変わる。
//
// ほかの項目(イメージ、ポートなど)は入れない。後の段階で Spec に項目を足しただけで、動いている全 Workload の
// ConfigMap と Secret の名前が変わり、一斉に再起動になるのを避けるため。ConfigMap と Secret に入るのは env と files だけで、
// ほかの項目が変わるときは版が変わる。
//
// 符号化は、構造体の順番どおりの JSON にする(map の順番に頼らず、読むたびに同じ結果になる)。
// env や files の並び順は、保存された順のまま(並べ替えない)。DB の jsonb は並び順を変えない。
// 符号化に失敗したら、固定の値にせず、エラーを返す。名前を取り違えないための値なので、黙って同じ値にそろえてはいけないため。
func (record SpecRecord) Fingerprint(version int) (string, error) {
	encoded, err := json.Marshal(struct {
		Version   int
		CreatedAt string
		Env       []sharedmodel.EnvRecord
		Files     []sharedmodel.FileRecord
	}{version, record.CreatedAt.UTC().Format(time.RFC3339Nano), record.Env, record.Files})
	if err != nil {
		return "", fmt.Errorf("Spec の指紋の符号化: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])[:fingerprintLength], nil
}
