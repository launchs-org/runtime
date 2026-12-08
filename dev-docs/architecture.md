# 設計

## サービス

| サービス | 役割 | 状態 |
|---|---|---|
| runner | コンテナの実行とスケーリングの指示 | 起動、スケーリング、削除を実装 |
| watcher | クラスタの監視と DB への反映 | 未着手 |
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
  migration/          DB マイグレーション(GORM)
  src/
    main.go           エントリーポイント
    config/           環境変数の読み込み
    controller/       HTTP の入出力
    service/          業務ロジック
    model/            データ構造とエラー
    repository/       PostgreSQL へのアクセス
    cluster/          Kubernetes の操作
```

## 層の依存

`controller` -> `service` -> `repository`(DB)と `cluster`(Kubernetes)。`model` はどの層からも使う。

呼び出し先は interface で受け取る。`/healthz` は業務ロジックが無いので `controller` から `cluster` を呼ぶ。

## Kubernetes への接続認証

- kubeconfig があればそれを、無ければ Pod の ServiceAccount を使う。
- 起動時に Deployment の一覧取得で認証と権限を確認し、失敗したら終了する。

## ID とラベル

- ID は UUID v7。`model.NewDeployment` が発行する。
- Deployment と Pod に次のラベルを付ける。

| ラベル | 値 |
|---|---|
| `launchs.org/deployment-id` | DB の `deployments.id` |
| `app.kubernetes.io/name` | Deployment 名 |
| `app.kubernetes.io/managed-by` | `runner` |

## DB マイグレーション

- テーブル定義は `src/model` の struct(gorm タグ)に書く。
- `runner/migration` はそれを `AutoMigrate` する別モジュールで、runner の起動前に実行する。

## runner の起動処理(POST /api/v1/deployments)

1. `model.NewDeployment` で Deployment を作る(入力はここで検証される)
2. トランザクションを開始して DB に登録する(名前の重複は一意制約で弾く)
3. Kubernetes に Deployment を作成する
4. 成功したらコミット、失敗したらロールバックする

作成では行ロックは使わない。同じ名前の同時リクエストは、先のトランザクションが終わるまで INSERT で待たされる。

`created` は Kubernetes に作成を指示できたという意味で、Pod の起動完了ではない。

## runner のスケーリング処理(PATCH /api/v1/deployments/{id})

1. トランザクションを開始して、対象の行をロックする(`SELECT ... FOR UPDATE`)
2. `deployment.Scale` で値を検証して変更し、保存する(0 で停止。未指定は 400)
3. DB の内容から manifest を作り直して、クラスタの Deployment を置き換える(ID ラベルが違うものは置き換えない)
4. 成功したらコミット、失敗したらロールバックする

## 削除の流れ

runner(DELETE /api/v1/deployments/{id}):

1. トランザクションを開始して、対象の行をロックする
2. 状態を `deleting` にする
3. クラスタに削除を指示する(Foreground。既に無い場合や ID ラベルが違う場合は何もしない)
4. 成功したらコミット、失敗したらロールバックする

`deleting` の行はまだ消えない。watcher で次を作る予定。

- 対応する Deployment と Pod が無くなっていることを確認して、行を削除する
- runner と同じクラスタ・namespace を見る(違う場所を見ると削除済みと誤認する)
