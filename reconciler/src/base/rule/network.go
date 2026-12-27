package rule

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// metadataCIDR は、クラウドのメタデータのアドレス。
// 指定が無くても必ず塞ぐ。認証情報を取られる入口になるため。
const metadataCIDR = "169.254.169.254/32"

// NetworkRules は、Tenant の通信の制限の決まり。クラスタごとに値が違うので、環境変数で受け取る。
type NetworkRules struct {
	ingressNamespace string
	blocked          []netip.Prefix
	api              APIAccess
	allowed          []Destination // 追加で通信を許す、クラスタの中の宛先
}

// NewNetworkRules は、通信の制限の決まりを作る。
//
//   - ingressNamespace: Ingress コントローラーの namespace。Route を使えるよう、ここからの通信は許す
//   - api: 実行基盤の API への行き方。api_permissions のある Workload からの通信だけを許す
//   - blockedCIDRs: Tenant から出ていく通信で塞ぐアドレスの範囲(Pod、Service、ノードの範囲)。1つ以上が必須
//
// 範囲が無いまま動かすと、他の Tenant や kube-system に届く穴が開くので、断る。
// メタデータのアドレスは、指定が無くても必ず加える。
func NewNetworkRules(ingressNamespace string, blockedCIDRs []string, api APIAccess) (NetworkRules, error) {
	if ingressNamespace == "" {
		return NetworkRules{}, errors.New("Ingress コントローラーの namespace が空です")
	}
	// 宛先が空の許可は、Kubernetes では「どこへでも」になるので、必ず断る
	if len(api.cidrs) == 0 && api.namespace == "" {
		return NetworkRules{}, errors.New("API への通信を許す宛先が1つもありません")
	}
	if len(blockedCIDRs) == 0 {
		return NetworkRules{}, errors.New("塞ぐアドレスの範囲が1つもありません")
	}
	prefixes := make([]netip.Prefix, 0, len(blockedCIDRs)+1)
	for _, raw := range append(slices.Clone(blockedCIDRs), metadataCIDR) {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return NetworkRules{}, fmt.Errorf("アドレスの範囲 %q が読めません: %w", raw, err)
		}
		// 10.1.2.3/8 のような、ホスト部が残った書き方は、意図と違う範囲になりやすいので、正規の形にそろえる
		prefixes = append(prefixes, prefix.Masked())
	}
	slices.SortFunc(prefixes, func(left, right netip.Prefix) int {
		if order := left.Addr().Compare(right.Addr()); order != 0 {
			return order
		}
		return left.Bits() - right.Bits()
	})
	return NetworkRules{ingressNamespace: ingressNamespace, blocked: slices.Compact(prefixes), api: api}, nil
}

// IngressNamespace は、Ingress コントローラーの namespace を返す。
func (rules NetworkRules) IngressNamespace() string {
	return rules.ingressNamespace
}

// BlockedCIDRs は、塞ぐアドレスの範囲(メタデータを含み、重複を除き、並び順が決まったもの)を返す。
// 並び順が決まっているので、同じ入力から同じ manifest(同じハッシュ)ができる。
func (rules NetworkRules) BlockedCIDRs() []netip.Prefix {
	return slices.Clone(rules.blocked)
}

// API は、実行基盤の API への行き方を返す。
func (rules NetworkRules) API() APIAccess {
	return rules.api
}
