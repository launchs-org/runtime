# 段階 0 の残り(2): 監視(OpenTelemetry)

- 状態: 承認済み(2026-12-21)
- ブランチ: `runner/observability`
- 元の計画: `dev-docs/plan.md` の段階 0(2026-12-21 に追加した項目)。Kubernetes のバージョンの確認は `dev-docs/specs/00a-k8s-version.md`

## 目的

migrate、runner、reconciler、watcher が、OpenTelemetry(OTel)でトレース、メトリクス、ログを出す。後の段階で足す機能にも、最初から監視が入るようにする(`dev-docs/architecture.md` の「実行基盤自身の監視」)。logger はまだ無いので、作るときに同じ仕組みを使う。

## 決めること

| 問い | 決めたこと |
|---|---|
| 送り先 | OTel の標準の環境変数(`OTEL_EXPORTER_OTLP_ENDPOINT`、`OTEL_SERVICE_NAME` など)。コードは SDK だけで書き、Datadog には Agent の OTLP の受け口で送る(`architecture.md`) |
| 送り先が無いとき | OTLP では送らず、ログは標準出力の JSON だけ。受け口を立てなくても手元で動かせるようにする |
| ログ | `log/slog` のまま。標準出力に JSON、送り先があれば OTLP にも出す。どちらにもトレースの ID(`trace_id`、`span_id`)を付ける |
| ログの書き方の変更 | トレースの ID を付けるため、context を持つ呼び出し(`slog.InfoContext`)にする。`conventions.md` の「ログ」に書いてある予定の変更で、sloglint の `context` を有効にして機械で止める |
| トレース | API の1回の呼び出しと、リーダーの仕事の1回ごとに作り、DB と Kubernetes への問い合わせを中の区間にする |
| 出すメトリクス(2026-12-21 に決定: 土台の分だけ) | runner: API の呼び出しの数、応答時間、エラーの数(パスのひな形と HTTP の番号ごと)。reconciler と watcher: リーダーかどうか(0 か 1)。全サービス: DB の接続の数と待ち時間。reconcile や状態ごとの数、回数の制限、logger の分は、機能ができる段階で足す |
| メトリクスのラベル | Tenant や Workload の ID は入れない(数が多いとメトリクスの保存先が重くなる)。パスはひな形(`/api/v1/tenants/{id}`)で入れ、実際の ID の入ったパスは入れない |
| 秘密の値 | ログにもトレースの属性にも入れない。`Authorization` ヘッダーと、`PAAS_API_KEY`、`DATABASE_URL` のパスワードを含む値は、属性にしない |
| 置き場所 | 設定と初期化は `shared/telemetry`(全サービスが使うのでサービスごとに写さない)。HTTP の計測は runner の controller の middleware。DB と Kubernetes の計測は `shared/database` と `shared/kube` |
| 検証用の環境 | OTel Collector を `compose.k3s.yaml` に置く。受け取ったものを標準出力に出す(debug exporter)。イメージは digest で固定する。runner、reconciler、watcher、migrate の送り先をそこに向ける |
| 止めるとき | 終了の指示を受けたら、溜まったものを送り切ってから止める(時間の上限つき)。送り先が落ちていてもサービスは止めず、起動もできる |

## 作るもの

| 層 | ファイル | 中身 |
|---|---|---|
| shared | `shared/telemetry/` | `Setup(ctx, serviceName)`。環境変数を読み、トレース、メトリクス、ログの提供者を作る。返した `Shutdown` で送り切る。送り先が無ければ OTLP を作らない |
| shared | `shared/telemetry/` の slog | JSON の出力に `trace_id` と `span_id` を足す handler。送り先があれば OTLP にも流す |
| shared | `shared/database` | GORM の計測(区間)、接続の数と待ち時間のメトリクス、リーダーかどうかの gauge |
| shared | `shared/kube` | Kubernetes への HTTP 呼び出しの区間(client-go の transport を包む) |
| controller | `runner/src/controller/` | HTTP の middleware(区間、呼び出しの数、応答時間、エラーの数)。`/healthz` は区間にしない(頻繁なため) |
| wire、main | 4サービスの `wire.go` | `telemetry.Setup` を最初に呼び、止めるときに `Shutdown` する。`main.go` は起動と停止だけのまま |
| lint | `.golangci.yml` | sloglint の `context: scope` を有効にする(context が使える場所だけ。PR #4 で承認済み) |
| 検証用の環境 | `compose.k3s.yaml` | `otel-collector` を足し、4サービスに `OTEL_EXPORTER_OTLP_ENDPOINT` を渡す |
| E2E | e2e の observability_test.go(新規) | 下の受け入れ条件 |
| ドキュメント | `architecture.md`、`memory.md`、`testing.md`、`operations.md`、`conventions.md`、`00-foundation.md` | 今の形、決めたこと、ログの書き方 |

## 受け入れ条件

- [x] (E2E)runner の API を呼ぶと、Collector の標準出力にトレースとメトリクスが出る
- [x] (E2E)runner のログに、そのトレースの ID(`trace_id`)が入っている
- [x] (単体テスト)送り先を渡さずに Setup すると、標準出力の JSON のログだけで動く(E2E は、別の runner を立てると遅くなるので、単体に回した)
- [x] (単体テスト)送り先が無ければ OTLP の提供者を作らない
- [x] (単体テスト)ログの JSON に `trace_id` と `span_id` が入る(区間の中のときだけ)
- [x] (単体テスト)API の呼び出しで区間とメトリクスができ、メトリクスのラベルに ID が入らない
- [x] (DB のテスト)リーダーの間は gauge が 1、止まれば 0。DB の区間ができる
- [x] `task check` と `task e2e` が通る

## テストケース

### shared/telemetry

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` が無ければ OTLP の提供者を作らず、ログは標準出力だけ | 決めること「送り先が無いとき」 | 単体 |
| 送り先があれば、トレース、メトリクス、ログの提供者を作る。サービス名は `OTEL_SERVICE_NAME` を使い、無ければ渡された名前 | 決めること「送り先」 | 単体(テスト用の記録先) |
| 区間の中で出したログに `trace_id` と `span_id` が JSON で入る。区間の外では入らない | 決めること「ログ」 | 単体 |
| ログの key は snake_case のまま(既存の書き方を壊さない) | `conventions.md` のログ | 単体 |
| `Shutdown` が溜まったものを送り切って戻る。時間の上限を超えたらエラーで戻り、固まらない | 決めること「止めるとき」 | 単体 |
| 送り先が落ちていても `Setup` は成功し、サービスは動く | 同上 | 単体(つながらない送り先を渡す) |

### controller(runner)

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| API を1回呼ぶと、区間が1つできる(名前は `GET /api/...` のひな形) | 決めること「トレース」 | 単体(テスト用の記録先) |
| 呼び出しの数、応答時間、エラーの数が、パスのひな形と番号のラベルで記録される | 決めること「出すメトリクス」 | 単体 |
| ラベルに、実際の ID の入ったパスや、Tenant、Workload の ID が入らない(知らないパスは `unmatched` などの固定の値) | 決めること「メトリクスのラベル」 | 単体 |
| `Authorization` ヘッダーの値が、区間の属性に入らない | 決めること「秘密の値」 | 単体 |
| `/healthz` は区間を作らない | 決めること「トレース」 | 単体 |
| 受け取ったトレースの ID(`traceparent`)があれば、その続きの区間にする | OTel の標準の使い方 | 単体 |

### repository / shared(本物の PostgreSQL)

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| DB への問い合わせが、親の区間の中の区間になる | 決めること「トレース」 | DB |
| SQL の値(引数)が区間の属性に入らない | 決めること「秘密の値」 | DB |
| 接続の数と待ち時間のメトリクスが出る | 決めること「出すメトリクス」 | DB |
| リーダーの間は gauge が 1、接続が切れて止まれば 0、もう一度なれば 1 | 同上 | DB |

### cluster / shared/kube

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| Kubernetes への呼び出しが、親の区間の中の区間になる | 決めること「トレース」 | 単体(`httptest` の API サーバー) |
| 区間の属性に、認証のヘッダーとトークンが入らない | 決めること「秘密の値」 | 単体 |

### reconciler、watcher

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| リーダーの仕事の1回ごとに区間ができ、失敗したら区間にエラーが付く | 決めること「トレース」 | 単体(`shared/service` の Loop) |

### E2E

| ケース | 確かめる仕様 | 確かめ方 |
|---|---|---|
| runner の API(401 になる呼び出しでもよい)を呼ぶと、Collector の標準出力に、その呼び出しのトレースと runner のメトリクスが出る | 受け入れ条件 | E2E(Collector のコンテナのログを `docker logs` で読み、条件を満たすまで繰り返し確かめる) |
| 同じトレースの ID が、runner のログに入っている | 受け入れ条件 | E2E(runner のコンテナのログ) |
| reconciler と watcher が、Collector に `leader` の gauge を送っている | 決めること「出すメトリクス」 | E2E |
| 送り先を渡さずに起動したときの動き | 受け入れ条件 | 単体に回した(`TestLoadConfig_Endpoint`、`TestTelemetry_Setup`)。別の runner を立てると遅くなるため |

## やらないこと

- reconcile の時間、Step ごとの失敗、状態ごとの Workload の数、回数の制限のメトリクス、logger のメトリクス(機能ができる段階で足す)。
- メトリクスを集める仕組み、アラート、ダッシュボード(運用の仕事。`operations.md`)。
- ログの OTLP のテストを Datadog などの実物でやること(Collector で代える)。
- DB の SQL の文そのものを属性に入れること(テーブルと操作の名前までにする)。

## リスクと注意

- 認証の前の要求も、区間とログを作る(401 や 404 も計測する)。受け取った `traceparent` も、認証の前に信用して続きの区間にする。鍵の違いで断った呼び出しも PaaS のトレースに残すため。相手が任意のトレースの ID を指定できるが、書き込める先が自分のトレースの区間に限られ、秘密の値は漏れないので、受け入れる(レビューの指摘に対する決定)。
- メトリクスのラベルのうち、HTTP のメソッドは、知っているもの以外を `_OTHER` にまとめる。認証の前の相手が、任意の文字列でメトリクスの種類を増やせないようにするため。
- ヘルスチェックのプロセスは、監視のデータを送らない(同じサービス名でリーダーの gauge の 0 を送り、動いているリーダーの値を乱すため)。
- 台ごとに `service.instance.id` を付ける。複数台のリーダーの gauge が同じ系列に重ならないようにするため。
- `http.route` のラベルは、ルーターが返すひな形そのもの(メソッド付きのひな形のときがある)。ID は入らない。
- runner の起動は、鍵の検証(`NewPaaSKey`)を監視の初期化より先に行う。鍵が短くて起動に失敗するログには `trace_id` も OTLP も付かないが、鍵の値は出ない。
- OTLP は HTTP(`http/protobuf`)だけ。gRPC は使えない(`dev-docs/operations.md`)。
- OTel の Go の SDK は、ログがまだ安定版ではない。版を固定し、`govulncheck` を通す。
- sloglint の `context` を有効にすると、既存の `slog.Info` をすべて `slog.InfoContext` に直す。直す数が多いので、機械的に置き換え、テストで確かめる。
- 計測の追加で、DB、HTTP、Kubernetes の呼び出しの形が変わる。段階 0 の既存のテストが通ることで確かめる。
- Collector の標準出力を読む E2E は、出力の形に依存する。形ではなく、トレースの ID とメトリクスの名前が出ていることだけを見る。
- E2E は時間がかかっているので、Collector の起動は他のコンテナと同時に行い、待ちを増やさない。
