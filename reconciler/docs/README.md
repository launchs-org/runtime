# reconciler

DB の「あるべき状態」を Kubernetes に反映するサービス(DB → Kubernetes)。役割は `dev-docs/concepts.md` の「状態の合わせ方」にある。

- 複数台で動かしてよい。PostgreSQL のロック(`pg_advisory_lock`)で選んだリーダーの1台だけが仕事をする。
- 起動時と、リーダーになるたびに、DB に記録したクラスタと接続先が同じかを確かめ、違えば何もせずに止まる。
- 仕事: Tenant の反映(namespace、ResourceQuota、NetworkPolicy)と、Workload の反映(Deployment、ConfigMap、Secret、Service)。作る順番、差の見つけ方、復号のしかたは `dev-docs/architecture.md` の「Workload の反映(段階 2b)」にある。
- Kubernetes の更新は `update`(resourceVersion 付き)だけで、ConfigMap と Secret は読まない(`dev-docs/rbac.md`)。

## 環境変数

| 名前 | 内容 |
|---|---|
| `DATABASE_URL` | PostgreSQL の接続文字列(必須) |
| `KUBECONFIG` | kubeconfig のパス。無ければ Pod の ServiceAccount を使う |
| `KUBE_CONTEXT` | kubeconfig のコンテキスト。空なら current-context |
| `RECONCILE_INTERVAL` | DB とクラスタを見比べる間隔。既定 `3s` |
| `SECRET_ENCRYPTION_KEY` | 秘密の値を復号する鍵(base64 で 32 バイト。runner と同じ値。必須) |
| `RUNTIME_CLASS_NAME` | 利用者のコンテナを隔離する RuntimeClass の名前。空なら付けない(起動時に警告) |
| `LAUNCHS_API_URL` / `LAUNCHS_API_CIDRS` | Workload から見た実行基盤の API の URL と、通信を許すアドレスの範囲(必須) |
| `CLEANUP_INTERVAL` / `SPEC_HISTORY_LIMIT` | 片付けの間隔(既定 1m)と、Workload ごとに残す版の数(既定 10) |
| `MANIFEST_MIGRATION_PARALLEL` | `migrate-manifests` で、一度に置き換える Workload の数(既定 5) |
| `INGRESS_NAMESPACE` / `EGRESS_BLOCKED_CIDRS` | Tenant の通信の制限(必須) |
| `MAX_PODS_PER_TENANT` | Tenant の Pod の数の上限(ResourceQuota の `pods`)。既定 `50` |
