package rule

// maxNameLength は、name の最大の長さ(DNS のラベルの上限)。
const maxNameLength = 63

// Name は、name の決まりを破っている理由を返す。守っていれば空。
// 正規表現を使わないのは、末尾の改行を `$` が見逃す書き方の間違いを避けるため。
func Name(raw string) string {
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
