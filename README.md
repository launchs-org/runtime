# launchs runtime

最終更新: 2026-12-25 01:55 JST

Kubernetes を隠して、コンテナを簡単に動かすための実行基盤です。Tenant の中に Workload、Volume、Route を宣言すると、実行基盤がそのとおりに動かし続けます。この上の PaaS は、別のリポジトリ [paas-v3](https://github.com/launchs-org/paas-v3) で作ります。PaaS は、ここの API(`runner/docs/openapi.yaml`)だけを使います。

Tenant、Workload(作成、台数の変更、デプロイ、巻き戻し、再起動、状態の判断)、job、Volume、Route、ログ、履歴が動きます([実装の順番](dev-docs/plan.md))。

- [開発に加わる人へ](#開発に加わる人へ)
- [必要なもの](#必要なもの)
- [検証用クラスタで試す](#検証用クラスタで試す)
- [テスト](#テスト)
- [普段の環境で起動する](#普段の環境で起動する)
- [認証](#認証)
- [環境変数](#環境変数)

## 開発に加わる人へ

**[開発ガイド](dev-docs/guide/README.md)** を上から読めば、環境を作り、コードを直し、PR を出すところまで進めます。

| 知りたいこと | 文書 |
|---|---|
| 何をするものか、用語 | [全体像](dev-docs/guide/01-overview.md) |
| 環境の作り方 | [環境を作る](dev-docs/guide/02-setup.md) |
| どこに何のファイルがあるか | [ファイルの場所](dev-docs/guide/03-repository.md) |
| 層の分け方と処理の流れ | [アーキテクチャ](dev-docs/guide/04-architecture.md) |
| 書き方と名前の付け方 | [コーディング規約と命名規則](dev-docs/guide/05-coding.md) |
| API や DB の列の足し方 | [変更の作り方](dev-docs/guide/06-recipes.md) |
| テストの仕方、検証環境の立ち上げ方 | [テストと検証](dev-docs/guide/07-testing.md) |
| コミット、pre-commit、PR、CI | [ブランチから PR まで](dev-docs/guide/08-workflow.md) |
| 環境の違いと環境変数 | [環境と設定](dev-docs/guide/09-environments.md) |
| 本番への出し方 | [本番に出す](dev-docs/guide/10-production.md) |
| エラーの直し方 | [困ったとき](dev-docs/guide/11-troubleshooting.md) |
| この関数は何をするか | [コードの索引](dev-docs/guide/code/README.md) |

設計の正は [concepts.md](dev-docs/concepts.md)(目指す形)と [architecture.md](dev-docs/architecture.md)(今の形)です。

## サービス

| サービス | 役割 |
|---|---|
| migrate | DB のマイグレーションと、DB とクラスタの組み合わせの記録(最初に1回だけ動く) |
| runner | 実行基盤の API |
| reconciler | DB の内容を Kubernetes に反映する |
| watcher | Kubernetes の状態を DB に書き戻す |
| logger | Fluent Bit から届いたコンテナのログを DB に書く(Kubernetes は使わない) |

## 必要なもの

Docker / Go(テストやホストでの直接実行) / [Task](https://taskfile.dev)

## 検証用クラスタで試す

手元の Docker に使い捨ての k3s を立てます。実クラスタには触れません。

```sh
task k3s:up                        # k3s と PostgreSQL を起動し、k3s の中で実行基盤を動かす(http://127.0.0.1:18080)
task k3s:kubectl -- get pods -A    # クラスタを確認
task k3s:down                      # まるごと削除
```

VS Code の [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) で [runner/docs/api.http](runner/docs/api.http) を開くと、リクエストを送れます。

## テスト

```sh
task tools:install   # 最初に一度: 開発の道具を入れる
task hooks:install   # 最初に一度: git の hooks を有効にする
task check           # lint、テストとカバレッジ、脆弱性、秘密の値
task e2e             # 検証用クラスタを立てて E2E テストを実行する
```

main へは PR を通して取り込みます。品質の仕組みとレビューの決まりは [dev-docs/review.md](dev-docs/review.md)、実装規約は [dev-docs/conventions.md](dev-docs/conventions.md) にあります。

詳しい手順は [テストと検証](dev-docs/guide/07-testing.md) にあります。

## 普段の環境で起動する

```sh
task up            # PostgreSQL と実行基盤を Docker で起動
task down          # 停止
```

**kubeconfig の current-context のクラスタにつながります。** 起動ログの「Kubernetes 接続先」を確認してください。切り替える場合は `.env` に書きます。`SECRET_ENCRYPTION_KEY`、`EGRESS_BLOCKED_CIDRS`、`INGRESS_NAMESPACE`、`LAUNCHS_API_URL`、`LAUNCHS_API_CIDRS`、`LOGGER_INGEST_KEY` は必須です([書き方](dev-docs/guide/09-environments.md#普段の環境を使う))。

## 認証

`/api/` の下は `Authorization: Bearer <PaaS の鍵>` が要ります。鍵は環境変数 `PAAS_API_KEY`(32 文字以上)で設定します。`compose.yaml` の既定値はローカル開発用なので、他の環境では必ず変えてください。

## 環境変数

リポジトリの根の `.env` に書くものです。既定値のある設定(値の上限、間隔、保存期間など)は、変えたいときだけサービスごとの `.env`(`runner/.env` など)に書きます。一覧は [環境と設定](dev-docs/guide/09-environments.md#環境変数) にあります。

| 名前 | デフォルト | 内容 |
|---|---|---|
| `PAAS_API_KEY` | ローカル開発用の値 | PaaS の鍵(runner) |
| `SECRET_ENCRYPTION_KEY` | なし(必須) | 秘密の値を暗号化する鍵(runner)と復号する鍵(reconciler)。同じ値にする。base64 で 32 バイト(`openssl rand -base64 32`)。`.env` に書く |
| `LAUNCHS_API_URL` / `LAUNCHS_API_CIDRS` | なし(必須) | Workload から見た実行基盤の API の URL と、そのアドレスの範囲(reconciler) |
| `EGRESS_BLOCKED_CIDRS` | なし(必須) | 利用者のコンテナから塞ぐ範囲(reconciler)。カンマ区切りの CIDR |
| `INGRESS_NAMESPACE` | なし(必須) | Ingress コントローラーの namespace(reconciler) |
| `DATABASE_URL` | compose の PostgreSQL | 接続文字列 |
| `KUBECONFIG_PATH` | `~/.kube/config` | `task up` でコンテナに渡す kubeconfig |
| `KUBE_CONTEXT` | current-context | 使用するコンテキスト(全サービスで同じにする) |
| `LOGGER_INGEST_KEY` | なし(必須) | logger がログを受け取るときの鍵(32 文字以上)。Fluent Bit が `Authorization: Bearer` で送る。`.env` に書く(検証用の環境は `task k3s:up` が作る) |
| `LOGGER_PORT` | `8081` | ホストの `127.0.0.1` に出す logger のポート |

API の仕様(新しい設計の全体)は [openapi.yaml](runner/docs/openapi.yaml) にあります。
