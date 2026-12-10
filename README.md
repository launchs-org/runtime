# launchs

Kubernetes 上でコンテナを簡単に実行するシステムです。コンテナを操作する API サーバー `runner` と、クラスタを監視して DB に反映する `watcher`(Pod の起動状態の記録と、削除の完了の確認)があります。

## 必要なもの

Docker / Go(ホストで直接実行・テストする場合) / [Task](https://taskfile.dev) / 接続できる Kubernetes クラスタ

## 起動

```sh
task up            # PostgreSQL と runner と watcher を Docker で起動
task runner:run    # runner だけホストで直接実行(task up と同時には使えません)
task down          # 停止
```

**kubeconfig の current-context のクラスタにコンテナが作られます。** 起動ログの「Kubernetes 接続先」を確認してください。
切り替える場合は `.env` に書きます。

`task up` の場合、kubeconfig の接続先が `127.0.0.1` だとコンテナから届きません(`task runner:run` を使ってください)。

## 検証用クラスタで試す

手元の Docker に使い捨ての k3s を立てます。実クラスタには触れません。

```sh
task k3s:up                        # k3s / PostgreSQL / runner / watcher を起動(http://127.0.0.1:18080)
task k3s:kubectl -- get pods       # 起動した Pod を確認
task k3s:down                      # まるごと削除
```

VS Code の [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) で [runner/docs/api.http](runner/docs/api.http) を開くと、リクエストを送れます。

開発と検証の詳しい手順は [dev-docs/develop.md](dev-docs/develop.md) にあります。

## 認証

runner は起動時に Kubernetes への認証と権限を確認し、失敗すると終了します。起動後は `GET /healthz` で確認できます。

## 使い方

```sh
curl -X POST http://localhost:8080/api/v1/deployments \
  -H 'Content-Type: application/json' \
  -d '{"name":"web","image":"nginx:1.27-alpine","replicas":2}'
```

レプリカ数の変更(`<ID>` は起動時のレスポンスの `id`):

```sh
curl -X PATCH http://localhost:8080/api/v1/deployments/<ID> \
  -H 'Content-Type: application/json' \
  -d '{"replicas":4}'
```

`0` にすると停止します。

一覧と詳細:

```sh
curl http://localhost:8080/api/v1/deployments
curl http://localhost:8080/api/v1/deployments/<ID>
```

レスポンスの `pods` に Pod の起動状態が入ります。`watcher` が記録するので、数秒遅れることがあります。

| `pods.state` | 意味 |
|---|---|
| `unknown` | まだ確認していない(作成直後) |
| `starting` | 起動中 |
| `running` | 指定した数の Pod が準備できた |
| `stopping` / `stopped` | 0 にして、Pod が残っている / 無くなった |
| `failed` | 起動に失敗している(理由は `pods.reason`。例: `ImagePullBackOff`、`CrashLoopBackOff`、`Unschedulable`) |
| `missing` | クラスタに Deployment が無い |

削除:

```sh
curl -X DELETE http://localhost:8080/api/v1/deployments/<ID>
```

状態が `deleting` になり、クラスタから消え終わると `watcher` が DB の行を消します。

API の仕様は [openapi.yaml](runner/docs/openapi.yaml) にあります。

## 環境変数

| 名前 | デフォルト | 内容 |
|---|---|---|
| `ADDR` | `127.0.0.1:8080` | 待ち受けアドレス(`task runner:run` のみ) |
| `DATABASE_URL` | compose の PostgreSQL | 接続文字列 |
| `KUBECONFIG_PATH` | `~/.kube/config` | `task up` でコンテナに渡す kubeconfig |
| `KUBECONFIG` | `~/.kube/config` | `task runner:run` で使う kubeconfig |
| `KUBE_CONTEXT` | current-context | 使用するコンテキスト |
| `K8S_NAMESPACE` | `default` | runner がコンテナを起動する namespace(事前に作成が必要)。watcher は全 namespace を見る |
| `MAX_REPLICAS` | `100` | レプリカ数の上限 |

## 構成

```
compose.yaml / Taskfile.yml
shared/model/         サービスで共有するモデル
shared/kube/          サービスで共有する Kubernetes への接続
compose.k3s.yaml      検証用クラスタ
dev-docs/             決まり事・設計・メモ・開発手順
runner/
  Dockerfile
  docs/openapi.yaml   API 仕様
  docs/api.http       REST Client 用リクエスト
  migration/          DB マイグレーション(GORM)
  src/
    main.go           エントリーポイント
    config/           設定
    controller/       HTTP の入出力
    service/          業務ロジック
    repository/       PostgreSQL へのアクセス
    cluster/          Kubernetes の操作
watcher/
  Dockerfile
  src/                Pod の起動状態の記録と、削除の完了の確認
```

## 注意

API に認証はありません。外部に公開する前に追加してください。

watcher は全 namespace の Deployment と Pod を読みます(informer で変更を受け取る)。クラスタ内で動かす場合は、Deployment と Pod の get / list / watch を ClusterRole で許可してください。
