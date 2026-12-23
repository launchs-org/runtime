package model

import (
	"errors"

	"github.com/launchs-org/runner/base/rule"
)

// ErrNameTaken は、同じ name が Tenant の中に既にあることを表す(削除中のものも含む。API では 409 name_taken)。
var ErrNameTaken = errors.New("同じ name が既にあります")

// Name は、Workload とポートの name。DNS のラベルの決まりに合わせる。
// Kubernetes のものの名前と DNS 名にそのまま使うので、使える文字を最初から絞る。
type Name string

// NewName は name を確かめて作る。field は不正のときに示す項目の場所。
func NewName(field, raw string) (Name, error) {
	if message := rule.Name(raw); message != "" {
		return "", rule.NewInputError(field, message)
	}
	return Name(raw), nil
}

// String は name の文字列を返す。
func (name Name) String() string {
	return string(name)
}
