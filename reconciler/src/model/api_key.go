package model

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"github.com/launchs-org/shared/secret"
)

// ErrAPIKeyMismatch は、DB にある鍵のハッシュが、今の暗号化の鍵から作る鍵のものと違うことを表す(暗号化の鍵を変えたとき)。
var ErrAPIKeyMismatch = errors.New("Workload の鍵を作り直せません(暗号化の鍵が、鍵を作ったときと違います)")

// APIKey は、Workload に渡す、実行基盤の API の鍵。
type APIKey struct {
	ID    string
	Token secret.Value
	URL   string // 実行基盤の API の URL
	// Err は、Token を作れなかった理由。Secret を作る回だけを失敗にするため、ここに持つ
	// (秘密の値の復号と同じく、台数を減らす回などを止めないため)。
	Err error
}

// APIKeyRecord は、DB の workload_api_keys の、使える鍵の1行。鍵そのものは無く、ハッシュだけ。
type APIKeyRecord struct {
	ID        string
	TokenHash []byte
}

// namespacePattern は、namespace の名前(DNS のラベル)の形。
var namespacePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// APIAccess は、Workload から実行基盤の API への行き方。URL の名前と、通信を許す宛先は、クラスタごとに違うので環境変数で受け取る。
type APIAccess struct {
	url       string
	port      int
	cidrs     []netip.Prefix // 宛先のアドレスの範囲。namespace を指定したときは空
	namespace string         // 実行基盤が同じクラスタの中にあるときの、その namespace
}

// apiPort は、API の URL の形を確かめて、ポートを返す。
func apiPort(rawURL string) (int, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return 0, fmt.Errorf("API の URL は http://名前:番号 の形にしてください: %q", rawURL)
	}
	port := map[string]int{"http": 80, "https": 443}[parsed.Scheme]
	if parsed.Port() != "" {
		if port, err = strconv.Atoi(parsed.Port()); err != nil || port < 1 || port > 65535 {
			return 0, fmt.Errorf("API の URL のポートが正しくありません: %q", rawURL)
		}
	}
	return port, nil
}

// NewClusterAPIAccess は、実行基盤が同じクラスタの中(namespace)にあるときの行き方を作る。
// NetworkPolicy は、Service の IP を Pod の IP に変換した後で判断される。Pod の IP は変わるので、範囲ではなく、namespace と Pod のラベルで許す。
func NewClusterAPIAccess(rawURL, namespace string) (APIAccess, error) {
	port, err := apiPort(rawURL)
	if err != nil {
		return APIAccess{}, err
	}
	// 形の違う名前は、どの namespace にも当たらず、理由の分からないまま届かなくなるので、先に断る
	if len(namespace) > 63 || !namespacePattern.MatchString(namespace) {
		return APIAccess{}, fmt.Errorf("API の namespace の名前が正しくありません: %q", namespace)
	}
	return APIAccess{url: rawURL, port: port, namespace: namespace}, nil
}

// NewAPIAccess は、実行基盤がクラスタの外にあるときの行き方を、URL と、通信を許す宛先の範囲を確かめて作る。
func NewAPIAccess(rawURL string, cidrs []string) (APIAccess, error) {
	port, err := apiPort(rawURL)
	if err != nil {
		return APIAccess{}, err
	}
	if len(cidrs) == 0 {
		return APIAccess{}, errors.New("API への通信を許す範囲が1つもありません")
	}
	metadata := netip.MustParsePrefix(metadataCIDR)
	access := APIAccess{url: rawURL, port: port}
	for _, raw := range cidrs {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return APIAccess{}, fmt.Errorf("アドレスの範囲 %q が読めません: %w", raw, err)
		}
		// 許可は足し算なので、広い範囲を書くと、Tenant の決まりで塞いだ所(必ず塞ぐメタデータを含む)が開いてしまう
		if prefix.Bits() == 0 || prefix.Contains(metadata.Addr()) {
			return APIAccess{}, fmt.Errorf("API への通信を許す範囲 %q が広すぎます(API のアドレスだけにしてください)", raw)
		}
		access.cidrs = append(access.cidrs, prefix.Masked())
	}
	return access, nil
}

// URL は、Workload に渡す API の URL を返す。
func (access APIAccess) URL() string { return access.url }

// Port は、API のポートを返す。
func (access APIAccess) Port() int { return access.port }

// Namespace は、実行基盤が同じクラスタの中にあるときの namespace を返す。外にあるなら空。
func (access APIAccess) Namespace() string { return access.namespace }

// CIDRs は、API への通信を許す宛先の範囲を返す。
func (access APIAccess) CIDRs() []netip.Prefix { return slices.Clone(access.cidrs) }
