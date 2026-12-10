# 開発と検証の手順

コマンドはリポジトリ直下で実行する。Docker を起動しておくこと。

## 必要なもの

- Docker
- [Task](https://taskfile.dev)
- Go(テストやホストでの直接実行に使う)
- VS Code の [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) 拡張(任意)

## 1. 単体テスト

```sh
task test
```

何をどう確かめているかは [architecture.md](architecture.md) の「テスト」にある。
`repository` と `controller` には単体テストが無いので、変えたら手順 3 以降で確かめる。

## 2. 検証環境を起動する

```sh
task k3s:up
```

手元の Docker に k3s、PostgreSQL、runner、watcher が立つ。実クラスタには触れない。
runner は `http://127.0.0.1:18080` で待ち受ける。

## 3. API を叩く

[api.http](../runner/docs/api.http) を開いて、上から順に「Send Request」を押す。

| リクエスト | 期待する結果 |
|---|---|
| 接続認証の確認 | 200 |
| コンテナを起動 | 201(`id` が UUID) |
| 同じ名前でもう一度 | 409 |
| 名前が不正 | 400 |
| レプリカ数が上限超え | 400 |
| JSON ではない | 415 |
| レプリカ数を変更 | 200 |
| 停止(0 にする) | 200(Pod が無くなる) |
| `replicas` の指定が無い | 400 |
| 存在しない ID | 404 |
| 一覧と詳細 | 200(`pods.state` が数秒で `running` になる) |
| 存在しないイメージ | 201。数秒後の詳細で `pods.state` が `failed` |
| 削除 | 202(`status` が `deleting`) |
| もう一度削除 | 202。消え終わった後なら 404 |

もう一度起動するときは、ファイル上部の `@deploymentName = web` を別の名前に変える。

curl を使う場合:

```sh
curl -i -X POST http://127.0.0.1:18080/api/v1/deployments \
  -H 'Content-Type: application/json' \
  -d '{"name":"web","image":"nginx:1.27-alpine","replicas":2}'
```

## 4. Kubernetes 側を確認する

```sh
task k3s:kubectl -- get deploy,pods --show-labels
```

- `web` が `2/2` になる(最初はイメージの取得で少し待つ)
- `launchs.org/deployment-id` が、レスポンスの `id` と同じ

ID で絞り込む場合:

```sh
task k3s:kubectl -- get pods -l launchs.org/deployment-id=<ID>
```

curl でレプリカ数を変える場合(`<ID>` は起動時のレスポンスの `id`):

```sh
curl -i -X PATCH http://127.0.0.1:18080/api/v1/deployments/<ID> \
  -H 'Content-Type: application/json' \
  -d '{"replicas":4}'
```

curl で削除する場合:

```sh
curl -i -X DELETE http://127.0.0.1:18080/api/v1/deployments/<ID>
```

削除し終わると watcher のログ(`task k3s:logs`)に「削除が完了しました」と出て、DB の行が消える。

## 4-2. Pod の起動状態を確かめる(任意)

詳細の `pods` を見る(`curl http://127.0.0.1:18080/api/v1/deployments/<ID>`)。数秒で変わる。

| 起こし方 | 期待する `pods` |
|---|---|
| 普通に起動する | `running` |
| 存在しないイメージで起動する | `failed` / `ErrImagePull`。少し待つと `ImagePullBackOff` |
| `hello-world:latest` で起動する(表示してすぐ終了する) | `failed` / `CrashLoopBackOff` |
| ノードを止めてから起動する(下のコマンド) | `failed` / `Unschedulable`。戻すと `running` |
| レプリカ数を 0 にする | `stopping` の後に `stopped`(nginx はすぐ終わるので `stopping` は一瞬) |
| `task k3s:kubectl -- delete deployment <名前>` で手で消す | `missing` / `DeploymentNotFound` |

```sh
task k3s:kubectl -- get nodes                 # ノード名を確認
task k3s:kubectl -- cordon <ノード名>          # 新しい Pod を置けなくする(動いている Pod はそのまま)
task k3s:kubectl -- uncordon <ノード名>        # 戻す
```

watcher は起動時に全件を書き、その後は変わったときだけ書く。`checkedAt` は記録した日時なので、変わらない間は同じ値のまま。

## 5. DB を確認する

```sh
docker compose -f compose.yaml -f compose.k3s.yaml exec postgres \
  psql -U runner -d runner -c 'select id, name, replicas, status, pod_ready, pod_state, pod_reason from deployments'
```

`task db:psql` は普段用の DB に接続するので、検証環境では上のコマンドを使う。

## 6. ロールバックを確認する(任意)

```sh
docker compose -f compose.yaml -f compose.k3s.yaml stop k3s
```

この状態で別の名前を起動すると 500 になる。手順 5 のコマンドで、その行が増えていないことを確認する。

## 7. 片付ける

```sh
task k3s:down
```

クラスタと DB のデータも消える。

## うまく動かないとき

```sh
task k3s:logs
```
