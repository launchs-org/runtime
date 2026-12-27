# 設計

最終更新: 2026-12-27 01:37 JST

目指す形と用語は `dev-docs/concepts.md`、DB は `dev-docs/database.md`、Kubernetes の権限は `dev-docs/rbac.md`、実装の順番は `dev-docs/plan.md` にある。このファイルは、今のコードの形を書く。

全体の図は `dev-docs/architecture.drawio`(draw.io で開く)にある。図は段階 0 より前の形のままで、段階が進んだら描き直す。

## サービス

| サービス | 役割 | 状態 |
|---|---|---|
| migrate | Kubernetes のバージョンの確認、DB のマイグレーション、DB とクラスタの組み合わせの記録。他のサービスより先に1回だけ動く | 段階 0 |
| runner | 実行基盤の API(あるべき状態を受け取って DB に書く) | 段階 11(履歴の API)。段階 8a(`api_permissions`、Workload の鍵の確認、回数の制限)。段階 7b(ログの一覧と追尾の API)。段階 3a(Spec の送信=デプロイと巻き戻し)。段階 2(Workload の API。long_running。DB に書くだけで、クラスタへの反映は 2b)。段階 1: Tenant の API。段階 0: 認証、エラーの形、`/healthz` |
| reconciler | DB → Kubernetes(作る、変える、消す) | 段階 9b(作り方の移行)。段階 9a(片付け)。段階 8b(Workload の鍵を作って渡す)。段階 6(Route の Ingress)。段階 3a(ポートを通信の種類と番号の名前にし、入れ替えの間は Service に古い版のポートも残す(Deployment の注釈 `launchs.org/serving-ports` から)。ConfigMap と Secret の名前に版、作った時刻、env、files の指紋を足す。0 台から増やす前に設定を作る。`minReadySeconds`)。段階 2(Workload の Deployment、ConfigMap、Secret、Service)。段階 1: Tenant の namespace、NetworkPolicy、ResourceQuota。段階 0: リーダーの選出、クラスタの確認 |
| watcher | Kubernetes → DB(状態の書き戻し) | 段階 11(状態の履歴と、終わった Instance の記録)。段階 8b(古い版の鍵を使えなくする)。段階 6(Route の状態)。段階 3(状態の判断: 時計を引数にした model の関数。`settled_generation` と `unready_since`、理由、`degraded`)。段階 2(Workload の状態の書き戻しと、消え終わった行の削除)。段階 1: Tenant。段階 0: リーダーの選出、クラスタの確認 |
| logger | Fluent Bit からログを受け取って DB に書く(Kubernetes は使わない)。リーダーの1台が、パーティションの作成と古いログの片付けも行う | 段階 7a(受け取りと片付け。取得の API は 7b) |

PaaS は、別のリポジトリ [paas-v3](https://github.com/launchs-org/paas-v3) で作る(2026-12-25 に決めた)。runner の API だけを使い、このリポジトリのコードは import しない。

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
  src/                main.go / wire.go / healthcheck.go / config / controller(登録、認証、healthz) / registry(イメージの digest への固定) / cluster(接続)
                      tenant / workload / volume / route / history / log / api_key(機能ごと。中を controller、service、model、repository、cluster に分ける)
                      base(どの機能も使う部品: rule、web、table、auth) / crosstest(2 つ以上の機能にまたがるテスト)
reconciler/
  Dockerfile / docs/
  src/                main.go / wire.go / healthcheck.go / config / cluster(接続)
                      tenant / workload / volume / route / cleanup(機能ごと。中を service(Step)、model、repository、cluster(manifest の組み立てと、作る、置き換える、消す)に分ける)
                      base(どの機能も使う部品: rule、manifest、fixture) / crosstest(2 つ以上の機能にまたがるテスト)
watcher/
  Dockerfile / docs/
  src/                main.go / wire.go / healthcheck.go / config / cluster(接続)
                      tenant / workload / volume / route / history / api_key(機能ごと。中を service(Step)、model(状態の判断)、repository(状態の書き込み)、cluster(読むだけ)に分ける)
                      base(どの機能も使う部品: rule、table、pod、fixture) / crosstest(2 つ以上の機能にまたがるテスト)
logger/
  Dockerfile / docs/
  src/                main.go / wire.go / healthcheck.go / config / model(受け取った1件の検証、切り詰め、日ごとのパーティション) / controller(POST /ingest、/healthz) / service(書き込み、片付けの Step) / repository(まとめて挿入、パーティション、片付け)
otel/collector.yaml    検証用の OTel Collector の設定(受け取ったものを標準出力に出す)
deploy/                クラスタの中で動かす manifest(kustomize)。base/ が共通、k3s/ と talos/ が検証用の上書き、apply.sh が順に適用するスクリプト
fluent-bit/           各ノードでログを集める Fluent Bit の設定(fluent-bit.yaml)と manifest。deploy/base/services から読み込む
e2e/                  E2E テスト(task e2e)
tools/checks/         lint で確かめられない決まり(1文字の名前、ディレクトリの形、コメント、行数、テストの名前、サービスの足し忘れ、Dockerfile の形、列を書くサービス、文書の参照、カバレッジの下限)
tools/e2e_shard.py    CI で同時に流す E2E の分け方
tools/service_new.py  task service:new の本体(新しいサービスの骨組みと登録)
dev-docs/             開発者向けドキュメント
  guide/              初めて加わる人向けの開発ガイド。code/ は task docs:code が作る関数の一覧
  specs/              段階ごとの仕様書(template.md から作る)
  reports/            段階ごとの、テストとレビューの報告書(template.md から作る)と、テストの一覧
.golangci.yml         lint の設定(層の依存なども止める)
.claude/              Claude Code の hooks、レビュー用の agent、スキル phase-review
.githooks/            git の hooks(task hooks:install で有効にする)
.github/              CI(GitHub Actions)と PR のひな形
```

## 層の依存

`controller` -> `service` -> `repository`(DB)と `cluster`(Kubernetes)。`model` はどの層からも使う。

`service` は、イメージを digest に固定するとき、interface を通して `registry`(コンテナレジストリへの問い合わせ。runner の中のパッケージ)を使う。`registry` は DB と Kubernetes を扱わず、API の項目名を知らない(書き方の誤りは `rule.ErrInvalidImage` で返し、項目の場所は `service` が付ける)。lint の層の規則(depguard)の対象には、まだ入っていない。

接続先の確認(SSRF の防止): `registry` は、名前の解決の後、接続の直前に、実際の IP を確かめる(`net.Dialer` の `Control`)。公開のアドレス以外(ループバック、プライベート、リンクローカル、CGNAT、NAT64、6to4 など)には接続せず、リダイレクトと認証の取得先(token の realm)にも同じ確認を通す。環境変数のプロキシは使わない。断った接続は `registry_unavailable`(502)になる。許す範囲は環境変数 `REGISTRY_ALLOWED_CIDRS` で足す。

呼び出し先は interface で受け取る。`/healthz` は業務ロジックが無いので `controller` から `repository` と `cluster` を直接呼ぶ。

### 機能ごとの分割(段階 12)

runner は、機能ごとのパッケージ(`runner/src/<機能>/<層>`)に分けてある(Tenant、Workload、Volume、Route、履歴、ログ、API の鍵。Spec、job、Instance は Workload の中)。機能の外に残すのは、入り口(`runner/src/controller` の router、鍵の確認、`/healthz`)、Kubernetes への接続(`runner/src/cluster`)、レジストリへの問い合わせ(`runner/src/registry`)、設定、組み立て。

- 機能が使ってよいのは、`base` と自分の `model` だけ。ほかの機能のことは、使う側に interface を置き、`wire.go` でつなぐ(`tools/checks` が止める)。
- `base` は、特定の機能を知らない小さな部品だけ: `rule`(入力の決まりとエラー、cursor、上限、イメージの値、Tenant と Workload が無い・削除中)、`web`(HTTP の読み書きとエラーの形)、`table`(DB の部品)、`auth`(呼び出し元と権限)。変えると全部の機能に影響する。
- 機能の controller は、API の一覧を `Routes()` で返す。`router.go` は並べるだけ。何も書かなければ PaaS の鍵だけで使え、Workload の鍵に開くには、その一覧に権限(`Action`)を書く(追尾のように、つなぎ続ける API は `Follow` も)。確かめるのは `runner/src/controller/access.go`。パスに Workload の無い一覧は `Filtered` を書き、controller が `auth.PrincipalFrom` で絞る。
- 2 つの機能にまたがるテストは `runner/src/crosstest` に置く。機能の中に置くと、片方を変えただけで、もう片方のテストが全部流れ直すため。
- Volume の mount の確認(`runner/src/workload/repository/mount.go`)は、Workload と Volume の行を1つのトランザクションでロックするので、Workload の側にある。向いている Route があるときに Workload の削除やポートを断る確認(`runner/src/workload/repository/routed_ports.go`)と、Workload の数の上限の確認(`runner/src/workload/model/tenant_room.go`)も同じ。
- 逆に、Route の向け先の確認(`runner/src/route/repository/target.go`)は、要る列だけを読む自分の問い合わせで、Workload の行をロックする。

## 起動の順番

1. PostgreSQL
2. migrate: Kubernetes のバージョンが動かせる範囲(1.32 から 1.36)の中かを確かめ、マイグレーションを適用し、kube-system の UID を `cluster` テーブルに記録する(記録があれば同じかを確かめる)。範囲の外なら、DB にもクラスタの記録にも触れずに失敗する。失敗したら他のサービスは起動しない。
3. runner、reconciler、watcher: 起動時に、DB に記録したクラスタと接続先が同じかを確かめ、違えば止まる。

## Kubernetes への接続認証

- 接続の処理は `shared/kube` にあり、各サービスの `cluster` が埋め込んで使う。
- kubeconfig があればそれを、無ければ Pod の ServiceAccount を使う。
- 起動時に kube-system の namespace を読み、認証と、クラスタの ID を確かめる。

## リーダーの選出

- reconciler と watcher は複数台で動かしてよい。`shared/database` の `Leader` が、PostgreSQL の `pg_try_advisory_lock` でリーダーを1台だけ選ぶ。
- ロックは専用の接続に結び付けて持ち、5 秒ごとにその接続が生きているかを確かめる。切れていたら仕事を止め、もう一度リーダーになるのを試す。
- 使い終わった接続はプールに戻さずに捨てる。ロックを持ったままの接続が使い回されないようにするため。
- DB の接続の数には上限を付ける(`database.WithMaxOpenConns`。logger 12、runner 40、reconciler と watcher 10)。
- DB の接続には、切断に早く気づくための設定(`idle_in_transaction_session_timeout`、TCP の keepalive)を付ける(`shared/database`)。

## 監視

- migrate、runner、reconciler、watcher、logger は、起動の最初に `shared/telemetry` の `Setup` で、トレース、メトリクス、ログの提供者を作る。止めるときに、溜まったものを送り切る(上限 5 秒)。
- 送り先は OTel の標準の環境変数(`OTEL_EXPORTER_OTLP_ENDPOINT` など)。1つも無ければ OTLP では送らず、ログは標準出力の JSON だけ。送り先が落ちていても、サービスは起動できる。
- ログは `log/slog`。標準出力の JSON に、区間の中なら `trace_id` と `span_id` が付く。
- トレース: runner は API の呼び出し1回(`/healthz` を除く)、reconciler と watcher は仕事(Step)1回ごとに区間を作る。DB(GORM。SQL の値は属性に入れない)と Kubernetes(HTTP の呼び出し)は、その中の区間になる。
- メトリクス: runner と logger は API の呼び出しの数、応答時間、エラーの数(パスのひな形と HTTP の番号ごと。ID の入ったパスは入れない)。reconciler と watcher はリーダーかどうか(`launchs.leader.active`)。全サービスは DB の接続の数と待ちの回数と時間。
- 検証用の環境(`compose.k3s.yaml`)には OTel Collector を置き、受け取ったものを標準出力に出す。E2E はそのログを読んで確かめる。

## Workload の API(段階 2)

- runner は Workload と Spec を DB に書くだけで、クラスタには何も作らない。反映は reconciler(下の「Workload の反映(段階 2b)」)、状態の書き戻しは watcher。
- 作成は、入力の確認(model)→ Tenant の確認 → レジストリでイメージを digest に固定(`runner/src/registry`。DB のトランザクションの外)→ 秘密の値の暗号化 → 保存(Tenant を `FOR UPDATE` でロックして Workload の数を数え、Workload と Spec を1つのトランザクションで書く)の順。台数の変更と削除は Tenant を `FOR SHARE`、Workload を `FOR UPDATE` でロックする(順番は Tenant → Workload)。
- 秘密の値(`secret: true` の env と files)は `shared/secret` の `Value` で持ち、出力(文字列、JSON、ログ)に値が出ない。DB には AES-GCM の暗号文と鍵の ID だけが入る。鍵は環境変数 `SECRET_ENCRYPTION_KEY`。
- Instance の一覧は DB に持たず、runner が Kubernetes の Pod を読む(`runner/src/workload/cluster`)。読めなければ 503。
- 値の上限は環境変数 `MAX_*`(`runner/src/config`)で変えられる。
- 暗号文は置き場所(Workload の ID、版、env か file、名前)に結び付ける(AES-GCM の追加認証データ。`shared/secret` の `Slot`)。DB に書ける人が、暗号文を別の場所に写しても復号できない。
- `workloads.generation`(runner。台数を変えるたびに +1)と `observed_generation`(watcher)が違う間、API は `progressing` を返す(変えた直後に古い `running` が返らない)。同じ台数への変更は増やさない。
- Instance の問い合わせには 5 秒の上限がある。`last_error` は、失敗とみなす待ちの理由と、一番新しい終了だけを入れる。

## デプロイと巻き戻し(段階 3a)

- `POST /workloads/{id}/specs`(デプロイ)と `POST /workloads/{id}/rollback`。本文は Spec そのもので、入力の誤りの場所に `spec.` が付かない。
- デプロイの手順は、入力の確認(model)→ Workload が変えられるかの確認(無いか削除中なら、レジストリに問い合わせる前に断る)→ digest への固定(トランザクションの外)→ 保存。保存は Tenant を `FOR SHARE`、Workload を `FOR UPDATE` でロックし、その後に別の文で今の版と一番大きい版を読む(1つの文の JOIN と FOR UPDATE だと、ロックを待った後に古い版の行が見えることがあるため。台数の変更と削除も同じ手順で、応答の `internal_address` が新しい版のものになる)。
- 比較は `model.Spec.SameContent`(env、files、ports は並び順を無視、command と args は順番も見る、`secret` の印と値は定数時間で比べる)。今の版の秘密の値は service が渡す関数(`model.Opener`)で復号して比べる。復号できなければ違う中身とみなし、警告をログに出す(値、鍵、暗号文は出さない)。
- 新しい版の番号は一番大きい版 + 1。秘密の値の暗号化は版が決まってから行う(暗号文は版に結び付くため)。同じ中身のデプロイ、今の版への巻き戻し、同じ台数への変更は、何も書かない(`updated_at` と `generation` も)。
- reconciler は、コンテナのポート名、Service のポート名、`targetPort` を、通信の種類と番号の名前(`t80`、`u53`。http は TCP なので `t`)にする。同じ Workload の中で、同じ番号の TCP は2つ入らないので、ぶつからない。
- 最後に入れ替えが終わった版のポートを、Deployment の注釈 `launchs.org/serving-ports`(`t80,u53` の形。並びは種類、番号の順)に持つ。入れ替えが終わったのを見た回(ハッシュが同じで終わっている)に、今の版のポート(ひな形のコンテナのポート)が注釈と違えば、注釈だけを更新する(spec は変えず、resourceVersion 付き。1 版につき 1 回。Conflict は次の回に任せる。置き換えと同じ回なら 1 回の Update にまとめる)。Deployment を置き換えるとき、今の版の入れ替えが終わっていれば(今の Deployment 自身のハッシュで判断)その版のポートを書き、終わっていなければ前の注釈を引き継ぐ。空の値の注釈は「ポートの無い版が終わった」、注釈が無いのは「記録が無い」。読めない注釈は無視する。Service のポートは、入れ替えが終わるまで「新しい版 + 注釈のポート」、終わったら新しい版だけ。今の Service のポートは読まないので、手で消されても、失敗が続いても、古い版のポートを忘れない(Service が消えていれば、ポートの無い新しい版でも、注釈のポートで作り直す)。Service の更新と注釈は同じ値から作る。どちらも 50 個までで、Service の上限 100 個に収まる。入れ替えの途中でも、type、selector、nodePort、externalIPs、持ち主、`targetPort` は直す。ポートの無い版になったときの Service の削除も、入れ替えが終わってから、UID と resourceVersion を条件にして行う。
- 「入れ替えが終わった」は、Deployment の controller が最新の世代を見ていて、Pod のひな形が今の版(送ったハッシュ)で、更新済み、使える、全体の数が、Deployment 自身の replicas とすべて等しいとき(`rolloutFinished`)。台数を変える回を入れ替えの途中と見なして、要らない ConfigMap と Secret の作り直し(復号)を試さないため、比べる相手は、これから置き換える `count` ではなく今の replicas。
- ConfigMap と Secret の名前は `<name>-v<版>-<Deployment の UID の先頭 8 文字>-<Spec の行の指紋 8 文字>`。指紋は、保存した Spec の行(暗号文のまま、作った時刻を含む)の SHA-256 の先頭 8 文字で、DB を戻すなどで同じ版の番号に違う中身が入ったときに、古い ConfigMap と Secret を「作ってある」と取り違えないため。作り直しは、入れ替えが終わるまで試す(古い Pod が足りていても、新しい版の設定が消えていれば作る)。
- `minReadySeconds: 10`(準備ができてから 10 秒たつまで、準備できたとみなさない)。起動してすぐ落ちる版を、成功と誤判定しない。
- Deployment を置き換える直前に、DB の `generation` が判断に使った行のままかを確かめる(巻き戻しなどで変わっていたら、何もせず、失敗にもせず、次の回に読み直す)。
- watcher の `stopped` は、Deployment があれば、Pod のひな形が今の版であることも条件にする(0 台にすると同時に版を変えたとき、古い版のまま反映済みにしないため)。
- Spec の一覧は、env の値と files の中身の合計が 8MiB を超える手前で切り、`next_cursor` で続ける(最低 1 件は返す)。DB は、まず大きさだけを読み、返す版の本文だけを読む。応答の JSON は HTML の文字を変えない。
- 今の版の Spec の行が無いのは DB の不整合なので、404 ではなく 500 にして、ログに残す。

## Workload の反映(段階 2b)

- reconciler の Step `workload` は Tenant の Step の後に動く。Tenant の `status` が `ready` で削除中でないものだけを反映する(通信の制限と上限が無いまま Pod を動かさないため)。削除は `ready` を待たない。Tenant が削除中なら何もしない(namespace ごと消える)。1つの失敗で他を止めない。
- 同じ回に Tenant の反映が失敗した Tenant の Workload は、反映しない(削除は行う)。Step どうしは `TenantResults`(`reconciler/src/base/rule`)で失敗を伝える(`shared/service` の Loop は変えない)。
- 作る順番(`dev-docs/rbac.md`): Deployment を `replicas: 0`、ハッシュの注釈なし、env と files なしで作る → その UID(作成の応答のもの)を持ち主にして ConfigMap と Secret(`<name>-v<版>-<UID の先頭 8 文字>`、`immutable`。秘密の値はここで初めて復号する)→ Service(ポートがあれば)→ Deployment を読み直し、UID と世代(`metadata.generation`)が判断のときと同じなら、あるべき姿(replicas は count、ハッシュ付き)に置き換える。途中で落ちてもハッシュが無いので、次の回に続きから行く。Deployment を新しく作る直前に、DB の行を読み直し、消えているか削除中なら作らない。
- 0 台から台数を増やすときは、増やす前に ConfigMap と Secret を作り(0 台の間は作っていないため)、作れなければ台数を増やさない。すでに動いている台数の変更は、作り直しに失敗しても続ける。ConfigMap と Secret の名前の指紋は、版、作った時刻、env、files(暗号文のまま)だけから作る(ほかの項目を足しても名前が変わらないように)。
- 反映の差は、注釈のハッシュ(台数を除く中身)、`equality.Semantic.DeepDerivative`(あるべき姿で空の項目は無視される)、空や false や 0 が正しい項目(`replicas`、`automountServiceAccountToken`、`enableServiceLinks`、`revisionHistoryLimit`、`terminationGracePeriodSeconds`、`paused`、ホストの共有、特権、足された env やボリューム)の別の比較で見つける。違えば、selector 以外の spec 全体を置き換える。Service は type、selector、ポート(nodePort は無いこと)、externalIPs、持ち主を比べる。Conflict は上書きせず失敗を返す。ConfigMap と Secret は読まない(作って `AlreadyExists` なら作ってあるとみなす)。台数が `count` にそろうまでは、毎回作ろうとして、消されても戻す。`patch` は使わない。
- 復号は ConfigMap と Secret を作る直前だけ。復号に失敗しても、中身を作らない回(違いが無い、台数を減らす、0 台にする)は通る。
- `image_pull_auth` のある版は、`kubernetes.io/dockerconfigjson` の Secret(`<設定の名前>-pull`、`immutable`)を版ごとの Secret と一緒に作り、Pod の `imagePullSecrets` に指定して `imagePullPolicy: Always` にする。鍵の無い Pod は `IfNotPresent` のままなので、ノードに残ったイメージを別の Pod が使えないようにするのは Kubernetes の役目で、1.35 以降(`KubeletEnsureSecretPulledImages` が既定で有効)が要る。1.34 以前では、イメージの名前と digest を知っていれば、同じノードで鍵なしに使える。Docker Hub のキーは `https://index.docker.io/v1/`。指定の無い版の manifest は変えない。版の片付けと job の作り直しでは、指定の有無を見ずに消しに行く(片付けは Spec の中身を読まないため)。
- runner は、タグを digest に固定する問い合わせにも `image_pull_auth` を使う(`runner/src/registry`)。認証情報は、イメージのレジストリと、レジストリが示した token の取得先(realm。別のホストのことがある)に送る。https のレジストリでは、平文(http)では送らない。接続先の確認(Guard)はどちらにも効く。
- 持ち主の判定は `shared/model` の `WorkloadID.OwnedBy`(managed-by と workload-id の両方)の1つで、reconciler、watcher、runner(Instance の一覧)が使う。持ち主の違う同じ名前のものは、reconciler は触らず、watcher は行を消さずに失敗にする。
- 削除は Foreground で、UID を条件に付ける。
- Pod: イメージは `image_digest`、トークンを渡さない、`enableServiceLinks: false`、seccomp RuntimeDefault(`job` の `profile: rootless_build` だけは `Localhost` の `launchs/rootless-build.json`。ファイルは `deploy/base/node-setup` の DaemonSet がノードに置く)、`capabilities.drop: [NET_RAW]`、RuntimeClass(環境変数 `RUNTIME_CLASS_NAME`。空なら付けず、起動時に警告)。メモリと一時的なディスクは requests と limits が同じ、CPU は requests だけ。env の値は ConfigMap か Secret の参照にし、直接書かない。command と args の `$` は `$$` にする。files は subPath で読み取り専用。Tenant の ResourceQuota には `pods`(環境変数 `MAX_PODS_PER_TENANT`、既定 50)が入る。
- watcher の Step `workload` は Deployment と Pod だけを読む。`status`、`reasons`(空の配列)、`ready_count`、`observed_spec_version`、`observed_generation` を1回の更新で書き、`observed_generation` が新しい行は古い判断で上書きしない。`observed_generation` は、判断に使った行を読んだときの `generation`。`running` は、Deployment の世代、Pod のひな形の版、replicas、更新済みと使える数が、すべて今のものと count のとき。`stopped` は count が 0 で、動いている Instance(失敗と成功の Pod を除く。消えている途中は含む)が無く、Deployment があれば replicas も 0 で、controller が世代に追いついているとき。削除を受け付けた行は、Deployment も動いている Instance も無いことを確かめてから消す(読めなければ残す)。
- reconciler は秘密の値を `SECRET_ENCRYPTION_KEY` で復号し、Secret を作るときだけ平文にする(`secret.Value` で包み、ログとエラーに出さない)。
- `shared/kube` は、Kubernetes への呼び出しの QPS を 100、バーストを 200 にする(変化は watch で受け取る。下の「読み方(段階 9c)」)。

## ログの収集と保存(段階 7a)

- 各ノードの Fluent Bit(`fluent-bit/`)が `/var/log/containers` を読み、Pod のラベルを付けて(組み込みのフィルタだけ。Lua は使わない)、logger の `POST /ingest` に JSON の配列で送る。読むのは Tenant の namespace(`*_t-*_*.log`)のファイルだけ。行は CRI の形(時刻、stream、P か F、本文)を1行ずつ読み、つなぎ直さない(つなぐと、改行なしで出し続けるコンテナ 1 つで Fluent Bit が落ちる)。続きがある行には `partial` の印を付けて保存し、つなぐのは使う側にする。ラベルを取れなかったものも Fluent Bit では捨てず、logger が実行基盤の印(`app.kubernetes.io/managed-by=runner`)とラベルを確かめて、捨てた数に入れる。
- logger は全台で受け取る。鍵(`LOGGER_INGEST_KEY`、32 文字以上)を一定時間で比べ、1件ずつ検証して(ラベル、UUID、stream、時刻、行の長さ)、通ったものを、列ごとの配列を渡す1つの `INSERT ... SELECT ... FROM unnest(...)`(行の数で SQL の文が変わらない)でまとめて書いてから 200 を返す。1件の不正で、同じ本文の他の行は巻き込まない。鍵が違えば 401、JSON の書き方の誤りは 400、16MiB を超えたら 413。本文の受信が途中で切れた、時間切れ、DB に書けない、同時に処理する本文(8 つ)を超えて 5 秒待っても空かないときは 503。配列は1件ずつ読む。断った 401、400、413、503 は、1 分に 1 回、その間の数をまとめた警告に出し、呼び出しの数と応答時間は `shared/httpobserve`(runner と共通)が記録する。Fluent Bit は 5xx と 408 と 429 を送り直し、それ以外の 4xx は送り直さずに捨てる。
- 日ごと(UTC)のパーティション `logs_YYYYMMDD` は、logger が作る。名前と範囲は `model.Day` が日付から組み立て、外からの文字列は SQL に入れない。リーダーの logger が、起動時と 10 分ごとに、今日から 2 日先までを作る。受け取りで、行の日のパーティションが無ければ(保存期間の中の日だけ)その場で作る。同時に作っても、`pg_advisory_xact_lock` で順番にするので壊れない。
- リーダーの logger は、保存期間(`LOG_RETENTION_DAYS`)を過ぎた日のパーティションを丸ごと捨てる(`lock_timeout` で、ロックを取れなければ次の回に回す。捨てる前に DB の時計と比べ、5 分より違えば捨てずに警告する)。`tenants` に無い Tenant のログは、索引の飛ばし読み(再帰 CTE)で Tenant の ID を集め、Tenant ごとに小さく分けて、消し終わるまで(1 回の仕事の時間の上限まで)続けて消す。リーダーの選出は reconciler、watcher と同じ(`shared/database` の `Leader`)。
- 受け取った中身(利用者のログ)は、logger 自身のログ、エラー、トレースに出さない。
- メトリクス: `launchs.logger.lines.received`、`.dropped`(理由ごと)、`.truncated`、`launchs.logger.write.failures`、`.write.duration`、`.write.lag`。
- 検証用の環境では、logger をホストの `127.0.0.1:18081`(スロット 1 は 18083)にも出す。

## ログの一覧の API(段階 7b)

- `GET /workloads/{id}/logs` と `GET /tenants/{id}/logs`。runner は `logs` を読むだけ(書くのは logger)。
- 並びは `(time, id)`。`since` があれば新しい方へ、無ければ新しい方から古い方へ読み、cursor は向きを持つ。応答の1ページはいつも古い順。
- `message` の合計 8MiB の切り取りは、SQL の中で数えて行う(大きい量を runner に運ばないため)。
- Workload のログは行が消えると 404。その後は Tenant のログの API で `workload_id` を指定して読む。Tenant でも絞るので、別の Tenant の ID を指定しても何も返らない。
- 追尾(`follow=true`、SSE)は、書いたトランザクションの番号 `xid` と `id` の順に、`xid < pg_snapshot_xmin` の行だけを返す(番号の境と行は1つの SQL 文で読む)。後から前の位置に行が現れないので、抜けも重複も無い。
- 追尾の毎秒の読み込みは、専用の接続(10 本まで。DB の計測なし)で行う。runner の DB の接続は合計 40 本のまま。
- 追尾の呼び出しは、区間と応答時間に入れない(`shared/httpobserve` の `WithLongLived`)。つながっている数と時間は別のメトリクス。
- runner の停止では、`http.Server` の `RegisterOnShutdown` で追尾を閉じる。

## job(段階 4)

- runner は `type: job` を DB に書くだけ。台数、再起動、ポート、ヘルスチェックは持たず、版や台数を変える操作は 409。終わった job は数の上限に数えない。
- reconciler の Step `job`: Job を `suspend: true` で作る → その UID を持ち主に ConfigMap と Secret を作る → `workloads.job_started_at` を書く → `suspend: false`。Job の Pod のひな形は後から変えられないので、設定の名前は UID ではなく Spec の指紋で決める。`job_started_at` があるのに Job が無ければ作り直さない。`finished_at` から 30 秒たったら Job を消す。
- watcher の Step `job`: Job の条件 `Complete` と `Failed` で結果を記録する。`InvalidImageName` と `CreateContainerConfigError` は条件を待たずに `failed`。始めた後で Job が無ければ `failed`。記録した行は変えない。

## パイプライン(段階 15)

- Workload の機能の中にある(Spec、mounts の確認、行の作成を使うため)。runner は Tenant → Volume の順にロックして、`pipelines`、workspace の `volumes`(`ws-` + ID)、全部の step の `workloads` と `specs` を 1 つのトランザクションで作る。
- reconciler の Step `job`: 順番が来た step(前が全部 `succeeded`、制限時間の前)だけ Job を作る。始めた記録を書く `UPDATE` でも同じ条件を確かめる。Job の `activeDeadlineSeconds` は、step の `timeout_seconds` と全体の残り時間の短い方(全体の制限時間で Kubernetes が止める)。指紋や Pod のひな形は変えない。
- watcher の Step `pipeline`(`job` の後。DB だけを読む): 前が成功でなければ後ろを `skipped`、時間切れなら始めていない step を `skipped`。始めた step は Job の結果(JobStep)を優先し、6 分たっても終わらないときだけ `failed`。step が全部終わったのを読んだ回に、パイプラインの `status` を書く。`pending` は DB に書かず、`status` が NULL の step を runner がそう返す。
- workspace の片付けは、`pipelines.finished_at` から判断する(reconciler が PVC を消し、watcher が行を消す)。削除の受け付けと違い、DB の列を書き足さない。

## Volume(段階 5)

- runner は `volumes` を DB に書く。容量の合計は Tenant を `FOR UPDATE` でロックして確かめる(削除中も数える)。
- reconciler の Step `volume`(Tenant の後、Workload の前): PVC を作り、容量は増やすだけ。専有は ReadWriteOnce、共有は ReadWriteMany。容量の変更は PVC が `Bound` になってから。ストレージクラスは `STORAGE_CLASS_NAME` と `SHARED_STORAGE_CLASS_NAME`(空ならクラスタの既定)。増やすのを断られたら、PVC の注釈 `launchs.org/resize-error` に理由を書く。
- watcher の Step `volume`: PVC が `Bound` か `Pending` なら `ready`。実際の容量を `observed_size_gib` に書き、`size_gib` より小さい間は `resizing`。削除を受け付けた行は、PVC が無くなってから消す。

- Spec の `mounts` は `spec_mounts` に持つ。Workload の作成、デプロイ、巻き戻しは、Tenant → Volume(`FOR UPDATE`)→ Workload の順にロックして、Volume の有無、専有の使用中、台数を確かめる(`model.CheckMounts`)。台数を増やすときも確かめる。使われている Volume の削除は 409。今の版への反映が終わるまでは、最後に反映が終わった後で今の版から外れた版(`superseded_versions`)の mounts も使用中とみなす(その Instance がまだ書いていることがあるため)。終わった job は数えない。
- reconciler は PVC を Pod にマウントし、専有の Volume を使う Deployment は `Recreate` にする。

## 履歴(段階 11)

- `GET /workloads/{id}/events`(状態の履歴)と `GET /workloads/{id}/instance-exits`(終わった Instance)。runner は読むだけで、書くのは watcher。
- 状態の履歴は、`Workload.EventOf` と `Job.EventOf` が、利用者から見て変わったかを決め、状態の更新と同じトランザクションで足す。
- 終わった Instance は、watcher の `cluster.ExitCollector` が、watch の通知(`shared/kube` の `HandlePods`)から実行基盤の言葉に直して `service.ExitQueue` に入れ、`InstanceExitStep` が書く。止められた Pod は終了コードが付いた直後に消えるので、数秒ごとの読み直しでは見られないため。
- この記録だけは、リーダーでない台も行う。リーダーが止まってから次が決まるまでに消えた Pod も残すため。同じ終了は DB で1行になる(終了コードの分からないものは、時刻が台ごとにずれるので、起動の時刻で見分ける)。起動したときに今ある Pod が全部届くので、全台が止まっている間に再起動したものも拾う。その間に消えた Pod は残らない。
- 基盤の都合で消されたもの(ノードの不調、ノードの入れ替え、優先度の高い Pod への明け渡し。Pod の条件 `DisruptionTarget`)は、`stopped` ではなく `evicted` にする。
- Step `history_cleanup` が、10 分ごとに古い履歴を消す。

## 使用量(段階 13a)

- リーダーの watcher が `USAGE_INTERVAL`(既定 5 秒)ごとに読み、測り直された Instance の分だけを `usage_samples` に書く。状態の書き戻しとは別の `Loop` で動かし、遅いノードが状態の反映を待たせないようにする。
- 読む所は `usage/service` の interface `UsageSource`(「すべての Instance の、累計の CPU、今のメモリ、累計の通信量」)だけ。Kubernetes 以外で動かすときは、これを満たすものを作り、`wire.go` の `wireUsage` で替える。計算、保存、API はそのまま使える。
- Kubernetes では `usage/cluster` の `Kubelet` が、各ノードの kubelet の `/stats/summary` を直接読む。ノードの住所は Pod の `hostIP` から分かるので、ノードの一覧は読まない。Pod とは UID で結ぶ。
- CPU は、累計の差を時間で割って出す。瞬間の値だと、読む間の山を見逃すため。前の値はメモリに持つだけなので、リーダーが替わると、最初の 1 回は書かない。
- kubelet の証明書は、API サーバーと同じ CA で確かめる。違う CA なら `KUBELET_CA_FILE`、検証用のクラスタで確かめられないときだけ `KUBELET_INSECURE_TLS=true`。
- API(`GET /workloads/{id}/usage`)は、24 時間以内なら `usage_samples`、それより前からなら `usage_minutes` を読む。30 秒(まとめからは 1 分)の枠ごとに Instance の値を足してから、点の間隔でまとめる。先に長い間隔でまとめると、入れ替わった Instance まで足されるため。値のそろわない直前の枠は返さない。

## アクセスログ(段階 13b)

- 流れは、Traefik の標準のアクセスログ(JSON)→ Fluent Bit → logger の `POST /ingest/access` → `access_logs` → runner の `GET /routes/{id}/access-logs`。自作のプラグインは使わない(全部の通信が通る所なので、不具合が全サイトに及ぶため)。
- `POST /ingest/access` は、入口の種類によらない形(`route_name`、`tenant_name`、`time`、`method`、`host`、`path`、`status`、`duration_nanos`、`sent_bytes`、`client`)で受ける。Traefik の項目名を知っているのは `fluent-bit/fluent-bit.yaml` だけなので、入口を替えるときは、そこだけを直す。
- どの Route のものかは、Ingress の名前(`r-<ID>`)で決める。DB に無い Route と、Tenant の合わないものは捨てる。
- 秘密の値を残さないよう、クエリとヘッダーは Traefik が出さず、logger も `?` から後ろを切る。
- 1 つの Route が 1 分(アクセスの時刻)に残せる数は `ACCESS_LOG_LIMIT_PER_MINUTE`(既定 6000)。超えた分は捨て、捨てた数は、メトリクス `launchs.logger.access.lines.dropped` の `rate_limited` に出る。数は logger ごとに持つので、2 台なら全体では 2 倍まで通る。
- 同時に処理する本文の数(`IngestGate`)は、コンテナのログと共用する。DB の接続とメモリは全体で1つのため。
- 日ごとの表の作成と片付けは、`repository.PartitionedTable` を、`logs` と `access_logs` が共用する。
- 1 行が 16KiB を超えるもの(とても長い URL)は、コンテナランタイムが行を分けるので読めず、残らない。

## Route(段階 6)

- runner は `routes` を DB に書く。host と path は使える文字を並べて許す(`runner/src/route/model/address.go`)。Ingress コントローラーが path をルールの文にそのまま埋め込むので、バッククォートなどを通すと、他の Tenant の host を奪えるため。
- 作成と付け替えは、向け先の Workload を `FOR SHARE` でロックし、今の版の http のポートかを確かめる。Workload の削除、デプロイ、巻き戻しは、Workload を `FOR UPDATE` でロックした後に、向いている Route(削除を受け付けたものは除く)を確かめて 409 にする。
- `generation` と `observed_generation` が違う間、API は `creating` を返す(付け替えた直後に、古い向け先のまま `ready` と返さないため)。
- reconciler の Step `route`(Volume の後、Workload の前): Ingress(名前は `r-` + ID)を作る、置き換える、消す。path は `Exact` の `/api` と `Prefix` の `/api/` の2つに分ける(Traefik の `Prefix` は文字列の前方一致のため)。優先順位は注釈 `traefik.ingress.kubernetes.io/router.priority` で、path の長い方を勝たせる。種類は `INGRESS_CLASS_NAME`(空ならクラスタの既定)。向け先のポートの番号は、反映し終わった版(`observed_spec_version`)のものを先に使う。
- watcher の Step `route`(Workload の前): Ingress の注釈 `launchs.org/route-generation` が `routes.generation` と同じなら `ready`。削除を受け付けた行は、Ingress が無くなってから消す。Route の行が残っている間は、向け先の Workload の行を消さない(外部キーがあるため)。
- 検証用の k3s は、付属の Traefik を使い、その HTTP の入口を `127.0.0.1:18084`(スロット 1 は 18085)に出す。

## 片付け(段階 9a)

- reconciler の Step `cleanup`(反映の後、`CLEANUP_INTERVAL` ごと)。1つの失敗で、ほかを止めない。
- DB に行の無いもの: 印の付いた Namespace、Deployment、Job、Service、PVC、Ingress の一覧を読み、**その後で** DB の ID を読んで、行の無いものを UID を条件に消す(逆の順番だと、作ったばかりのものを消す)。ID のラベルが UUID でないものは、消さずに警告する。
- 古い版: 反映が終わった Workload の、今の版でなく、新しい方から `SPEC_HISTORY_LIMIT` 個に入らない版。ConfigMap と Secret を名前で消し(読む権限は無い)、Workload の行をロックして条件を確かめ直してから、`specs` の行を消す。
- 使えなくなった鍵: 鍵の Secret を消してから、`workload_api_keys` の行を消す。鍵の行が残っている版は、片付けない。

## 作り方の移行(段階 9b)

- reconciler のイメージのサブコマンド `migrate-manifests`(`service.ManifestMigration`)。migrate の後、runner、reconciler、watcher の前に 1 回だけ動く。
- 反映が終わっている(`settled_generation = generation`)`long_running` のうち、注釈のハッシュが今の作り方と違うものを、普段の反映と同じ `ApplyWorkload` で置き換え、入れ替えが終わるまで待つ。`MANIFEST_MIGRATION_PARALLEL` 個ずつ。
- reconciler と同じリーダーのロックを取って動く(`database.Leader.RunOnce`)。古い reconciler が動いたままなら失敗する。
- 終わらなければ `degraded`(`migration_failed`)を書いて次へ進み、成功で終わる。

## 読み方(段階 9c)

- reconciler はリーダーの間だけ、watcher は全台が、印の付いたものを watch で受け取り、手元に写しを持つ(`shared/kube` の `StartCache`)。ConfigMap と Secret は対象にしない。
- watcher は、変わったものを `Queue`(`shared/service`)に積み、間隔(`WATCH_INTERVAL`)を待たずに、その1つだけを見直す(`Loop.Watch`、Step の `RunFor`)。
  - 積むのは `model.Change`(実行基盤の種類と ID)だけで、何が起きたかは積まない。待っている間に同じものがまた届けば1つにまとめる。
  - Kubernetes の変化を実行基盤の言葉に直すのは `shared/kube` の `changes.go` と、watcher の `cluster` の `ExitCollector` だけ。別の基盤で動かすときは、ここと `cluster` を替え、キューから先はそのまま使う。
  - キューはメモリの中だけに持つ。リーダーになるたびに全部を見直すので、消えても今の状態に追いつく。間隔ごとの全部の見直しも続ける(DB の変化、時間がたつだけで変わる判断、失敗したもの、取りこぼしのため)。
- 1つずつの仕事は `shared/model` の `CachedFirst` で動かす。まず写しを読んで判断し、書く必要があったとき(`ErrNeedLive`)だけ、API を読んで最初からやり直す。写しは「何もしなくてよい」と判断するためだけに使うので、古くても反映が遅れるだけになる。
- 写しを読んだ判断のまま Kubernetes に書くことは、HTTP の通信の直前(`readOnlyTransport`)で断る。DB に書く所は、直前で `RequireLive` を呼ぶ(watcher の状態の書き込みと行の削除、鍵の失効、job を始めた記録)。**watcher に書く所を足すときは、必ず呼ぶ。**
- 写しに無いもの、写しができる前、写しで答えられない条件の一覧は、API を読む。
- 片付け(9a)と作り方の移行(9b)は、いつも API を読む。

## クラスタの中で動かす(段階 10)

- `deploy/base` は、`system`(Namespace、ServiceAccount、権限、NetworkPolicy)、`migrate`、`migrate-manifests`、`services` の4つに分かれ、この順に適用する。設定は ConfigMap(`launchs-common` と `launchs-<サービス>`)、秘密の値は Secret `launchs-secrets` で、どちらも環境ごとに用意する。
- `launchs-system` に入る通信は全部塞ぎ、runner は `launchs.org/api-access=true` の Pod から、logger は Fluent Bit からだけ許す。
- Workload から API への通信は、クラスタの中なら `LAUNCHS_API_NAMESPACE`(namespace と runner のラベルで許す)、外なら `LAUNCHS_API_CIDRS`(範囲で許す)。どちらか1つだけを設定する。NetworkPolicy は Service の IP を Pod の IP に変換した後で判断されるので、中にあるときは範囲で書けない。
- 権限が `rbac.md` の表とちょうど同じことは、E2E の `TestRBAC_ExactlyTheTable` が確かめる。表を変えたら、`deploy/base/system/rbac.yaml` とこのテストも変える。
- 検証用の環境(`task k3s:up`)では、PostgreSQL と OTel Collector だけが Docker のコンテナで、実行基盤は k3s の中で動く。`task up` は、手元で直すために、今までどおり Docker で動かす。

## API の認証

- `/api/` の下は、すべて `Authorization: Bearer <鍵>` を確かめる。鍵は、PaaS の鍵(環境変数 `PAAS_API_KEY`、32 文字以上)と、Workload の鍵(段階 8)。
- 鍵はハッシュにして持ち、一定時間で比べる。
- Workload の鍵で使える API は、機能の API の一覧(`Routes()`)に、要る権限(`Action`)か、読めるものだけに自分で絞る印(`Filtered`。Workload の一覧だけ)を書いたものだけ。`runner/src/controller/access.go` が、PaaS の鍵とは別の対応表を作るので、API を足しても、書かなければ 403 のまま。
- Workload の鍵の形(`lk_<鍵の ID>_<値>`)、作り方、ハッシュは `shared/secret`。値は、鍵の ID から `SECRET_ENCRYPTION_KEY` で導く(reconciler が Secret を読まずに、同じ鍵を渡し直せるように)。
- 呼び出し回数は、認証を通った後に、鍵ごとに runner のメモリの中で数える(`service.KeyLimiter`)。
- 鍵を用意するのは reconciler(`service.APIKeyIssuer`)。`api_permissions` のある版を反映するとき、DB に行(ハッシュ)を書いてから、鍵だけの Secret(`<設定の名前>-key-<鍵の ID>`)を作り、環境変数 `LAUNCHS_API_TOKEN` と `LAUNCHS_API_URL` で渡す。暗号化の鍵が変わって作り直せないときは、Secret を作る回だけが失敗し、台数を減らす回と 0 台にする回は通る。
- API への通信は、Tenant ごとの NetworkPolicy `launchs-api` が、ラベル `launchs.org/api-access=true` の Pod にだけ許す(宛先は `LAUNCHS_API_CIDRS`、ポートは URL のもの)。
- 使えなくするのは watcher の Step `api_key`。今の版でなく、反映が終わっていて、その版の Pod が(消えている途中も含めて)無い鍵に `revoked_at` を入れる。条件は、書く文の中でもう一度確かめる。
- `/healthz` は認証なし。
- 認証はあるが、まだ利用者に公開する前提ではないので、ホストの `127.0.0.1` にだけ公開する。
