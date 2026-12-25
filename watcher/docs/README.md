# watcher

Kubernetes の状態を読んで DB に書き戻すサービス(Kubernetes → DB)。役割は `dev-docs/concepts.md` の「状態の合わせ方」にある。Kubernetes の権限は読むだけ。

- 複数台で動かしてよい。PostgreSQL のロック(`pg_advisory_lock`)で選んだリーダーの1台だけが仕事をする。
- 起動時と、リーダーになるたびに、DB に記録したクラスタと接続先が同じかを確かめ、違えば何もせずに止まる。
- 仕事: Tenant の状態と、Workload の状態(`status`、`ready_count`、`observed_spec_version`、`observed_generation`)の書き戻し、消え終わった行の削除。読むのは Deployment と Pod だけ。判断のしかたは `dev-docs/architecture.md` の「Workload の反映(段階 2b)」にある。
- 持ち主(managed-by と workload-id)の違う同じ名前のものは、行を消さずに失敗にする。job の結果の記録は段階 4。

## 環境変数

| 名前 | 内容 |
|---|---|
| `DATABASE_URL` | PostgreSQL の接続文字列(必須) |
| `KUBECONFIG` | kubeconfig のパス。無ければ Pod の ServiceAccount を使う |
| `KUBE_CONTEXT` | kubeconfig のコンテキスト。空なら current-context。reconciler と同じクラスタを見ること |
| `WATCH_INTERVAL` | クラスタの状態を読んで DB に書き戻す間隔。既定 `3s` |
| `USAGE_INTERVAL` / `USAGE_RETENTION_DAYS` | 使用量を見に行く間隔(既定 `5s`)と、残す日数(既定 `7`) |
| `KUBELET_CA_FILE` / `KUBELET_INSECURE_TLS` | kubelet の証明書の確かめ方。既定は、API サーバーと同じ CA で確かめる |
