package secret

import "encoding/binary"

// SlotKind は、暗号文を置く場所の種類。
type SlotKind string

const (
	// SlotEnv は、環境変数の値。
	SlotEnv SlotKind = "env"
	// SlotFile は、ファイルの中身。
	SlotFile SlotKind = "file"
	// SlotImagePullAuth は、image_pull_auth の password。名前には username を入れる。
	SlotImagePullAuth SlotKind = "image_pull_auth"
)

// Slot は、暗号文を置く場所(どの Workload の、どの版の、env か file か image_pull_auth の、どの名前か)。
// 暗号化のときに認証の対象に入れ、復号のときに同じ場所でなければ失敗させる。
// DB に書ける相手が、別の Workload の暗号文を自分の Spec に写しても、復号できないようにするため。
type Slot struct {
	WorkloadID string
	Version    int
	Kind       SlotKind
	Name       string // env の名前か、file の path か、image_pull_auth の username
}

// encode は、場所を、区切り文字の衝突が起きない形(各項目の長さを前に付ける)のバイト列にする。
// 「a」と「bc」の組と、「ab」と「c」の組が、同じ列にならないようにするため。
func (slot Slot) encode() []byte {
	var out []byte
	appendField := func(field []byte) {
		out = binary.BigEndian.AppendUint32(out, uint32(len(field)))
		out = append(out, field...)
	}
	appendField([]byte(slot.WorkloadID))
	appendField(binary.BigEndian.AppendUint64(nil, uint64(slot.Version)))
	appendField([]byte(slot.Kind))
	appendField([]byte(slot.Name))
	return out
}
