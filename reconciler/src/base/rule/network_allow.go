package rule

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Destination は、Tenant から追加で通信を許す、クラスタの中の宛先(namespace と TCP のポート)。
type Destination struct {
	namespace string
	port      int
}

// Namespace は、宛先の namespace を返す。
func (destination Destination) Namespace() string { return destination.namespace }

// Port は、宛先の Pod の TCP のポートを返す。
func (destination Destination) Port() int { return destination.port }

// WithAllowed は、追加の宛先を持つ決まりを返す。書き方は `namespace:port`。
//
// Tenant はクラスタの中に出られないので、クラスタの中に置いたレジストリなどに、ジョブが届くようにするためのもの。
// すべての Tenant のすべての Pod に効くので、認証のある宛先だけを足す。
// NetworkPolicy のポートは Pod の側の番号なので、Service の番号と違うときは、Pod の番号を書く。
// 書き方の誤りは、黙って捨てずにエラーにする(開いたつもりで開いていない、に気づけるように)。
func (rules NetworkRules) WithAllowed(raw []string) (NetworkRules, error) {
	destinations := make([]Destination, 0, len(raw))
	for _, text := range raw {
		namespace, portText, found := strings.Cut(text, ":")
		port, err := strconv.Atoi(portText)
		if !found || !isNamespaceName(namespace) || err != nil || port < 1 || port > 65535 {
			return NetworkRules{}, fmt.Errorf("追加の宛先 %q は `namespace:port` の形にしてください", text)
		}
		destinations = append(destinations, Destination{namespace: namespace, port: port})
	}
	// 並び順と重複をそろえる。同じ指定から同じ manifest ができるように
	slices.SortFunc(destinations, func(left, right Destination) int {
		if order := strings.Compare(left.namespace, right.namespace); order != 0 {
			return order
		}
		return left.port - right.port
	})
	rules.allowed = slices.Compact(destinations)
	return rules, nil
}

// Allowed は、追加で通信を許す宛先を返す。
func (rules NetworkRules) Allowed() []Destination { return slices.Clone(rules.allowed) }

// isNamespaceName は、Kubernetes の namespace の名前の形(英小文字、数字、- で 63 文字以内)かを返す。
func isNamespaceName(name string) bool {
	if name == "" || len(name) > 63 || name[0] == '-' || name[len(name)-1] == '-' {
		return false
	}
	return !strings.ContainsFunc(name, func(char rune) bool {
		return (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-'
	})
}
