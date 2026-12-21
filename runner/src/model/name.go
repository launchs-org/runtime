package model

import "errors"

// maxNameLength は、Workload と Volume とポートの name の最大の長さ(DNS のラベルの上限)。
const maxNameLength = 63

// ErrNameTaken は、同じ name が Tenant の中に既にあることを表す(削除中のものも含む。API では 409 name_taken)。
var ErrNameTaken = errors.New("同じ name が既にあります")

// Name は、Workload とポートの name。DNS のラベルの決まりに合わせる。
// Kubernetes のものの名前と DNS 名にそのまま使うので、使える文字を最初から絞る。
type Name string

// NewName は name を確かめて作る。field は不正のときに示す項目の場所。
func NewName(field, raw string) (Name, error) {
	if message := nameProblem(raw); message != "" {
		return "", newInputError(field, message)
	}
	return Name(raw), nil
}

// nameProblem は、name の決まりを破っている理由を返す。守っていれば空。
// 正規表現を使わないのは、末尾の改行を `$` が見逃す書き方の間違いを避けるため。
func nameProblem(raw string) string {
	if raw == "" || len(raw) > maxNameLength {
		return "1 文字以上 63 文字以下にしてください"
	}
	for index := range len(raw) {
		char := raw[index]
		isLower := char >= 'a' && char <= 'z'
		isDigit := char >= '0' && char <= '9'
		switch {
		case index == 0 && !isLower:
			return "英小文字で始めてください"
		case !isLower && !isDigit && char != '-':
			return "英小文字、数字、- だけを使ってください"
		}
	}
	if raw[len(raw)-1] == '-' {
		return "- で終わらないでください"
	}
	return ""
}

// String は name の文字列を返す。
func (name Name) String() string {
	return string(name)
}
