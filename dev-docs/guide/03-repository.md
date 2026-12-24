# 3. ファイルの場所

最終更新: 2026-12-24 21:47 JST

[← 環境を作る](02-setup.md) | [目次](README.md) | [次: アーキテクチャ →](04-architecture.md)

- [全体](#全体)
- [サービスの中](#サービスの中)
- [shared の中](#shared-の中)
- [これを直したいときはここ](#これを直したいときはここ)
- [関数の一覧](#関数の一覧)

## 全体

```
.
├── README.md / CLAUDE.md     最初に読む説明 / Claude Code への指示
├── Taskfile.yml              すべてのコマンド(task だけで一覧が出る)
├── compose.yaml              普段の環境
├── compose.k3s.yaml          検証環境の k3s と PostgreSQL(compose.yaml に重ねる)
├── deploy/                   クラスタの中で動かす manifest(base/ が共通、k3s/ が検証環境)
├── services.txt              サービスの一覧。足し忘れの確認の元
├── .golangci.yml             lint の設定
│
├── migrate/                  最初に 1 回だけ動くサービス
│   └── migration/            DB のマイグレーション(番号付きの SQL)。全サービスの分
├── runner/                   API サーバー
│   └── docs/                 openapi.yaml(API の仕様)、api.http(手で試すリクエスト)
├── reconciler/               DB → Kubernetes
├── watcher/                  Kubernetes → DB
├── logger/                   ログを受け取って DB に書く
├── fluent-bit/               各ノードでログを集める Fluent Bit の設定と manifest
├── shared/                   2 つ以上のサービスで使うもの
│
├── e2e/                      E2E テスト(検証環境に対して動く)
├── otel/                     検証環境の監視の受け口の設定
├── tools/checks/             lint で確かめられない決まりの確認と、コードの索引の作成
├── tools/service_new.py      新しいサービスの骨組みを作る
│
├── dev-docs/                 開発者向けの文書
│   ├── guide/                このガイド
│   ├── specs/                段階ごとの仕様書
│   └── *.md                  設計、規約、テスト方針、決めたことの記録
│
├── .githooks/                git の hooks(pre-commit など)
├── .github/                  CI と PR のひな形
└── .claude/                  Claude Code の hooks、レビュー用の agent、スキル
```

Git に入らないもの: `.env`(手元の設定と鍵)、`.k3s/`(検証用クラスタの kubeconfig)、`.tools/`(開発の道具)。

## サービスの中

どのサービスも同じ形をしている。

```
runner/
├── Dockerfile
├── docs/
└── src/
    ├── main.go          起動と停止だけ
    ├── wire.go          部品を作ってつなぐ(DI)。依存の全体はここを見れば分かる
    ├── healthcheck.go   コンテナのヘルスチェック(migrate には無い)
    ├── config/          環境変数を読む。os.Getenv はここだけ
    ├── model/           1 つのオブジェクトの中で決まる規則と判断
    ├── controller/      HTTP の受け口(runner と logger)
    ├── service/         手順の組み立て
    ├── repository/      DB だけを扱う
    ├── cluster/         Kubernetes だけを扱う(logger には無い)
    └── registry/        コンテナレジストリへの問い合わせ(runner だけ)
```

ファイルは操作ごとに分かれている。たとえばデプロイは `runner/src/workload/controller/deploy.go`、`runner/src/workload/service/deploy.go`、`runner/src/workload/model/deploy.go` のように、層をまたいで同じ名前が付く。

## shared の中

| ディレクトリ | 中身 |
|---|---|
| `shared/model` | 全員が同じ意味で使う値(ID、状態と理由の名前、Kubernetes のラベル) |
| `shared/database` | PostgreSQL への接続、リーダーの選出、クラスタの組み合わせの確認 |
| `shared/kube` | Kubernetes への接続 |
| `shared/secret` | 秘密の値の型(ログに出ない)と暗号化 |
| `shared/service` | reconciler と watcher の、仕事の繰り返し(`Loop` と `Step`) |
| `shared/httpauth`、`shared/httpobserve`、`shared/health` | HTTP の鍵の確認、呼び出しの計測、ヘルスチェック |
| `shared/telemetry` | トレース、メトリクス、ログの初期化 |

## これを直したいときはここ

| 直したいこと | 見る場所 |
|---|---|
| API の URL | 機能ごとの controller の `Routes()`(`runner/src/workload/controller/workload.go` など) |
| API の入力の形(JSON) | `runner/src/workload/controller/spec_body.go`、`runner/src/workload/controller/workload_body.go` |
| 入力の検証(範囲、長さ、形) | `runner/src/workload/model/` の、その値のファイル(`runner/src/workload/model/port.go` など) |
| API のエラーの `code` | `runner/src/base/web/error.go` |
| API の認証 | `runner/src/controller/auth.go`、`runner/src/api_key/model/key.go` |
| 「同じ中身か」の比較 | `runner/src/workload/model/spec_compare.go` |
| Pod の作り方 | `reconciler/src/workload/cluster/workload_manifest.go` |
| 反映の順番 | `reconciler/src/workload/cluster/workload.go`、`reconciler/src/workload/cluster/workload_create.go`、`reconciler/src/workload/cluster/workload_replace.go` |
| Tenant の通信の制限 | `reconciler/src/tenant/cluster/tenant_manifest.go`、`reconciler/src/base/rule/network.go` |
| `running` や `degraded` の判断 | `watcher/src/workload/model/judge.go` |
| 失敗の理由 | `watcher/src/workload/model/reasons.go`(判断)、`watcher/src/workload/cluster/workload_pod.go`(Pod からの読み取り) |
| ログの集め方 | `fluent-bit/fluent-bit.yaml` |
| ログの受け取りと片付け | `logger/src/controller/ingest.go`、`logger/src/service/maintenance.go` |
| テーブル | `migrate/migration/` に SQL を足す |
| 環境変数 | 各サービスの `src/config/config.go` |
| lint の規則 | `.golangci.yml`、`tools/checks/`(変える前に相談する) |
| pre-commit | `.githooks/pre-commit`、`Taskfile.yml` の `check:commit` |

## 関数の一覧

すべてのファイルの、すべての型と関数の説明が [コードの索引](code/README.md)にある: [migrate](code/migrate.md) / [runner](code/runner.md) / [reconciler](code/reconciler.md) / [watcher](code/watcher.md) / [logger](code/logger.md) / [shared](code/shared.md) / [tools](code/tools.md)
