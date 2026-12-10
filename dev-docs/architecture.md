# 設計

## サービス

| サービス | 役割 | 状態 |
|---|---|---|
| runner | コンテナの実行とスケーリングの指示 | 起動、一覧と詳細、スケーリング、削除を実装 |
| watcher | クラスタの監視と DB への反映 | 削除完了の確認、Pod の起動状態の記録を実装 |
| backend | 未定 | 未着手 |

## ディレクトリ

```
CLAUDE.md
compose.yaml / Taskfile.yml / README.md
shared/model/         サービスで共有するモデル
shared/kube/          サービスで共有する Kubernetes への接続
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
    repository/       PostgreSQL へのアクセス
    cluster/          Kubernetes の操作
watcher/
  Dockerfile
  src/
    main.go           エントリーポイント(3 秒ごとに削除の確認と Pod の起動状態の確認を行う)
    repository/       PostgreSQL へのアクセス(deletion.go / pod_status.go)
    cluster/          Kubernetes の参照(informer のキャッシュ。exists.go / observe.go)
    service/          業務ロジック(削除の完了、Pod の起動状態)
```

## 層の依存

`controller` -> `service` -> `repository`(DB)と `cluster`(Kubernetes)。`model` はどの層からも使う。

呼び出し先は interface で受け取る。`/healthz` は業務ロジックが無いので `controller` から `cluster` を呼ぶ。

## Kubernetes への接続認証

- 接続の処理は `shared/kube` にあり、各サービスの `cluster` が埋め込んで使う。
- kubeconfig があればそれを、無ければ Pod の ServiceAccount を使う。
- runner は起動時に Deployment の一覧取得で認証と権限を確認し、失敗したら終了する。

## ID とラベル

- ID は UUID v7。`model.NewDeployment` が発行する。
- Deployment と Pod に次のラベルを付ける。

| ラベル | 値 |
|---|---|
| `launchs.org/deployment-id` | DB の `deployments.id` |
| `app.kubernetes.io/name` | Deployment 名 |
| `app.kubernetes.io/managed-by` | `runner` |

## DB マイグレーション

- テーブル定義は `shared/model` の struct(gorm タグ)に書く。
- `runner/migration` はそれを `AutoMigrate` する別モジュールで、runner の起動前に実行する。

## runner の起動処理(POST /api/v1/deployments)

1. `model.NewDeployment` で Deployment を作る(入力はここで検証される)
2. トランザクションを開始して DB に登録する(名前の重複は一意制約で弾く)
3. Kubernetes に Deployment を作成する
4. 成功したらコミット、失敗したらロールバックする

作成では行ロックは使わない。同じ名前の同時リクエストは、先のトランザクションが終わるまで INSERT で待たされる。

`created` は Kubernetes に作成を指示できたという意味で、Pod の起動完了ではない。

## runner の一覧と詳細(GET /api/v1/deployments、GET /api/v1/deployments/{id})

- runner の namespace の行を DB から返す。クラスタには問い合わせない(Pod の起動状態も watcher が記録したものを返す)。
- 一覧は作成が古い順で、削除中(`deleting`)も含める。`{"items": [...]}` で包んで返す。
- 読むだけなのでロックはかけない。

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

watcher(3 秒ごと):

1. `deleting` の行を取得する
2. 対応する Deployment が無くなっていれば、行を削除する
3. 残っている場合や確認できない場合は、行を残して次の回でやり直す

- watcher は全 namespace が対象で、各行の `namespace` を確認する。
- watcher は runner と同じクラスタを見ること。違うクラスタを見ると削除済みと誤認する。
- テーブル定義、status、ラベル名は `shared/model` を runner と共有する。
- Pod は直接確認しない。Foreground 削除では、Pod が消えるまで Deployment が残る。

## watcher のクラスタの見方(informer)

- 起動時に、ID ラベル(`launchs.org/deployment-id`)の付いた Deployment と Pod を全 namespace から読み込み、以後は変更の通知でキャッシュを更新する。
- 読み込みが終わるまで監視を始めない(空のキャッシュを「全部無い」と誤認しないため)。クラスタに接続できない間は待ち続ける。
- 確認はキャッシュを読む。Deployment がキャッシュに無いときだけ API で確かめ直す。
  キャッシュは通知が届くまで少し遅れるので、「無い」と答えると誤って行を消したり `missing` にしたりしかねないため。

## Pod の起動状態

watcher(3 秒ごと。削除の確認の後に行う):

1. `created` の行を全 namespace から取得する
2. 対応する Deployment と、ID ラベルで絞り込んだ Pod をキャッシュから見る(`cluster` は見たものを返すだけ)
3. `deployment.ObservePods` が状態を決める(判定のルールは `shared/model`)
4. 変わった行だけ、`pod_` で始まるカラムを保存する(runner が変えるレプリカ数や状態は上書きしない。削除中になった行は更新しない)

- watcher の起動後の 1 回目は、変わっていなくても全件を書く(止まっている間に古くなった値と記録日時を最新にする)。
- `checkedAt` は記録した日時。状態が変わらない間は更新されない。

| 状態 | 条件(上から順に判定) |
|---|---|
| `missing` | Deployment が無い、または ID ラベルが違う |
| `failed` | 直らない理由で待機しているコンテナか、置き場所が無い Pod がある(理由を `reason` に入れる) |
| `stopping` | レプリカ数 0 で、Pod が残っている(終了中も含む) |
| `stopped` | レプリカ数 0 で、Pod が無い |
| `running` | 準備できた数がレプリカ数以上 |
| `starting` | それ以外 |

- 作成直後は `unknown`。確認できなかった回は前の状態のまま残す。
- 準備できた数は Deployment の `readyReplicas` を使う。

## テスト

| 対象 | 方法 |
|---|---|
| `shared/model` | 値の検証、状態の判定(`ObservePods`)などの単体テスト |
| runner / watcher の `service` | 保存先とクラスタを偽物にした単体テスト |
| watcher の `cluster` | client-go の偽のクラスタ(`k8s.io/client-go/kubernetes/fake`)を使う。キャッシュと API の中身を別々に用意して、キャッシュの遅れも再現する |
| `repository`、`controller`、runner の `cluster` | 単体テストは無い。検証用クラスタで確かめる(`dev-docs/develop.md`) |
