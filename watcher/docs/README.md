# watcher

Kubernetes の状態を読んで DB に書き戻すサービス(Kubernetes → DB)。役割は `dev-docs/concepts.md` の「状態の合わせ方」にある。Kubernetes の権限は読むだけ。

- 複数台で動かしてよい。PostgreSQL のロック(`pg_advisory_lock`)で選んだリーダーの1台だけが仕事をする。
- 起動時と、リーダーになるたびに、DB に記録したクラスタと接続先が同じかを確かめ、違えば何もせずに止まる。
- 仕事(状態の判断、job の結果の記録、削除の完了の確認)は、段階 1 以降で足す(`dev-docs/plan.md`)。

## 環境変数

| 名前 | 内容 |
|---|---|
| `DATABASE_URL` | PostgreSQL の接続文字列(必須) |
| `KUBECONFIG` | kubeconfig のパス。無ければ Pod の ServiceAccount を使う |
| `KUBE_CONTEXT` | kubeconfig のコンテキスト。空なら current-context。reconciler と同じクラスタを見ること |
| `WATCH_INTERVAL` | クラスタの状態を読んで DB に書き戻す間隔。既定 `3s` |
