# 決まり事

## コード

- 1文字の変数名は禁止。レシーバー、ハンドラーの引数、テストの引数も同じ。
  - 例: `writer` `request` `deployment` `repo` `svc` `ctrl` `test`
- コメントは日本語で細かく書く。何をするかに加えて、なぜそうするかも書く。
- 言語は Go、DB は PostgreSQL、実行環境は Docker。
- 層は controller / service / model / repository に分ける。
- オブジェクト指向で書く。値の検証などのルールは `model` のコンストラクタとメソッドに持たせ、`service` は手順の組み立てに集中する。
- 複数のサービスで使うモデルは `shared/model`、Kubernetes への接続は `shared/kube` に置き、サービスごとに写さない。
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
- main には直接コミット、マージ、push しない。ブランチを push して PR を作り、CI が通ったら利用者がマージする(Claude はマージしない)。
- 確認(git の hooks、CI)を飛ばさない(`--no-verify` を使わない)。流れとチェック項目は `dev-docs/review.md` にある。

## 品質

- 段階を作る前に、仕様書(`dev-docs/specs/`)を書いて利用者の承認を受ける。
- コードは実装規約(`dev-docs/conventions.md`)に従う。機械で確かめられるものは lint と hooks が止める。
- コミットの前に `task check:commit`(git の pre-commit)、PR の前に `task check` と `task e2e` と段階の終わりのレビューを通す。

## 起動

- Taskfile で簡単に起動できるようにする。
- サービスを追加したら `compose.yaml` と `Taskfile.yml` にも追加する。

## 安全

- kubeconfig の current-context は実クラスタの場合がある。動作確認でリソースを作る前に接続先を確認し、使い捨てのクラスタ(`task k3s:up`)を使う。
- API に認証が無い間は、ホストの `127.0.0.1` にだけ公開する。
