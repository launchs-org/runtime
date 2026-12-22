# 設計

目指す形と用語は `dev-docs/concepts.md`、DB は `dev-docs/database.md`、Kubernetes の権限は `dev-docs/rbac.md`、実装の順番は `dev-docs/plan.md` にある。このファイルは、今のコードの形を書く。

全体の図は `dev-docs/architecture.drawio`(draw.io で開く)にある。図は段階 0 より前の形のままで、段階が進んだら描き直す。

## サービス

| サービス | 役割 | 状態 |
|---|---|---|
| migrate | Kubernetes のバージョンの確認、DB のマイグレーション、DB とクラスタの組み合わせの記録。他のサービスより先に1回だけ動く | 段階 0 |
| runner | 実行基盤の API(あるべき状態を受け取って DB に書く) | 段階 2(Workload の API。long_running で、Spec は v1 だけ。DB に書くだけで、クラスタへの反映は 2b)。段階 1: Tenant の API。段階 0: 認証、エラーの形、`/healthz` |
| reconciler | DB → Kubernetes(作る、変える、消す) | 段階 2(Workload の Deployment、ConfigMap、Secret、Service)。段階 1: Tenant の namespace、NetworkPolicy、ResourceQuota。段階 0: リーダーの選出、クラスタの確認 |
| watcher | Kubernetes → DB(状態の書き戻し) | 段階 2(Workload の状態の書き戻しと、消え終わった行の削除)。段階 1: Tenant。段階 0: リーダーの選出、クラスタの確認 |
| logger | Fluent Bit からログを受け取って DB に書く(Kubernetes は使わない)。リーダーの1台が、パーティションの作成と古いログの片付けも行う | 段階 7a(受け取りと片付け。取得の API は 7b) |
| backend | PaaS | 未着手 |

## ディレクトリ

```
CLAUDE.md
compose.yaml / compose.k3s.yaml / Taskfile.yml / README.md
services.txt          サービスの一覧(足し忘れの確認の元。task service:new が足す)
shared/
  model/              全員が同じ意味で使う値のモデル(Cluster など)
  kube/               Kubernetes への接続
  secret/             秘密の値の型(値が出力に出ない)と、AES-GCM の暗号化(runner が暗号化、reconciler が復号)
  database/           PostgreSQL への接続、リーダーの選出、クラスタの確認(ClusterRepository)
  service/            reconciler、watcher、logger が共通で使う、リーダーの間の仕事の繰り返し(Loop)
  httpauth/           Authorization: Bearer の読み方(runner と logger)
  health/             コンテナのヘルスチェックが自分の /healthz を呼ぶ処理(runner と logger)
  telemetry/          監視(OTel のトレース、メトリクス、ログ)の初期化。全サービスが使う
migrate/
  Dockerfile / docs/
  migration/          番号付きの SQL(goose)。Go のパッケージに埋め込む
    testdb/           DB を使うテストのための、使い捨てのデータベース
  src/                main.go / wire.go / config / model(Kubernetes のバージョンの範囲) / repository / cluster / service
runner/
  Dockerfile
  docs/openapi.yaml   API 仕様(新しい設計の全体。まだ一部しか実装していない)
  docs/api.http       REST Client 用リクエスト(実装済みの API だけ)
  src/                main.go / wire.go / healthcheck.go / config / model / controller / service / registry(イメージの digest への固定) / repository / cluster(Instance の読み出し)
reconciler/
  Dockerfile / docs/
  src/                main.go / wire.go / healthcheck.go / config / model(Tenant と通信の制限の決まり、反映する Workload と Spec の復元) / service(Step) / repository(読むだけ) / cluster(manifest の組み立てと、作る、置き換える、消す)
watcher/
  Dockerfile / docs/
  src/                main.go / wire.go / healthcheck.go / config / model(Tenant と Workload の状態の判断) / service(Step) / repository(状態の書き込み) / cluster(読むだけ)
logger/
  Dockerfile / docs/
  src/                main.go / wire.go / healthcheck.go / config / model(受け取った1件の検証、切り詰め、日ごとのパーティション) / controller(POST /ingest、/healthz) / service(書き込み、片付けの Step) / repository(まとめて挿入、パーティション、片付け)
otel/collector.yaml    検証用の OTel Collector の設定(受け取ったものを標準出力に出す)
fluent-bit/           各ノードでログを集める Fluent Bit の設定(fluent-bit.yaml)と、検証用の k3s に置く manifest。task k3s:up が置く
e2e/                  E2E テスト(task e2e)
tools/checks/         lint で確かめられない決まり(1文字の名前、ディレクトリの形、コメント、行数、テストの名前、サービスの足し忘れ、Dockerfile の形、列を書くサービス、文書の参照、カバレッジの下限)
tools/service_new.py  task service:new の本体(新しいサービスの骨組みと登録)
dev-docs/             開発者向けドキュメント
  specs/              段階ごとの仕様書(template.md から作る)
.golangci.yml         lint の設定(層の依存なども止める)
.claude/              Claude Code の hooks、レビュー用の agent、スキル phase-review
.githooks/            git の hooks(task hooks:install で有効にする)
.github/              CI(GitHub Actions)と PR のひな形
```

## 層の依存

`controller` -> `service` -> `repository`(DB)と `cluster`(Kubernetes)。`model` はどの層からも使う。

`service` は、イメージを digest に固定するとき、interface を通して `registry`(コンテナレジストリへの問い合わせ。runner の中のパッケージ)を使う。`registry` は DB と Kubernetes を扱わず、API の項目名を知らない(書き方の誤りは `model.ErrInvalidImage` で返し、項目の場所は `service` が付ける)。lint の層の規則(depguard)の対象には、まだ入っていない。

接続先の確認(SSRF の防止): `registry` は、名前の解決の後、接続の直前に、実際の IP を確かめる(`net.Dialer` の `Control`)。公開のアドレス以外(ループバック、プライベート、リンクローカル、CGNAT、NAT64、6to4 など)には接続せず、リダイレクトと認証の取得先(token の realm)にも同じ確認を通す。環境変数のプロキシは使わない。断った接続は `registry_unavailable`(502)になる。許す範囲は環境変数 `REGISTRY_ALLOWED_CIDRS` で足す。

呼び出し先は interface で受け取る。`/healthz` は業務ロジックが無いので `controller` から `repository` と `cluster` を直接呼ぶ。

## 起動の順番

1. PostgreSQL
2. migrate: Kubernetes のバージョンが動かせる範囲(1.32 から 1.35)の中かを確かめ、マイグレーションを適用し、kube-system の UID を `cluster` テーブルに記録する(記録があれば同じかを確かめる)。範囲の外なら、DB にもクラスタの記録にも触れずに失敗する。失敗したら他のサービスは起動しない。
3. runner、reconciler、watcher: 起動時に、DB に記録したクラスタと接続先が同じかを確かめ、違えば止まる。

## Kubernetes への接続認証

- 接続の処理は `shared/kube` にあり、各サービスの `cluster` が埋め込んで使う。
- kubeconfig があればそれを、無ければ Pod の ServiceAccount を使う。
- 起動時に kube-system の namespace を読み、認証と、クラスタの ID を確かめる。

## リーダーの選出

- reconciler と watcher は複数台で動かしてよい。`shared/database` の `Leader` が、PostgreSQL の `pg_try_advisory_lock` でリーダーを1台だけ選ぶ。
- ロックは専用の接続に結び付けて持ち、5 秒ごとにその接続が生きているかを確かめる。切れていたら仕事を止め、もう一度リーダーになるのを試す。
- 使い終わった接続はプールに戻さずに捨てる。ロックを持ったままの接続が使い回されないようにするため。
- DB の接続には、切断に早く気づくための設定(`idle_in_transaction_session_timeout`、TCP の keepalive)を付ける(`shared/database`)。

## 監視

- migrate、runner、reconciler、watcher は、起動の最初に `shared/telemetry` の `Setup` で、トレース、メトリクス、ログの提供者を作る。止めるときに、溜まったものを送り切る(上限 5 秒)。
- 送り先は OTel の標準の環境変数(`OTEL_EXPORTER_OTLP_ENDPOINT` など)。1つも無ければ OTLP では送らず、ログは標準出力の JSON だけ。送り先が落ちていても、サービスは起動できる。
- ログは `log/slog`。標準出力の JSON に、区間の中なら `trace_id` と `span_id` が付く。
- トレース: runner は API の呼び出し1回(`/healthz` を除く)、reconciler と watcher は仕事(Step)1回ごとに区間を作る。DB(GORM。SQL の値は属性に入れない)と Kubernetes(HTTP の呼び出し)は、その中の区間になる。
- メトリクス: runner は API の呼び出しの数、応答時間、エラーの数(パスのひな形と HTTP の番号ごと。ID の入ったパスは入れない)。reconciler と watcher はリーダーかどうか(`launchs.leader.active`)。全サービスは DB の接続の数と待ちの回数と時間。
- 検証用の環境(`compose.k3s.yaml`)には OTel Collector を置き、受け取ったものを標準出力に出す。E2E はそのログを読んで確かめる。

## Workload の API(段階 2)

- runner は Workload と Spec(v1)を DB に書くだけで、クラスタには何も作らない。反映は reconciler(下の「Workload の反映(段階 2b)」)、状態の書き戻しは watcher。
- 作成は、入力の確認(model)→ Tenant の確認 → レジストリでイメージを digest に固定(`runner/src/registry`。DB のトランザクションの外)→ 秘密の値の暗号化 → 保存(Tenant を `FOR UPDATE` でロックして Workload の数を数え、Workload と Spec を1つのトランザクションで書く)の順。台数の変更と削除は Tenant を `FOR SHARE`、Workload を `FOR UPDATE` でロックする(順番は Tenant → Workload)。
- 秘密の値(`secret: true` の env と files)は `shared/secret` の `Value` で持ち、出力(文字列、JSON、ログ)に値が出ない。DB には AES-GCM の暗号文と鍵の ID だけが入る。鍵は環境変数 `SECRET_ENCRYPTION_KEY`。
- Instance の一覧は DB に持たず、runner が Kubernetes の Pod を読む(`runner/src/cluster`)。読めなければ 503。
- 値の上限は環境変数 `MAX_*`(`runner/src/config`)で変えられる。
- 暗号文は置き場所(Workload の ID、版、env か file、名前)に結び付ける(AES-GCM の追加認証データ。`shared/secret` の `Slot`)。DB に書ける人が、暗号文を別の場所に写しても復号できない。
- `workloads.generation`(runner。台数を変えるたびに +1)と `observed_generation`(watcher)が違う間、API は `progressing` を返す(変えた直後に古い `running` が返らない)。同じ台数への変更は増やさない。
- Instance の問い合わせには 5 秒の上限がある。`last_error` は、失敗とみなす待ちの理由と、一番新しい終了だけを入れる。

## Workload の反映(段階 2b)

- reconciler の Step `workload` は Tenant の Step の後に動く。Tenant の `status` が `ready` で削除中でないものだけを反映する(通信の制限と上限が無いまま Pod を動かさないため)。削除は `ready` を待たない。Tenant が削除中なら何もしない(namespace ごと消える)。1つの失敗で他を止めない。
- 同じ回に Tenant の反映が失敗した Tenant の Workload は、反映しない(削除は行う)。Step どうしは `TenantResults`(`reconciler/src/service`)で失敗を伝える(`shared/service` の Loop は変えない)。
- 作る順番(`dev-docs/rbac.md`): Deployment を `replicas: 0`、ハッシュの注釈なし、env と files なしで作る → その UID(作成の応答のもの)を持ち主にして ConfigMap と Secret(`<name>-v<版>-<UID の先頭 8 文字>`、`immutable`。秘密の値はここで初めて復号する)→ Service(ポートがあれば)→ Deployment を読み直し、UID と世代(`metadata.generation`)が判断のときと同じなら、あるべき姿(replicas は count、ハッシュ付き)に置き換える。途中で落ちてもハッシュが無いので、次の回に続きから行く。Deployment を新しく作る直前に、DB の行を読み直し、消えているか削除中なら作らない。
- 反映の差は、注釈のハッシュ(台数を除く中身)、`equality.Semantic.DeepDerivative`(あるべき姿で空の項目は無視される)、空や false や 0 が正しい項目(`replicas`、`automountServiceAccountToken`、`enableServiceLinks`、`revisionHistoryLimit`、`terminationGracePeriodSeconds`、`paused`、ホストの共有、特権、足された env やボリューム)の別の比較で見つける。違えば、selector 以外の spec 全体を置き換える。Service は type、selector、ポート(nodePort は無いこと)、externalIPs、持ち主を比べる。Conflict は上書きせず失敗を返す。ConfigMap と Secret は読まない(作って `AlreadyExists` なら作ってあるとみなす)。台数が `count` にそろうまでは、毎回作ろうとして、消されても戻す。`patch` は使わない。
- 復号は ConfigMap と Secret を作る直前だけ。復号に失敗しても、中身を作らない回(違いが無い、台数を減らす、0 台にする)は通る。
- 持ち主の判定は `shared/model` の `WorkloadID.OwnedBy`(managed-by と workload-id の両方)の1つで、reconciler、watcher、runner(Instance の一覧)が使う。持ち主の違う同じ名前のものは、reconciler は触らず、watcher は行を消さずに失敗にする。
- 削除は Foreground で、UID を条件に付ける。
- Pod: イメージは `image_digest`、トークンを渡さない、`enableServiceLinks: false`、seccomp RuntimeDefault、`capabilities.drop: [NET_RAW]`、RuntimeClass(環境変数 `RUNTIME_CLASS_NAME`。空なら付けず、起動時に警告)。メモリと一時的なディスクは requests と limits が同じ、CPU は requests だけ。env の値は ConfigMap か Secret の参照にし、直接書かない。command と args の `$` は `$$` にする。files は subPath で読み取り専用。Tenant の ResourceQuota には `pods`(環境変数 `MAX_PODS_PER_TENANT`、既定 50)が入る。
- watcher の Step `workload` は Deployment と Pod だけを読む。`status`、`reasons`(空の配列)、`ready_count`、`observed_spec_version`、`observed_generation` を1回の更新で書き、`observed_generation` が新しい行は古い判断で上書きしない。`observed_generation` は、判断に使った行を読んだときの `generation`。`running` は、Deployment の世代、Pod のひな形の版、replicas、更新済みと使える数が、すべて今のものと count のとき。`stopped` は count が 0 で、動いている Instance(失敗と成功の Pod を除く。消えている途中は含む)が無く、Deployment があれば replicas も 0 で、controller が世代に追いついているとき。削除を受け付けた行は、Deployment も動いている Instance も無いことを確かめてから消す(読めなければ残す)。
- reconciler は秘密の値を `SECRET_ENCRYPTION_KEY` で復号し、Secret を作るときだけ平文にする(`secret.Value` で包み、ログとエラーに出さない)。
- `shared/kube` は、Kubernetes への呼び出しの QPS を 100、バーストを 200 にする(読み方を informer にするのは段階 9)。

## ログの収集と保存(段階 7a)

- 各ノードの Fluent Bit(`fluent-bit/`)が `/var/log/containers` を読み、Pod のラベルを付けて(組み込みのフィルタだけ。Lua は使わない)、logger の `POST /ingest` に JSON の配列で送る。実行基盤の印(`app.kubernetes.io/managed-by=runner`)の無い Pod のログは、Fluent Bit の時点で捨てる(logger も同じ確認をする)。
- logger は全台で受け取る。鍵(`LOGGER_INGEST_KEY`、32 文字以上)を一定時間で比べ、1件ずつ検証して(ラベル、UUID、stream、時刻、行の長さ)、通ったものを1つのトランザクションでまとめて書いてから 200 を返す。1件の不正で、同じ本文の他の行は巻き込まない。鍵が違えば 401、本文が JSON の配列として読めなければ 400、16MiB を超えたら 413、DB に書けなければ 503。Fluent Bit は 5xx と 408 と 429 を送り直し、それ以外の 4xx は送り直さずに捨てる。
- 日ごと(UTC)のパーティション `logs_YYYYMMDD` は、logger が作る。名前と範囲は `model.Day` が日付から組み立て、外からの文字列は SQL に入れない。リーダーの logger が、起動時と 1 時間ごとに、今日から 2 日先までを作る。受け取りで、行の日のパーティションが無ければ(保存期間の中の日だけ)その場で作る。同時に作っても、`pg_advisory_xact_lock` で順番にするので壊れない。
- リーダーの logger は、保存期間(`LOG_RETENTION_DAYS`)を過ぎた日のパーティションを丸ごと捨て(`lock_timeout` で、ロックを取れなければ次の回に回す)、`tenants` に無い Tenant のログを小さく分けて消す。
- 受け取った中身(利用者のログ)は、logger 自身のログ、エラー、トレースに出さない。
- メトリクス: `launchs.logger.lines.received`、`.dropped`(理由ごと)、`.truncated`、`launchs.logger.write.failures`、`.write.duration`、`.write.lag`。
- 検証用の環境では、logger は Docker のネットワークの固定のアドレス(172.28.0.50)で、ホストの `127.0.0.1:18081` にも出す。Fluent Bit は `task k3s:up` が置く。

## API の認証

- `/api/` の下は、すべて `Authorization: Bearer <鍵>` を確かめる。今は PaaS の鍵(環境変数 `PAAS_API_KEY`、32 文字以上)だけ。
- 鍵はハッシュにして持ち、一定時間で比べる。
- `/healthz` は認証なし。
- 認証はあるが、まだ利用者に公開する前提ではないので、ホストの `127.0.0.1` にだけ公開する。
