# logger

各ノードの Fluent Bit からコンテナのログ(標準出力と標準エラー)を受け取って、DB の `logs` テーブルに書くサービス。役割は `dev-docs/concepts.md` の「ログ」、仕様は `dev-docs/specs/07-logs.md` にある。Kubernetes は使わない(権限も、kubeconfig も、クラスタの確認も無い)。

- 受け取りは全台で行う。リーダー(PostgreSQL のロックで選んだ1台)だけが、パーティションの作成と、古いログと消した Tenant のログの片付けを行う。
- `POST /ingest`: `Authorization: Bearer <LOGGER_INGEST_KEY>` と、JSON の配列(1件は `time`、`stream`、`message`、`instance`、`managed_by`、`tenant_id`、`workload_id`、`spec_version`)。書けたら 200、鍵が違えば 401、JSON の配列として読めなければ 400(送り直しても直らない)、16MiB か 10 万件を超えたら 413、DB に書けなければ 503(送り直してもらう)。
- `GET /healthz`: 認証なし。DB に接続できれば 200。
- 受け取った中身(利用者のログ)は、logger 自身のログ、エラー、トレースに出さない。

## 環境変数

| 名前 | 内容 |
|---|---|
| `DATABASE_URL` | PostgreSQL の接続文字列(必須) |
| `LOGGER_INGEST_KEY` | 受け取りの鍵。32 文字以上(必須) |
| `ADDR` | 待ち受けアドレス。既定 `127.0.0.1:8081`(コンテナでは `0.0.0.0:8080`) |
| `LOG_MAX_LINE_BYTES` | 1行の長さの上限(バイト)。既定 `65536` |
| `LOG_RETENTION_DAYS` | 保存期間(日)。既定 `7` |
| `LOGGER_MAINTENANCE_INTERVAL` | 片付けの間隔。既定 `10m` |
