# launchs

Kubernetes 上でコンテナを簡単に実行するシステム。

作業を始める前に、次のドキュメントに従うこと。

@dev-docs/rules.md
@dev-docs/architecture.md
@dev-docs/concepts.md
@dev-docs/database.md
@dev-docs/rbac.md
@dev-docs/memory.md
@dev-docs/conventions.md
@dev-docs/review.md

初めて加わる人向けのガイドは `dev-docs/guide/README.md`(動作確認の手順は `dev-docs/guide/07-testing.md`、関数の一覧は `dev-docs/guide/code/README.md`)、新しい設計の実装の順番と各段階で確かめることは `dev-docs/plan.md` にある。テストの方針とテストケースは `dev-docs/testing.md`、運用の手順は `dev-docs/operations.md`、段階ごとの仕様書は `dev-docs/specs/`(ひな形は `template.md`)にある。段階の終わりのレビューはスキル `phase-review` で行う。

## よく使うコマンド

```sh
task up            # PostgreSQL と実行基盤を Docker で起動
task down          # 停止
task runner:run    # runner をホストで直接実行
task check         # lint、テストとカバレッジ、脆弱性、秘密の値(PR の前に通す)
task lint          # golangci-lint と tools/checks(1文字の名前、ディレクトリの形)
task test          # すべての go vet と go test(DB を使うテストも含む)とカバレッジの下限
task fmt           # 整形
task e2e           # 検証用クラスタを立てて E2E テスト
task migrate:run   # DB マイグレーション(ホストで実行)
task docs:code     # 関数の一覧(dev-docs/guide/code)を作り直す
task service:new -- 名前  # 新しいサービスの骨組みと登録
task k3s:up        # 検証用クラスタで起動(動作確認はこれを使う)
task k3s:down      # 検証用クラスタを削除
```
