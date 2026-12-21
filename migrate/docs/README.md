# migrate

runner、reconciler、watcher、logger より先に1回だけ動かし、終わったら終了する初期化の処理。

1. DB のマイグレーション(`migration/` の番号付きの SQL)を、goose で順に適用する。
2. つないでいるクラスタの ID(kube-system の namespace の UID)を取り出す。
3. DB にまだ記録が無ければ記録する。既に記録があれば、同じクラスタかを確かめ、違えば失敗する。

作り方の移行(manifest の置き換え)は、段階 9 で足す(`dev-docs/plan.md`)。

## 環境変数

| 名前 | 内容 |
|---|---|
| `DATABASE_URL` | PostgreSQL の接続文字列(必須) |
| `KUBECONFIG` | kubeconfig のパス。無ければ Pod の ServiceAccount を使う |
| `KUBE_CONTEXT` | kubeconfig のコンテキスト。空なら current-context |

## マイグレーションを足すとき

- `migration/` に `番号_名前.sql` を足す(番号は前のものより大きくする)。`-- +goose Up` と `-- +goose Down` を書く。
- 適用済みの SQL は書き換えない。直したいときは、新しい番号の SQL を足す。
- テーブルの形は `dev-docs/database.md` に合わせ、変えたら database.md も直す。
