package rule

import (
	"errors"
	"fmt"
	"regexp"
)

// ErrInvalidClusterDomain は、クラスタのドメインの形が正しくないことを表す。
var ErrInvalidClusterDomain = errors.New("クラスタのドメインの形が正しくありません")

// clusterDomainPattern は、DNS の名前(英小文字、数字、ハイフンを、点で区切ったもの)の形。
var clusterDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// ClusterDomain は、クラスタの中の DNS のドメイン(多くは cluster.local)。
// クラスタを作るときに変えられ、違う値で組み立てたアドレスは引けないので、設定で渡す。
type ClusterDomain struct {
	value string
}

// NewClusterDomain は、文字列から ClusterDomain を作る。
func NewClusterDomain(raw string) (ClusterDomain, error) {
	if len(raw) > 253 || !clusterDomainPattern.MatchString(raw) {
		return ClusterDomain{}, fmt.Errorf("%w(例: cluster.local): %q", ErrInvalidClusterDomain, raw)
	}
	return ClusterDomain{value: raw}, nil
}

// String は文字列を返す。
func (domain ClusterDomain) String() string { return domain.value }
