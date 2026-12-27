package model

// Protocol は、ポートの protocol。http と tcp は、どちらも TCP で通信する。
// runner が検証して保存し、reconciler が Service にするので、同じ意味で使えるよう shared に置く。
type Protocol string

const (
	// ProtocolHTTP は、Route で外に出せる TCP のポート。
	ProtocolHTTP Protocol = "http"
	// ProtocolTCP は、同じ Tenant の中だけで使う TCP のポート。
	ProtocolTCP Protocol = "tcp"
	// ProtocolUDP は、同じ Tenant の中だけで使う UDP のポート。
	ProtocolUDP Protocol = "udp"
)

// Transport は、L4 のプロトコル(tcp か udp)を返す。http と tcp は同じ TCP なので、同じ番号は同時に使えない。
func (protocol Protocol) Transport() string {
	if protocol == ProtocolUDP {
		return "udp"
	}
	return "tcp"
}

// EnvRecord は、DB の specs.env(jsonb)の1項目。runner が書き、reconciler が読むので、形をここに1つだけ置く。
// 秘密の値は、value ではなく暗号文(ciphertext と key_id)を持ち、Value は nil になる(平文が DB に入らないようにするため)。
type EnvRecord struct {
	Name       string  `json:"name"`
	Value      *string `json:"value,omitempty"`
	Secret     bool    `json:"secret,omitempty"`
	Ciphertext string  `json:"ciphertext,omitempty"`
	KeyID      string  `json:"key_id,omitempty"`
}

// FileRecord は、DB の specs.files(jsonb)の1項目。env と同じ形で、value が content になる。
type FileRecord struct {
	Path       string  `json:"path"`
	Content    *string `json:"content,omitempty"`
	Secret     bool    `json:"secret,omitempty"`
	Ciphertext string  `json:"ciphertext,omitempty"`
	KeyID      string  `json:"key_id,omitempty"`
}

// PortRecord は、DB の specs.ports(jsonb)の1項目。
type PortRecord struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// PermissionRecord は、DB の api_permissions(jsonb)の1項目。runner が書き、reconciler は有無だけを見る。
type PermissionRecord struct {
	Action   string `json:"action"`
	Workload string `json:"workload"`
}

// ImagePullAuthRecord は、DB の specs.image_pull_auth(jsonb)。非公開のレジストリからイメージを取る認証情報。
// password は暗号文(ciphertext と key_id)だけを持つ(平文が DB に入らないようにするため)。
type ImagePullAuthRecord struct {
	Username   string `json:"username"`
	Ciphertext string `json:"ciphertext"`
	KeyID      string `json:"key_id"`
}
