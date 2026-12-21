package main

// isHealthcheck は、コンテナのヘルスチェック(`reconciler healthcheck`)として起動されたかを返す。
// distroless のイメージにはシェルも curl も無いので、バイナリ自身にヘルスチェックを持たせる。
// 確かめるのは、DB に接続でき、DB に記録したクラスタと今のクラスタが同じこと。
// リーダーかどうかは見ない(待機している台も正常なため)。
func isHealthcheck(args []string) bool {
	return len(args) > 0 && args[0] == "healthcheck"
}
