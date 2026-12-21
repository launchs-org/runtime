// Package shared は、実行基盤の複数のサービスで使うものをまとめたモジュール。
//
//   - model: サービスで共有するモデル
//   - kube: Kubernetes への接続
//   - database: PostgreSQL への接続、リーダーの選出、クラスタの確認
//
// このパッケージ自体には何も無い。モジュールの説明と、依存の脆弱性の確認
// (govulncheck -scan module は、モジュールの根にパッケージが要る)のために置く。
package shared
