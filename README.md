# launchs

Kubernetes 上でコンテナを簡単に実行するシステムです。今あるのは `runner` の土台(Kubernetes への接続認証)です。

## 必要なもの

Docker / Go(ホストで直接実行・テストする場合) / [Task](https://taskfile.dev) / 接続できる Kubernetes クラスタ

## 起動

```sh
task up            # runner を Docker で起動
task runner:run    # runner だけホストで直接実行(task up と同時には使えません)
task down          # 停止
```

**runner は kubeconfig の current-context のクラスタに接続します。** 起動ログの「Kubernetes 接続先」を確認してください。
切り替える場合は `.env` に書きます。

`task up` の場合、kubeconfig の接続先が `127.0.0.1` だとコンテナから届きません(`task runner:run` を使ってください)。

## 検証用クラスタで試す

手元の Docker に使い捨ての k3s を立てます。実クラスタには触れません。

```sh
task k3s:up                        # k3s / runner を起動(http://127.0.0.1:18080)
task k3s:kubectl -- get pods       # クラスタの Pod を確認
task k3s:down                      # まるごと削除
```

VS Code の [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) で [runner/docs/api.http](runner/docs/api.http) を開くと、リクエストを送れます。

## 認証

runner は起動時に Kubernetes への認証と権限を確認し、失敗すると終了します。起動後は `GET /healthz` で確認できます。
API の仕様は [openapi.yaml](runner/docs/openapi.yaml) にあります。

## 環境変数

| 名前 | デフォルト | 内容 |
|---|---|---|
| `ADDR` | `127.0.0.1:8080` | 待ち受けアドレス(`task runner:run` のみ) |
| `KUBECONFIG_PATH` | `~/.kube/config` | `task up` でコンテナに渡す kubeconfig |
| `KUBECONFIG` | `~/.kube/config` | `task runner:run` で使う kubeconfig |
| `KUBE_CONTEXT` | current-context | 使用するコンテキスト |
| `K8S_NAMESPACE` | `default` | 操作対象の namespace(事前に作成が必要) |

## 構成

```
compose.yaml / Taskfile.yml
compose.k3s.yaml      検証用クラスタ
dev-docs/             決まり事・設計・メモ
runner/
  Dockerfile
  docs/openapi.yaml   API 仕様
  docs/api.http       REST Client 用リクエスト
  src/
    main.go           エントリーポイント
    config/           設定
    controller/       HTTP の入出力
    repository/       Kubernetes へのアクセス
```

## 注意

API に認証はありません。外部に公開する前に追加してください。
