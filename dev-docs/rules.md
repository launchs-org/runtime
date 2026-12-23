# 決まり事

最終更新: 2026-12-23 14:22 JST

## コード

- 1文字の変数名は禁止。レシーバー、ハンドラーの引数、テストの引数も同じ。
  - 例: `writer` `request` `deployment` `repo` `svc` `ctrl` `test`
- コメントは日本語で細かく書く。何をするかに加えて、なぜそうするかも書く。
- 言語は Go、DB は PostgreSQL、実行環境は Docker。
- 層は controller / service / model / repository に分ける。
- オブジェクト指向で書く。1つのオブジェクトの中で決まる規則と処理(値の検証、状態の変更、状態の判断)は `model` のコンストラクタとメソッドに持たせ、`service` は手順の組み立てと、他のデータを見ないと決まらない判定に集中する。
- 依存は `NewXxx()` の引数で受け取り(手で組み立てる DI)、組み立ては各サービスの `wire.go` に置く。グローバルな状態と `init()` は使わず、テストの偽物は手書きの fake にする。
- コメントはすべての型、関数、パッケージに付ける(生成コードと `_test.go` は除く)。
- 2つ以上のサービスで使うものは `shared/` に置き、サービスごとに写さない(Kubernetes への接続は `shared/kube`、DB は `shared/database`、リーダーの繰り返しは `shared/service`、全員が同じ意味で使う値のモデルは `shared/model`)。サービスどうしの import は禁止。
- サービス固有のモデルは、そのサービスの `model` に置く(runner は検証、reconciler は manifest、watcher は状態の判断)。`shared/model` を膨らませない。
- ファイルは操作ごとに分ける(`create.go` / `scale.go` / `delete.go` など)。
- `repository` は DB だけを扱う。Kubernetes の操作は `cluster` に置く。
- DB の操作は GORM を使う。

## ディレクトリ

- `compose.yaml` と `Taskfile.yml` はルートに置く。
- 各サービスの中は `Dockerfile`、`docs/`、`src/` にする。DB のマイグレーション(番号付きの SQL)は、どのサービスも同じ DB を使うので `migrate/migration/` にまとめる。
- `src/` の中に `internal/` は作らない。
- エントリーポイントは `src/main.go`。
- API を追加・変更したら `docs/openapi.yaml` と `docs/api.http` も直す。

## Git

- ブランチ名は `サービス名/機能名` にする(例: `runner/run-container`)。サービス全体ではなく、機能の単位で切る。サービスに属さない開発の仕組みは `dev/機能名` にする。
- main には直接コミット、マージ、push しない。ブランチを push して PR を作る。レビューと CI が通った PR は、Claude がマージしてよい(`dev-docs/review.md` の「レビューの通し方」)。
- 確認(git の hooks、CI)を飛ばさない(`--no-verify` を使わない)。流れとチェック項目は `dev-docs/review.md` にある。

## 品質

- 段階を作る前に、仕様書(`dev-docs/specs/`)を書いて利用者の承認を受ける。
- コードは実装規約(`dev-docs/conventions.md`)に従う。機械で確かめられるものは lint と hooks が止める。
- コミットの前に `task check:commit`(git の pre-commit)、PR の前に `task check` と `task e2e` を通し、コードの PR はレビュー(`dev-docs/review.md`)を通す。

## 起動

- Taskfile で簡単に起動できるようにする。
- サービスを追加したら `task service:new -- 名前` で作り、`services.txt`、`compose.yaml`、`compose.k3s.yaml`、`Taskfile.yml`、`architecture.md` に足す(足し忘れは `tools/checks` が止める)。

## 安全

- kubeconfig の current-context は実クラスタの場合がある。動作確認でリソースを作る前に接続先を確認し、使い捨てのクラスタ(`task k3s:up`)を使う。本番に近い形の確認には、検証用の Talos(`--context admin@home-cluster` を毎回名指しする)も使ってよい。
- API に認証が無い間は、ホストの `127.0.0.1` にだけ公開する。
