# 段階 0: 土台

- 状態: 完了(2026-12-21)
- ブランチ: `runner/foundation`(作ったもの)。残りは `migrate/k8s-version-check`(00a)と `runner/observability`(00b)で作った
- 元の計画: `dev-docs/plan.md` の段階 0

段階 0 は、仕様書の流れ(`dev-docs/review.md`)を作る前に作った。この仕様書は、後から書いたもの。作ったテストと計画を突き合わせ、テストケースの抜けを利用者にレビューしてもらうために書く。

## 目的

新しい設計の土台を作る。migrate、runner の API の骨組み、reconciler と watcher のリーダーの選出とクラスタの確認、検証用の環境と E2E。監視(OTel)と Kubernetes のバージョンの確認もこの段階に入れる(2026-12-21 に追加)。

## 決めること

| 問い | 決めたこと |
|---|---|
| 下の「追加の案」のテストを書くか | 必須の環境変数だけ書く(2026-12-21)。残りは今のまま書かない |
| 本文が大きすぎるときの答え方 | 2MiB を超えたら 400(`invalid_request`)のまま(2026-12-21)。openapi.yaml に書いた |

## 作るもの

| 層 | 中身 | 状態 |
|---|---|---|
| migrate | goose の SQL の適用、`cluster` テーブルにクラスタの ID を記録 | 作った |
| migrate | Kubernetes のバージョンの確認(1.32〜1.35) | 作った(`00a-k8s-version.md`) |
| runner | PaaS の鍵での認証、エラーの形、Content-Type の確認、`/healthz` | 作った |
| reconciler、watcher | リーダーの選出、クラスタの確認、DB 接続のタイムアウト | 作った |
| 全サービス | 監視(OTel のメトリクス、トレース、ログ) | 作った(`00b-observability.md`) |
| 検証用の環境 | `task k3s:up`、`task e2e`、OTel Collector | 作った |

## 受け入れ条件

- [x] (E2E)`/healthz` は鍵なしで 200。鍵なし、違う鍵で 401。知らないパスは 404
- [x] (E2E)migrate が、DB に検証用のクラスタの ID を記録している
- [x] (E2E)API を呼ぶと、OTel Collector にトレースとメトリクスが届き、runner のログに同じトレースの ID が入る
- [x] (DB のテスト)migrate を2回動かしても、2回目は何もしない
- [x] (DB のテスト)`cluster` の ID が違うと、reconciler と watcher は何もせずに止まる
- [x] (DB のテスト)リーダーは1つだけ。リーダーの接続を切ると、もう1つがリーダーになる
- [x] (単体テスト)Kubernetes のバージョンが範囲の外なら migrate が失敗する

## テストケース

確かめる仕様は、model、service、repository が `dev-docs/architecture.md`(起動の順番、リーダーの選出、API の認証)と `dev-docs/concepts.md`、controller と E2E が `runner/docs/openapi.yaml` と上の受け入れ条件。この仕様書は後から書いたので、ケースごとの「確かめる仕様」の列は付けず、節ごとにまとめて書く。

「ある」は、今そのテストがあるもの。「まだ」は、まだ作っていない機能のテスト。「追加の案」は、作った機能なのにテストが無いもので、書くかどうかをレビューで決める。

### model

| ケース | 状態 | テスト |
|---|---|---|
| クラスタの ID があれば作れる。空と空白だけは断る | ある | `shared/model/cluster_test.go` |
| 記録したクラスタと同じなら通り、違えば `ErrClusterMismatch` | ある | 同上 |
| PaaS の鍵は 32 文字以上で作れる。31 文字と空は断る | ある | `runner/src/api_key/model/key_test.go` |
| PaaS の鍵は同じ文字列だけ合う(短い、長い、中身が違うものは合わない) | ある | 同上 |
| Kubernetes のバージョン: 1.31 は断る、1.32 と 1.35 は通る、1.36 は断る | ある | `00a-k8s-version.md` |
| Kubernetes のバージョン: `v1.34.1+k3s1` のような形を読める。読めない文字列は断る | ある | `00a-k8s-version.md` |

### service

| ケース | 状態 | テスト |
|---|---|---|
| runner: PaaS の鍵なら PaaS として通る。空、違う、1 文字短い鍵は `ErrUnauthorized` | ある | `runner/src/api_key/service/auth_test.go` |
| migrate: マイグレーション → ID の取得 → 記録 → 確認の順に行う | ある | `migrate/src/service/migrate_test.go` |
| migrate: マイグレーションに失敗したら、クラスタには触れない | ある | 同上 |
| migrate: クラスタが違えば、または ID が取れなければエラー | ある | 同上 |
| migrate: Kubernetes のバージョンが範囲の外なら、クラスタの記録の前に失敗する | ある | `00a-k8s-version.md` |
| reconciler、watcher: クラスタが違えば、または ID が取れなければ、仕事をせずに止まる | ある | `shared/service/loop_test.go`(reconciler と watcher の共通) |
| reconciler、watcher: 仕事を繰り返し、1つが失敗しても次の仕事を続ける | ある | 同上 |

### controller

| ケース | 状態 | テスト |
|---|---|---|
| `/healthz`: DB と Kubernetes につながれば 200。どちらかが駄目なら 503(`database_unavailable` / `cluster_unavailable`) | ある | `runner/src/controller/router_test.go` |
| 認証: 鍵なし、違う鍵、`Bearer` なし、`Basic`、`Bearer` の後が空は 401 | ある | 同上 |
| 認証: 正しい鍵なら通る。`bearer`(小文字)も通る | ある | 同上 |
| 知らないパスは 404(`/api/` の中と外の両方) | ある | 同上 |
| JSON の本文: Content-Type が無い、`text/plain` は 415 | ある | `runner/src/base/web/request_test.go` |
| JSON の本文: 壊れた、空、知らない項目、型の違い、値が2つ、大きすぎるものは 400(項目名が入る) | ある | 同上 |

### repository(本物の PostgreSQL)

| ケース | 状態 | テスト |
|---|---|---|
| マイグレーションを2回適用しても、2回目は何もしない | ある | `migrate/migration/migration_test.go` |
| `cluster` テーブルは1行だけ(`id = 1` 以外は入らない) | ある | 同上 |
| クラスタの記録は、空のときだけ書く。違う ID で記録し直そうとしても最初の記録が残る | ある | `migrate/src/repository/cluster_test.go` |
| 記録が無ければ `ErrClusterNotRecorded`、同じなら通る、違えば `ErrClusterMismatch` | ある | `shared/database/cluster_test.go` |
| 接続の設定(`idle_in_transaction_session_timeout`、keepalive)を足す。指定済みは上書きしない。postgres の URL でなければ断る | ある | `shared/database/database_test.go` |
| リーダーは同じ名前で1つだけ。名前が違えば別々にリーダーになれる | ある | `shared/database/leader_test.go` |
| リーダーの接続が切れたら仕事を止め、もう1つがリーダーになる | ある | 同上 |
| リーダーの仕事が返したエラーを、そのまま返す | ある | 同上 |

### config(追加の案から 2026-12-21 に追加)

| ケース | 状態 |
|---|---|
| migrate、runner、reconciler、watcher: `DATABASE_URL` が無ければ、名前を出して失敗する | ある |
| runner: `PAAS_API_KEY` が無ければ、名前を出して失敗する | ある |
| 必須の環境変数がそろっていれば、その値で読み込める | ある |

### 監視(OTel)

| ケース | 状態 |
|---|---|
| 送り先が無ければ OTLP では送らず、ログは標準出力の JSON だけ | ある |
| API の呼び出しでトレースができ、DB と Kubernetes への問い合わせが中の区間になる | ある |
| ログにトレースの ID が入る | ある |
| 秘密の値が、ログにもトレースの属性にも入らない | ある |
| メトリクスのラベルに Tenant や Workload の ID が入らない | ある |

### E2E

| ケース | 状態 | テスト |
|---|---|---|
| `/healthz` は鍵なしで 200 | ある | `e2e/foundation_test.go` |
| 鍵なし、違う鍵、`Bearer` なしは 401(`unauthorized`) | ある | 同上 |
| 知らないパスは 404(`not_found`) | ある | 同上 |
| migrate が DB に検証用のクラスタの ID を記録している | ある | 同上 |
| API を呼ぶと、Collector にトレースとメトリクスが届き、ログに同じトレースの ID が入る | ある | `e2e/observability_test.go` |

### 追加の案(作った機能なのに、テストが無いもの)

2026-12-21 のレビューで、1つ目だけを書くと決めた。

| ケース | 今の確かめ方 | 書くなら | 決めたこと |
|---|---|---|---|
| 設定: 必須の環境変数(`DATABASE_URL`、`PAAS_API_KEY` など)が無ければ、起動せずに理由を出す | 無い | 各サービスの `config` の単体テスト | 書く |
| Kubernetes への接続: kubeconfig があればそれを、無ければ ServiceAccount を使う | 無い | `shared/kube` の単体テスト | 書かない |
| E2E は、検証用でない kubeconfig を渡されたら始めずに止まる | 手で1回確かめただけ | `e2e` の準備の関数の単体テスト | 書かない |
| runner の API のポートは、ホストの `127.0.0.1` にだけ公開している | 無い | compose のファイルを読んで確かめる(`tools/checks`) | 書かない |
| reconciler を2台動かすと、リーダーは1台だけ(本物のコンテナで) | 手で1回確かめただけ | DB のテスト(上の「リーダーは1つだけ」)で足りるとして書かない、でもよい | 書かない |

## やらないこと

- Tenant など、段階 1 以降のもの。
- クラスタの中で動かすための manifest(段階 10)。

## リスクと注意

- 監視を後から足すので、今のログの書き方(`slog.Info`)を、context を渡す形(`slog.InfoContext`)に直す必要がある。
