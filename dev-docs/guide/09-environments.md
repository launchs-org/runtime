# 9. 環境と設定

最終更新: 2026-12-25 17:27 JST

[← ブランチから PR まで](08-workflow.md) | [目次](README.md) | [次: 本番に出す →](10-production.md)

- [環境の違い](#環境の違い)
- [普段の環境を使う](#普段の環境を使う)
- [ホストで直接動かす](#ホストで直接動かす)
- [環境変数](#環境変数)
- [監視のデータを見る](#監視のデータを見る)

## 環境の違い

| | 検証環境 | 普段の環境 | CI |
|---|---|---|---|
| 起動 | `task k3s:up` | `task up` | 自動 |
| つながるクラスタ | 使い捨ての k3s | **手元の kubeconfig の current-context** | 使い捨ての k3s |
| 実行基盤が動く所 | k3s の中(`launchs-system`) | Docker のコンテナ | k3s の中 |
| 設定 | `deploy/k3s/config` | `compose.yaml` + `.env` | 検証環境と同じ |
| API | `127.0.0.1:18080` | `127.0.0.1:8080` | - |
| logger | `127.0.0.1:18081` | `127.0.0.1:8081` | - |
| PostgreSQL | `127.0.0.1:15433` | `127.0.0.1:5433` | - |
| 止める | `task k3s:down`(データも消える) | `task down`(データは残る) | - |

迷ったら検証環境を使う。2 つは別のプロジェクトなので、同時に立てられる。

## 普段の環境を使う

本物のクラスタにつながることがあるので、必要なときだけ使う。先に接続先を確かめる。

```sh
kubectl --kubeconfig "${KUBECONFIG_PATH:-$HOME/.kube/config}" config current-context
```

`task up` が使うのは `KUBECONFIG_PATH`(無ければ `~/.kube/config`)で、シェルの `KUBECONFIG` は見ない。`.env` に `KUBECONFIG_PATH` や `KUBE_CONTEXT` を書いたときは、そちらが優先されるので、その値も確かめる。

リポジトリの根に `.env` を作る(Git には入らない)。次の 4 つは既定値が無く、書かないと、使うサービスが起動しない。

```sh
# openssl rand -base64 32 の結果
SECRET_ENCRYPTION_KEY=
# Pod、Service、ノードの範囲。例: 10.42.0.0/16,10.43.0.0/16
EGRESS_BLOCKED_CIDRS=
EGRESS_ALLOWED_DESTINATIONS=
LAUNCHS_API_URL=
LAUNCHS_API_CIDRS=
# openssl rand -hex 32 の結果
LOGGER_INGEST_KEY=
# Ingress コントローラーの namespace
INGRESS_NAMESPACE=
# 任意。使うコンテキストを固定するときだけ、行頭の # を外す
# KUBE_CONTEXT=
```

値と同じ行にコメントを書かない。値が空だと、コメントの文字がそのまま値になる。

`task up` の後、ログの「Kubernetes 接続先」が思ったとおりかを必ず見る。クラスタを変えると、DB に記録したクラスタと合わずに止まる。これは取り違えを防ぐためで、故障ではない。

## ホストで直接動かす

デバッガを使いたいときなど。設定は根の `.env` と、そのサービスの `.env` から読まれ、つながる先は普段の環境と違うことがある(こちらはシェルの `KUBECONFIG` に従い、`KUBECONFIG_PATH` は見ない)。起動のログの「Kubernetes 接続先」を見る。

```sh
task runner:run      # reconciler:run、watcher:run、migrate:run もある
```

## 環境変数

「必須」は、無いとサービスが起動しない。compose が値を渡すものもある。

普段の環境(`task up`)では、必須のものと鍵はリポジトリの根の `.env` に、既定値のあるものを変えたいときは、そのサービスの `.env`(`runner/.env` など)に書く。どちらも Git には入らない。`KUBE_CONTEXT` は全サービスで同じにするので、既定値はあるが根の `.env` に書く。効かない場所に書いた設定があると、`task up` が名前を出して止まる(`tools/check_env.py`)。

### 共通

| 名前 | 既定 | 内容 |
|---|---|---|
| `DATABASE_URL` | 必須 | PostgreSQL の接続文字列 |
| `KUBECONFIG` | 無ければ Pod の ServiceAccount | kubeconfig の場所 |
| `KUBE_CONTEXT` | current-context | 使うコンテキスト。全サービスで同じにする |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | 空(送らない) | 監視のデータの送り先。HTTP(4318)だけ |
| `OTEL_SERVICE_NAME` | サービスの名前 | 監視に出す名前 |

### runner

| 名前 | 既定 | 内容 |
|---|---|---|
| `ADDR` | `127.0.0.1:8080` | 待ち受ける場所 |
| `PAAS_API_KEY` | 必須 | API の鍵。32 文字以上 |
| `SECRET_ENCRYPTION_KEY` | 必須 | 秘密の値を暗号化する鍵。base64 で 32 バイト |
| `REGISTRY_ALLOWED_CIDRS` | 空 | 内部のアドレスのうち、レジストリとして接続を許す範囲 |
| `MAX_COUNT` | 100 | 台数の上限 |
| `MAX_CPU_MILLIS` | 4000 | CPU の上限 |
| `MAX_MEMORY_MIB` | 8192 | メモリの上限(16 以上) |
| `MAX_EPHEMERAL_STORAGE_MIB` | 10240 | 一時的なディスクの上限 |
| `MAX_DEPLOY_TIMEOUT_SECONDS` | 3600 | `deploy_timeout_seconds` の上限(30 以上) |
| `MAX_VOLUME_GIB` | 1000 | Volume の `size_gib` の上限 |
| `MAX_JOB_RETRIES` | 10 | job の `retries` の上限 |
| `MAX_JOB_TIMEOUT_SECONDS` | 86400 | job の `timeout_seconds` の上限 |
| `CLUSTER_DOMAIN` | cluster.local | runner。クラスタの中の DNS のドメイン。`internal_address` に使う |
| `MAX_LOG_FOLLOWS` | 200 | runner の1台が同時にできるログの追尾の数 |
| `WORKLOAD_KEY_RATE_LIMIT` | 5 | Workload の鍵1つが 1 秒に呼べる回数(runner の1台ごと) |
| `WORKLOAD_KEY_RATE_BURST` | 10 | Workload の鍵1つが一度に呼べる回数 |
| `DEFAULT_QUOTA_CPU_MILLIS` | 2000 | Tenant の上限を省いたときの CPU |
| `DEFAULT_QUOTA_MEMORY_MIB` | 4096 | 同、メモリ |
| `DEFAULT_QUOTA_EPHEMERAL_STORAGE_MIB` | 10240 | 同、一時的なディスク |
| `DEFAULT_QUOTA_VOLUME_GIB` | 50 | 同、Volume |
| `DEFAULT_QUOTA_WORKLOADS` | 10 | 同、Workload の数 |

### reconciler

| 名前 | 既定 | 内容 |
|---|---|---|
| `SECRET_ENCRYPTION_KEY` | 必須 | **runner と同じ値** |
| `CLEANUP_INTERVAL` | `1m` | DB に行の無いものと、古い版を片付ける間隔 |
| `SPEC_HISTORY_LIMIT` | `10` | Workload ごとに残す Spec の版の数 |
| `MANIFEST_MIGRATION_PARALLEL` | `5` | 作り方の移行で、一度に置き換える Workload の数 |
| `LAUNCHS_API_URL` | 必須 | Workload から見た、実行基盤の API の URL(`http://名前:番号`) |
| `LAUNCHS_API_NAMESPACE` / `LAUNCHS_API_CIDRS` | どちらか1つが必須 | API の宛先。実行基盤がクラスタの中にあるなら namespace、外にあるならアドレスの範囲(カンマ区切り)。`api_permissions` のある Workload だけが届く |
| `EGRESS_BLOCKED_CIDRS` | 必須 | 利用者のコンテナから塞ぐ範囲。カンマ区切り |
| `EGRESS_ALLOWED_DESTINATIONS` | 空 | 利用者のコンテナから追加で届くようにする、クラスタの中の宛先。`namespace:port`(Pod の側の TCP の番号)のカンマ区切り。すべての Tenant に効くので、認証のある宛先だけにする |
| `INGRESS_NAMESPACE` | 必須 | Ingress コントローラーの namespace |
| `RUNTIME_CLASS_NAME` | 空(隔離しない。警告が出る) | 隔離したランタイムの名前 |
| `STORAGE_CLASS_NAME` | (クラスタの既定) | 専有の Volume のストレージクラス(reconciler) |
| `SHARED_STORAGE_CLASS_NAME` | (クラスタの既定) | 共有の Volume のストレージクラス。本番は Longhorn を想定 |
| `INGRESS_CLASS_NAME` | (クラスタの既定) | Route の Ingress の種類。Ingress コントローラーは Traefik を想定 |
| `MAX_PODS_PER_TENANT` | 50 | Tenant の Pod の数の上限 |
| `RECONCILE_INTERVAL` | `3s` | 繰り返しの間隔 |

### watcher

| 名前 | 既定 | 内容 |
|---|---|---|
| `WATCH_INTERVAL` | `3s` | 繰り返しの間隔 |
| `EVENT_RETENTION_DAYS` | `30` | 状態の履歴と、終わった Instance の記録を残す日数 |
| `USAGE_INTERVAL` | `5s` | CPU とメモリの使用量を見に行く間隔。kubelet が測り直すのは 10 〜 20 秒ごとなので、短くしても細かくならない。15 秒まで |
| `USAGE_RETENTION_DAYS` | `7` | 1 分ごとにまとめた使用量を残す日数 |
| `KUBELET_CA_FILE` | (API サーバーと同じ CA) | kubelet の証明書を確かめる CA のファイル |
| `KUBELET_INSECURE_TLS` | `false` | kubelet の証明書を確かめない。検証用のクラスタだけ |

### logger

| 名前 | 既定 | 内容 |
|---|---|---|
| `ADDR` | `127.0.0.1:8081` | 待ち受ける場所 |
| `LOGGER_INGEST_KEY` | 必須 | 受け取りの鍵(32 文字以上)。Fluent Bit と同じ値 |
| `LOG_MAX_LINE_BYTES` | 65536 | 1 行の長さの上限。超えたら切って印を付ける |
| `LOG_RETENTION_DAYS` | 7 | ログの保存期間(日) |
| `ACCESS_LOG_RETENTION_DAYS` | 7 | アクセスログの保存期間(日) |
| `ACCESS_LOG_LIMIT_PER_MINUTE` | 6000 | 1 つの Route が 1 分に残せるアクセスログの数(logger 1 台ごと) |
| `ACCESS_LOG_CLIENT_IP` | `true` | アクセスログに接続元の IP を残すか |
| `ACCESS_LOG_PROXY_CIDRS` | (空) | 入口の前に置いた、自分たちの中継の範囲(カンマ区切り)。接続元の並びから除く |
| `LOGGER_MAINTENANCE_INTERVAL` | `10m` | 片付けの間隔 |

### 手元の compose だけ

| 名前 | 既定 | 内容 |
|---|---|---|
| `KUBECONFIG_PATH` | `~/.kube/config` | コンテナに渡す kubeconfig |
| `POSTGRES_PORT` | 5433 | PostgreSQL を公開するポート |
| `RUNNER_PORT` | 8080 | runner を公開するポート |
| `LOGGER_PORT` | 8081 | logger を公開するポート |

## 監視のデータを見る

検証環境では、OTel Collector が受け取ったトレース、メトリクス、ログを標準出力に出す。

```sh
docker logs launchs-k3s-otel-collector-1
```

サービスのログには `trace_id` が付くので、同じ値で探すと、1 回の API 呼び出しの DB や Kubernetes への問い合わせまでたどれる。
