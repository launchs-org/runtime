# 設計

## サービス

| サービス | 役割 | 状態 |
|---|---|---|
| runner | コンテナの実行とスケーリングの指示 | Kubernetes への接続認証のみ実装 |
| watcher | 未定 | 未着手 |
| backend | 未定 | 未着手 |

## ディレクトリ

```
CLAUDE.md
compose.yaml / Taskfile.yml / README.md
compose.k3s.yaml      検証用クラスタ
dev-docs/             開発者向けドキュメント
runner/
  Dockerfile
  docs/openapi.yaml   API 仕様
  docs/api.http       REST Client 用リクエスト
  src/
    main.go           エントリーポイント
    config/           環境変数の読み込み
    controller/       HTTP の入出力
    repository/       Kubernetes へのアクセス
```

## 層の依存

`controller` -> `service` -> `repository`(`model` はどの層からも使う)

呼び出し先は interface で受け取る。`/healthz` は業務ロジックが無いので `controller` から `repository` を呼ぶ。

## Kubernetes への接続認証

- kubeconfig があればそれを、無ければ Pod の ServiceAccount を使う。
- 起動時に Deployment の一覧取得で認証と権限を確認し、失敗したら終了する。
