# DB の設計

最終更新: 2026-12-27 12:00 JST

実行基盤の PostgreSQL のテーブル。設計は `dev-docs/concepts.md`、API は `runner/docs/openapi.yaml` にある。2026-12-19 時点の設計で、今のコード(`deployments` テーブル)はまだこの形になっていない。

## 決まり

- マイグレーションは番号付きの SQL を順に適用するツール(候補は goose)で行う。`migrate` が runner、reconciler、watcher、logger より先に動かす。
- ID は UUID v7。runner が発行する(`id` 列の DB の既定値には頼らない)。
- 時刻は `timestamptz`。
- 1つの列を書くサービスは1つだけにする(concepts.md の「状態の合わせ方」)。各テーブルの表の「書く」に、その列を書くサービスを書く。
  - 行を作る(INSERT)ときに全部の列に値を入れるのは、作るサービスだけの例外とする。ただし、他のサービスの列は NULL のままにする(`workloads.reasons` だけは、DB の既定値の空の配列になる)。
- 外部キーは `ON DELETE CASCADE` か、何も付けない(`NO ACTION`)。`RESTRICT` は使わない。Tenant を消すと中身が CASCADE で一緒に消えるが、`RESTRICT` だと消す順番によっては、同じ削除の中で断られてしまうため。

## 状態と削除の列の分け方

`status` を runner(削除を受け付けて `deleting` にする)と watcher(`ready` などにする)の両方が書くと、同じ列を2つのサービスが書くことになる。そこで列を分ける。

| 列 | 書く | 意味 |
|---|---|---|
| `delete_requested_at` | runner | 削除を受け付けた時刻。NULL でなければ削除中 |
| `status` / `reason` | watcher | Kubernetes を見て判断した状態と理由。NULL はまだ一度も見ていない |

API で返す `status` は、次の順で決める。

1. `delete_requested_at` が NULL でなければ `deleting`(Tenant の中のものは、Tenant が削除中のときも `deleting`)
2. Workload で、`status` があるのに `generation` と `observed_generation` が違えば `progressing`(変えた後を、watcher がまだ見ていない)
3. `status` が NULL でなければ `status`
4. どれでもなければ、まだ一度も見ていないので、最初の状態にする

| リソース | 最初の状態 |
|---|---|
| Tenant、Volume、Route | `creating` |
| Workload(`long_running`) | `count` 0 で作ったまま(`generation` が 1)なら `stopped`、それ以外は `progressing`。作った後で 0 に変えたときは、Instance が動いているかもしれないので `stopped` にしない |
| Workload(`job`) | `running` |
| Workload(パイプラインの step) | `pending`(順番待ち) |
| パイプライン | `running`(終わるまで `status` は NULL) |

消え終わったことを確かめて行を消すのは watcher。

## テーブル

### cluster

DB とクラスタの取り違えを防ぐための、1行だけのテーブル。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `smallint` PK | migrate | 常に 1(`CHECK (id = 1)`) |
| `cluster_uid` | `text` | migrate | kube-system の namespace の UID |
| `recorded_at` | `timestamptz` | migrate | 記録した時刻 |

- migrate が初めて動いたときに記録する。以後、どのサービスも起動時に比べ、違えば何もせずに止まる。

### tenants

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `uuid` PK | runner | |
| `name` | `text` | runner | 表示用。一意にしない |
| `namespace` | `text` UNIQUE | runner | ID から作る(`t-` + ID)。作った後は変えない |
| `quota_cpu_millis` | `integer` | runner | |
| `quota_memory_mib` | `integer` | runner | |
| `quota_ephemeral_storage_mib` | `integer` | runner | |
| `quota_volume_gib` | `integer` | runner | |
| `quota_workloads` | `integer` | runner | |
| `delete_requested_at` | `timestamptz` | runner | |
| `status` | `text` | watcher | `creating` / `ready` |
| `reason` | `text` | watcher | |
| `created_at` / `updated_at` | `timestamptz` | runner | |

- quota の列は、作成時に省かれた項目にも環境変数の既定値を入れて保存する。既定値を後で変えても、作った Tenant の上限が勝手に変わらないようにするため。

### workloads

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `uuid` PK | runner | |
| `tenant_id` | `uuid` FK → tenants CASCADE | runner | |
| `name` | `text` | runner | `UNIQUE (tenant_id, name)`。削除中の行も残るので、消え終わるまで同じ name は 409 |
| `type` | `text` | runner | `long_running` / `job` |
| `count` | `integer` | runner | `job` は NULL |
| `spec_version` | `integer` | runner | 今動かすべき版 |
| `restart_generation` | `integer` | runner | `job` は NULL |
| `generation` | `bigint` | runner | あるべき状態(台数、版、再起動)を変えるたびに 1 増やす。1 から始まる |
| `superseded_versions` | `jsonb` | runner | 最後に反映が終わった後で、今の版から外れた版の配列。反映の途中で切り替えた版の Instance が、まだ Volume に書いていることがあるので、使用中とみなすために持つ |
| `delete_requested_at` | `timestamptz` | runner | |
| `pipeline_id` | `uuid` FK → pipelines(NO ACTION) | runner | パイプラインの step だけ。作ったら変えない |
| `step_index` | `integer` | runner | step の順番(0 から)。`UNIQUE (pipeline_id, step_index)` |
| `status` | `text` | watcher、reconciler | 「状態と削除の列の分け方」を参照。step は、実行しなかったら `skipped`。reconciler は、作り方の移行(`migrate-manifests`)に失敗したときだけ書く(そのとき watcher は動いていない) |
| `reasons` | `jsonb` | watcher、reconciler | `[{code, message}]`。大事な順に並べる。理由が無ければ空の配列 |
| `observed_generation` | `bigint` | watcher | `status` を判断したときに見た `generation`。`status` と一緒に書く |
| `observed_spec_version` | `integer` | watcher | 全台への反映が終わった版 |
| `ready_count` | `integer` | watcher | |
| `settled_generation` | `bigint` | watcher | 全台が今の版と再起動の回数で使える状態になった(`running` か `stopped` にした)ときの `generation`。`generation` と違えば反映の途中、同じなら反映の後。`degraded` の行でも、どちらかが列だけで決まるので、watcher が再起動しても判断が変わらない |
| `unready_since` | `timestamptz` | watcher | 今のあるべき状態になっていない時間の始まり。反映の途中は、`generation` が変わったのを見た時刻(`deploy_timeout_seconds` を測る)。反映の後は、使える数(準備ができて 10 秒続いたもの)が `count` に足りなくなった時刻(60 秒を測る)。`running` で足りているとき、`stopped` のときは NULL。一度入れたら、その状態が続く間は動かさない。Tenant が `ready` になるまでは入れない |
| `job_started_at` | `timestamptz` | reconciler | `job` だけ。実行を始めた時刻。始めた後で Job が無くなっていたら、作り直さない |
| `exit_code` | `integer` | watcher | `job` だけ |
| `output` | `text` | watcher | `job` だけ。コンテナの終了メッセージ(4 KiB まで) |
| `finished_at` | `timestamptz` | watcher | `job` だけ。NULL でなければ終わっている |
| `created_at` / `updated_at` | `timestamptz` | runner | |

- `CHECK`: `pipeline_id` と `step_index` は両方 NULL か両方 NOT NULL で、入るのは `job` だけ。
- `CHECK`: `long_running` なら `count` と `restart_generation` が NOT NULL、`job` なら両方とも NULL。
- `internal_address` は保存しない。ポートの有無、name、namespace から API で組み立てる。
- `(id, spec_version)` から `specs (workload_id, version)` へ外部キーを張る。存在しない版を指さないようにするため。`specs` の行は workloads の行の後に作るので、この外部キーは `DEFERRABLE INITIALLY DEFERRED` にする。
- 終わった job の判断は `type = 'job' AND finished_at IS NOT NULL`。Workload の数の上限と、専有の Volume の「マウント中」から外すのに使う。

### pipelines

job を順番に実行する 1 回分。定義は持たない(PaaS が持つ)。step の中身は `workloads` と `specs`。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `uuid` PK | runner | |
| `tenant_id` | `uuid` FK → tenants CASCADE | runner | |
| `name` | `text` | runner | `UNIQUE (tenant_id, name)` |
| `timeout_seconds` | `integer` | runner | 作成(`created_at`)からの全体の制限時間 |
| `workspace_size_gib` | `integer` | runner | workspace が無ければ NULL |
| `workspace_path` | `text` | runner | workspace のマウント先。無ければ NULL |
| `delete_requested_at` | `timestamptz` | runner | |
| `status` | `text` | watcher | `succeeded` / `failed`。終わるまで NULL |
| `reason` | `text` | watcher | `failed` の理由。`step_failed` / `timeout` |
| `finished_at` | `timestamptz` | watcher | NULL でなければ終わっている |
| `created_at` / `updated_at` | `timestamptz` | runner | |

- 削除の受け付けは、同じトランザクションで、step の `workloads.delete_requested_at` と、workspace の `volumes.delete_requested_at` にも書く。行は、両方が消えた後で watcher が消す。
- reconciler が step の Job を作って始めてよいのは、前の step が全部 `succeeded` で、`finished_at` が NULL で、`created_at + timeout_seconds` より前だけ。始めた記録(`job_started_at`)を書く 1 つの `UPDATE` でも確かめる。watcher が `skipped` にする `UPDATE` は `job_started_at` が NULL の行だけなので、どちらか片方だけが通る。

### specs

作ったら変えない(UPDATE しない)。古い版の行は、reconciler が消す(ConfigMap と Secret を先に消す必要があるため。DELETE だけの例外)。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `workload_id` | `uuid` FK → workloads CASCADE | runner | |
| `version` | `integer` | runner | `PRIMARY KEY (workload_id, version)` |
| `image` | `text` | runner | 送られたままの値(タグのこともある) |
| `image_digest` | `text` | runner | digest に固定した値。Kubernetes にはこちらを使う |
| `command` / `args` | `jsonb` | runner | 文字列の配列。省いたら NULL |
| `env` | `jsonb` | runner | `[{name, value}]` か、秘密の値なら `[{name, secret: true, ciphertext, key_id}]` |
| `files` | `jsonb` | runner | `env` と同じ形(`value` が `content` になる) |
| `ports` | `jsonb` | runner | `[{name, port, protocol}]` |
| `cpu_millis` / `memory_mib` / `ephemeral_storage_mib` | `integer` | runner | 既定値を入れて保存する |
| `stop_grace_seconds` | `integer` | runner | |
| `image_pull_auth` | `jsonb` | runner | `{username, ciphertext, key_id}`。password を暗号化する(暗号文は、版と username に結び付ける)。指定が無ければ NULL |
| `health_check` | `jsonb` | runner | |
| `api_permissions` | `jsonb` | runner | `[{action, workload}]` |
| `profile` | `text` | runner | `job` だけ。`rootless_build`。指定が無ければ NULL |
| `deploy_timeout_seconds` | `integer` | runner | `long_running` だけ |
| `retries` / `timeout_seconds` | `integer` | runner | `job` だけ |
| `created_at` | `timestamptz` | runner | |

- 秘密の値は AES-GCM で暗号化し、`ciphertext`(nonce を先頭に付けた base64)と、使った鍵の `key_id` を持つ。
- 同じ中身かを比べるときは、今の版の行を読み、秘密の値を復号してから比べる。
- ports、health_check などを `jsonb` にするのは、作ったら変えず、Workload ごとにまとめて読み書きするだけで、中の値で探すことが無いため。探す必要がある mounts だけは、次の `spec_mounts` に分ける。

### spec_mounts

Spec の mounts。Volume をどの Workload が使っているかを探すために、`specs` から分ける。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `workload_id` | `uuid` | runner | `(workload_id, version)` FK → specs CASCADE |
| `version` | `integer` | runner | |
| `volume_name` | `text` | runner | Volume の name(ID ではない。巻き戻しで作り直した Volume にそのままつながるようにするため) |
| `path` | `text` | runner | |
| `read_only` | `boolean` | runner | |

- `PRIMARY KEY (workload_id, version, path)`。インデックス `(volume_name)`。
- 「Volume をマウントしている Workload」は、同じ Tenant の Workload のうち、今の版(`workloads.spec_version`)の `spec_mounts` にその name があり、終わった job でないもの。今の版への反映が終わるまで(`settled_generation` が `generation` と違う間)は、`superseded_versions` の版も見る。同じパイプラインの step どうしは、順番に 1 つずつ動くので、専有の Volume の取り合いに数えない。

### volumes

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `uuid` PK | runner | |
| `tenant_id` | `uuid` FK → tenants CASCADE | runner | |
| `name` | `text` | runner | `UNIQUE (tenant_id, name)`。PVC の名前にそのまま使う |
| `size_gib` | `integer` | runner | 増やすだけ |
| `shared` | `boolean` | runner | |
| `pipeline_id` | `uuid` FK → pipelines(NO ACTION) | runner | パイプラインの workspace だけ。name は `ws-` + パイプラインの ID、専有 |
| `delete_requested_at` | `timestamptz` | runner | |
| `status` | `text` | watcher | `creating` / `ready` / `resizing`(PVC の容量が `size_gib` より小さい間) |
| `reason` | `text` | watcher | |
| `observed_size_gib` | `integer` | watcher | 実際に使える容量。`size_gib` より小さい間は、API で `resizing` と返す(増やした直後に `ready` と返さないため) |
| `created_at` / `updated_at` | `timestamptz` | runner | |

- workspace は、パイプラインの `finished_at` が入ったら、削除の受け付けが無くても、reconciler が PVC を消し、watcher が PVC の消えたのを確かめて行を消す(`delete_requested_at` は runner の列なので、reconciler は書かない)。API では `deleting`。
- workspace は、PaaS が容量の変更と削除をできない(409 `volume_in_use`)。指せるのは、そのパイプラインの step だけ。

### routes

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `uuid` PK | runner | Ingress の名前は ID から作る(`r-` + ID) |
| `tenant_id` | `uuid` FK → tenants CASCADE | runner | |
| `host` | `text` | runner | 小文字にして保存する |
| `path` | `text` | runner | `UNIQUE (host, path)` |
| `workload_id` | `uuid` FK → workloads(NO ACTION) | runner | |
| `port` | `text` | runner | Spec の ports の名前 |
| `generation` | `bigint` | runner | 向け先を変えるたびに 1 増やす。1 から始まる |
| `delete_requested_at` | `timestamptz` | runner | |
| `status` | `text` | watcher | `creating` / `ready` |
| `reason` | `text` | watcher | |
| `observed_generation` | `bigint` | watcher | `status` を判断したときに見た `generation`。違う間は、API で `creating` と返す |
| `created_at` / `updated_at` | `timestamptz` | runner | |

- 1つの host を1つの Tenant だけが使えるよう、排他制約にする: `EXCLUDE USING gist (host WITH =, tenant_id WITH <>)`(拡張の `btree_gist` が要る)。アプリで確かめるだけだと、2つの Tenant が同時に同じ host を作ったときに防げないため。作成は host ごとの `pg_advisory_xact_lock` で順番にする(排他制約どうしのデッドロックを避けるため)。
- `workload_id` の外部キーは、Route が向いている Workload の行を消せないようにする安全網。API の 409 は runner が先に確かめる。

### workload_api_keys

Workload の鍵。DB にはハッシュだけを持つ。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `uuid` PK | reconciler | 鍵の ID。鍵の文字列の先頭に入れて、探すのに使う |
| `workload_id` | `uuid` FK → workloads CASCADE | reconciler | |
| `spec_version` | `integer` | reconciler | どの版の鍵か |
| `token_hash` | `bytea` | reconciler | 鍵の SHA-256 |
| `created_at` | `timestamptz` | reconciler | |
| `revoked_at` | `timestamptz` | watcher | NULL でなければ使えない |

- 鍵を作るのは reconciler。`api_permissions` のある版を Kubernetes に反映するときに、使える鍵がその版に無ければ、鍵を作ってハッシュを DB に書き、平文は鍵ごとの Secret にだけ入れる。runner は平文に触らない。
  - 鍵の Secret は、利用者の秘密の値の Secret とは別にし、名前に鍵の ID を入れる。巻き戻しで鍵を作り直したとき、版の Secret を変えずに、新しい鍵だけを渡せるようにするため。
- 使えなくするのは watcher。今の版でなく、その版の Instance がもう無い鍵に `revoked_at` を入れる。巻き戻すと、その版の鍵は使えなくなっているので、reconciler が新しい鍵を作る。
- 使える鍵(`revoked_at` が NULL)は、`(workload_id, spec_version)` ごとに1つ(部分一意索引)。
- 鍵の文字列は `lk_<鍵の ID>_<32 バイトの base64url>`。後ろは、鍵の ID を `SECRET_ENCRYPTION_KEY` から導いた鍵で HMAC-SHA256 にした値(reconciler が Secret を読まずに、同じ鍵を渡し直せるように)。runner は鍵の ID で行を探し、ハッシュを比べ、`revoked_at` が NULL で、Workload と Tenant が削除中でなく、終わった job でないことを確かめる。値が推測できず十分に長いので、パスワードのような遅いハッシュ(bcrypt など)は使わない。
- Workload の行を消すと CASCADE で消え、鍵は使えなくなる。使えなくなった鍵の行は、reconciler が、鍵の Secret を消した後に消す。

### workload_events

状態の履歴。状態(`status`、`reasons`、`ready_count`)か、あるべき状態(`generation`)が変わるたびに、watcher が1行足す。`workloads` には今の状態しか無く、いつ落ちて、いつ直ったかが分からないため。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `bigint`(identity) PK | DB | |
| `workload_id` | `uuid` FK → workloads CASCADE | watcher | |
| `time` | `timestamptz` | watcher | watcher が気づいた時刻 |
| `previous_status` / `previous_ready_count` | `text` / `integer` | watcher | 変わる前の値。初めて見たときは NULL |
| `status` / `ready_count` | `text` / `integer` | watcher | 変わった後の値 |
| `count` / `spec_version` / `restart_generation` | `integer` | watcher | 判断に使った、あるべき状態。`job` は `count` と `restart_generation` が NULL |
| `reasons` | `jsonb` | watcher | `[{code, message}]` |

- `workloads` の状態の更新と、同じトランザクションで足す。更新は、前の値が今の行と同じときだけ行い、直前の1件と同じ中身なら足さない(リーダーが重なっても、同じ変化を2行にしないため)。
- watcher が 10 分ごとに、`EVENT_RETENTION_DAYS`(既定 30)より古いものと、Workload ごとに新しい方から 1000 件に入らないものを消す。`instance_exits` も同じ。
- インデックス `(workload_id, time, id)`、`(time)`。一覧の cursor は `(time, id)`。

### instance_exits

終わった Instance の記録。コンテナが終わるたびに1行。消えた Pod の理由と終了コードは、Kubernetes からは読めなくなるため。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `bigint`(identity) PK | DB | |
| `workload_id` | `uuid` FK → workloads CASCADE | watcher | |
| `instance` | `text` | watcher | Pod 名。`logs.instance` と同じ |
| `spec_version` | `integer` | watcher | |
| `started_at` | `timestamptz` | watcher | 分からなければ NULL |
| `finished_at` | `timestamptz` | watcher | |
| `exit_code` | `integer` | watcher | 分からなければ NULL |
| `reason` | `text` | watcher | `stopped` / `completed` / `failed` / `oom_killed` / `evicted` / `unknown` |

- 終了コードの分からない終了は、同じ `instance` と `started_at` の行があれば足さない。後から終了コードの分かる方が来たら置き換える(watcher の全台が書くため)。
- `UNIQUE (workload_id, instance, finished_at)`。watcher の再起動やリーダーの交代で同じ終了をもう一度見ても、1行にする。
- インデックス `(workload_id, finished_at, id)`、`(finished_at)`。

### usage_samples

CPU、メモリ、通信量の、そのままの値。Instance ごとに、実行環境が測り直すたびに1行(10 〜 20 秒ごと)。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `workload_id` | `uuid` FK → workloads CASCADE | watcher | |
| `instance` | `text` | watcher | Pod 名。`logs.instance` と同じ |
| `time` | `timestamptz` | watcher | 実行環境が測った時刻 |
| `cpu_micros` | `bigint` | watcher | 前の値からの平均。1 コアの 100 万分の 1 が 1 |
| `memory_bytes` | `bigint` | watcher | 上限と比べられ、超えると落とされる値(ワーキングセット) |
| `received_bytes` / `sent_bytes` | `bigint` | watcher | 前の値からの通信量。測れなければ NULL |

- `PRIMARY KEY (workload_id, time, instance)`、インデックス `(time)`。
- 25 時間で消す。API が見せるのは 24 時間までで、1 時間は、端の欠けた 1 分をまとめ直さないための余り。
- 日ごとのパーティションにはしない。残すのが 1 日分だけで、Workload と一緒に消すために外部キーを張りたいため。

### usage_minutes

`usage_samples` を 1 分ごとにまとめたもの。長い期間のグラフに使う。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `workload_id` | `uuid` FK → workloads CASCADE | watcher | |
| `instance` | `text` | watcher | |
| `time` | `timestamptz` | watcher | その 1 分の始まり |
| `cpu_micros_avg` / `cpu_micros_max` | `bigint` | watcher | |
| `memory_bytes_avg` / `memory_bytes_max` | `bigint` | watcher | |
| `received_bytes` / `sent_bytes` | `bigint` | watcher | その 1 分の合計。測れなければ NULL |

- `PRIMARY KEY (workload_id, time, instance)`、インデックス `(time)`。
- リーダーの watcher が 1 分ごとに、直前の 5 分をまとめ直して置き換える(リーダーになった直後は 24 時間分)。何度まとめても同じになる。
- `USAGE_RETENTION_DAYS`(既定 7)より古いものを消す。

### logs

コンテナの標準出力と標準エラー。書くのは logger だけ(読むのは runner)。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `bigint`(identity) | DB | |
| `time` | `timestamptz` | logger | コンテナが出力した時刻 |
| `xid` | `xid8` | DB | 書いたトランザクションの番号(既定値 `pg_current_xact_id()`)。追尾の順番に使う |
| `tenant_id` | `uuid` | logger | |
| `workload_id` | `uuid` | logger | |
| `instance` | `text` | logger | Pod 名 |
| `spec_version` | `integer` | logger | |
| `stream` | `text` | logger | `stdout` / `stderr` |
| `message` | `text` | logger | 長すぎる行は logger が切る(上限は環境変数)。末尾に `…(切り詰めました)` が付く |
| `partial` | `boolean` | logger | 続きがある行(CRI の P)か。ランタイムは 16KiB ごとに行を分けるので、つなぐのは使う側にする(Fluent Bit でつなぐと、改行なしで出し続けるコンテナ 1 つで Fluent Bit が落ちる) |

- `time` で日ごとに分けたパーティションテーブル(`PARTITION BY RANGE (time)`)。`PRIMARY KEY (time, id)`。
- インデックス `(workload_id, time, id)`、`(tenant_id, time, id)`、`(workload_id, xid, id)`。
- 外部キーは張らない。削除した Workload のログを保存期間まで残すため。
- 親の表と索引は migrate の SQL で作る。日ごと(UTC)の子の表 `logs_YYYYMMDD` は、先の日付を SQL に書いておけないので、logger が作る。
- 保存期間は全体で1つ(環境変数 `LOG_RETENTION_DAYS`、既定 7)。リーダーの logger が、起動時と 10 分ごとに、今日から 2 日先までのパーティションを作り、日の全部が保存期間より古いパーティションを丸ごと捨てる。無い日の行が来たら、保存期間の中だけ、受け取りがその場で作る。
- Tenant を消したら、logger が `tenants` に無い Tenant のログを消す(10 分ごと。1 時間以内に消し終えるため)。
- 一覧の cursor は `(time, id)`。
- `follow=true` では、runner が 1 秒ごとに新しい行を読む。複数の logger と複数のノードから並んで書くと、コミットの順番と `id` の順番がずれて、後から前の `id` の行が見えることがある。そこで追尾は、`xid` と `id` の順に、「動いているどのトランザクションよりも前」(`xid < pg_snapshot_xmin(pg_current_snapshot())`)の行だけを返す。後から前の行が現れないので、読み直しも重複の除去も要らない(`dev-docs/specs/07-logs.md`)。

### access_logs

Route へのアクセス。書くのは logger だけ(読むのは runner)。

| 列 | 型 | 書く | 内容 |
|---|---|---|---|
| `id` | `bigint`(identity) | DB | |
| `time` | `timestamptz` | logger | 要求を受け始めた時刻 |
| `tenant_id` | `uuid` | logger | |
| `route_id` | `uuid` | logger | |
| `workload_id` | `uuid` | logger | 書いたときの、Route の向け先 |
| `method` / `host` / `path` | `text` | logger | `path` に `?` から後ろは入れない(トークンなどが入ることがあるため)。長すぎれば切る |
| `status` | `integer` | logger | 相手に返した番号 |
| `duration_micros` | `bigint` | logger | 応答を返し終わるまで(マイクロ秒) |
| `sent_bytes` | `bigint` | logger | 応答の本文の大きさ |
| `client_ip` | `text` | logger | 接続元。残さない設定(`ACCESS_LOG_CLIENT_IP=false`)か、分からなければ NULL |

- `logs` と同じく、日ごとのパーティション(`access_logs_YYYYMMDD`)に分け、同じ仕組みで作り、捨て、消えた Tenant の行を消す。保存期間は `ACCESS_LOG_RETENTION_DAYS`(既定 7)。
- `PRIMARY KEY (time, id)`、インデックス `(route_id, time, id)`、`(tenant_id, time, id)`。外部キーは張らない(Route を消すたびに、大量の行を消さなくて済むように)。
- 一覧の cursor は `(time, id)`。

## Kubernetes のラベル

DB の行と Kubernetes のものを結ぶ。Pod のラベルは、logger がログを Tenant と Workload に振り分けるのにも使う(Fluent Bit が Pod のラベルを付けて送る)。

| ラベル | 付けるもの | 値 |
|---|---|---|
| `app.kubernetes.io/managed-by` | すべて | `runner`(印。DB に行が無いものを消す対象) |
| `launchs.org/tenant-id` | すべて | `tenants.id` |
| `launchs.org/workload-id` | Workload のもの(Deployment、Job、Pod、Service、ConfigMap、Secret) | `workloads.id` |
| `launchs.org/spec-version` | Pod のひな形、版ごとの ConfigMap と Secret | `specs.version` |
| `launchs.org/volume-id` | PVC | `volumes.id` |
| `launchs.org/route-id` | Ingress | `routes.id` |

- selector に使うのは `launchs.org/workload-id` だけ。selector は後から変えられないため(concepts.md の reconcile の節)。

## 同時の要求の扱い

runner は確認と書き込みを1つのトランザクションで行い、確認に使う行をロックする。

| 操作 | ロックする行 | 防ぐこと |
|---|---|---|
| Workload の作成 | Tenant(`FOR UPDATE`) | 同時に作って Workload の数の上限を超える |
| Volume の作成、容量の変更 | Tenant | 同時に作って容量の合計の上限を超える |
| 専有の Volume をマウントする Spec(作成、デプロイ、巻き戻し) | Volume | 2つの Workload が同時にマウントする |
| Volume の削除 | Volume | 削除と同時にマウントされる |
| Workload の台数の変更、デプロイ、再起動、巻き戻し、削除 | Workload | 同じ Workload の変更が混ざる。先に Tenant も `FOR SHARE` でロックし、Tenant の削除の受け付けと重ならないようにする |
| パイプラインの作成 | Tenant(`FOR UPDATE`)→ step が指す Volume(`FOR UPDATE`、name の順) | 上限と name の超過、専有の Volume の取り合い |
| パイプラインの削除 | Tenant(`FOR SHARE`)→ pipelines(`FOR UPDATE`)。その後 Volume、Workload の順に書く | 削除の受け付けが重なる |
| Route の作成、付け替え | 向け先の Workload(`FOR SHARE`)。先に Tenant(`FOR SHARE`)、付け替えは Route も | 向け先の削除やポートの廃止と同時に作られる |
| Workload の削除、ポートを無くすデプロイ | Workload(`FOR UPDATE`) | 上と同じ |

- Workload の数は DB だけで守る(終わった job を数えないため)。Volume の容量の合計は Kubernetes の ResourceQuota でも守り、runner が DB で先に確かめるのは、Kubernetes に断られて後から失敗になるより、API の 409 で早く知らせるため。CPU とメモリは ResourceQuota だけで守る(ローリング更新で一時的に増える分は前もって数えられないため)。
- ロックの順番は Tenant → Pipeline → Volume → Route → Workload にそろえる(パイプラインの行は、Tenant の次)。順番がばらばらだと、2つの要求が互いを待つデッドロックになるため。
