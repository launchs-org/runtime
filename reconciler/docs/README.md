# reconciler

DB の「あるべき状態」を Kubernetes に反映するサービス(DB → Kubernetes)。役割は `dev-docs/concepts.md` の「状態の合わせ方」にある。

- 複数台で動かしてよい。PostgreSQL のロック(`pg_advisory_lock`)で選んだリーダーの1台だけが仕事をする。
- 起動時と、リーダーになるたびに、DB に記録したクラスタと接続先が同じかを確かめ、違えば何もせずに止まる。
- 仕事(Tenant、Workload などの反映)は、段階 1 以降で足す(`dev-docs/plan.md`)。

## 環境変数

| 名前 | 内容 |
|---|---|
| `DATABASE_URL` | PostgreSQL の接続文字列(必須) |
| `KUBECONFIG` | kubeconfig のパス。無ければ Pod の ServiceAccount を使う |
| `KUBE_CONTEXT` | kubeconfig のコンテキスト。空なら current-context |
| `RECONCILE_INTERVAL` | DB とクラスタを見比べる間隔。既定 `3s` |
