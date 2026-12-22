# 開発と検証の手順

コマンドはリポジトリ直下で実行する。Docker を起動しておくこと。

## 必要なもの

- Docker
- [Task](https://taskfile.dev)
- Go(テストやホストでの直接実行に使う)
- VS Code の [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) 拡張(任意)

## 0. 最初に一度だけ

```sh
task tools:install   # 開発の道具(golangci-lint、govulncheck、gitleaks、tools/checks)を .tools/bin に入れる
task hooks:install   # git の hooks(コミットの前の task check:commit など)を有効にする
```

Claude Code の hooks(`.claude/settings.json`)は、リポジトリを開けば効く。決まりと流れは `dev-docs/review.md` にある。

## 1. テスト

```sh
task check   # lint、テストとカバレッジ、脆弱性、秘密の値(PR の前に通す)
task test    # テストとカバレッジだけ
task lint    # lint だけ
task fmt     # 整形
```

すべてのモジュールで `go vet` と `go test` を行う。DB を使うテストのために、compose の PostgreSQL を起動し、`TEST_DATABASE_URL` を渡す。テストごとに使い捨てのデータベースを作って消すので、普段のデータには触れない(`dev-docs/testing.md`)。

## 2. E2E テスト

```sh
task e2e        # 検証用の環境を立ててから E2E テストを実行する
task e2e:run    # 立ててある検証用の環境に対して、E2E テストだけを実行する
```

手元の Docker に k3s、PostgreSQL、migrate、runner、reconciler、watcher が立つ。実クラスタには触れない。
E2E テストは、つなぐ先が検証用の k3s(`.k3s/kubeconfig.host`、ノードが k3s の1つだけ)であることを確かめてから始める。

## 3. 検証用の環境を手で触る

```sh
task k3s:up
```

runner は `http://127.0.0.1:18080` で待ち受ける。PaaS の鍵は `compose.k3s.yaml` にある検証用の値。

検証用の環境は2つまで同時に立てられる(作業ツリーを2つ使うとき、順番を待たないため)。環境変数 `K3S_SLOT`(0 か 1。既定 0)で選び、
`task k3s:up`、`task e2e`、`task k3s:down` のどれにも同じ値を付ける(例: `K3S_SLOT=1 task e2e`)。
スロット 1 は、compose のプロジェクトが `launchs-k3s-1`、Kubernetes の API が 16444、PostgreSQL が 15434、runner が 18082、logger が 18083、Docker のネットワークが `172.30.0.0/16` になる(値は `Taskfile.yml` の1か所で決める)。`task k3s:down` は、自分のスロットだけを消す。
[api.http](../runner/docs/api.http) を開いて、上から順に「Send Request」を押す。

| リクエスト | 期待する結果 |
|---|---|
| 動いているかを確かめる | 200 |
| 鍵なしで API を呼ぶ | 401(`unauthorized`) |
| 違う鍵で API を呼ぶ | 401(`unauthorized`) |
| 正しい鍵で、まだ無い API を呼ぶ | 404(`not_found`) |

curl を使う場合:

```sh
curl -i http://127.0.0.1:18080/api/v1/tenants \
  -H 'Authorization: Bearer e2e-paas-api-key-00000000000000000000'
```

## 4. ログを見る

```sh
task k3s:logs
```

- migrate が「DB とクラスタの組み合わせを確かめました」を出して終わる。
- reconciler と watcher が「リーダーになりました」を出す。

reconciler を2台にしても、リーダーは1台だけになる。

```sh
HOST_UID=$(id -u) docker compose -f compose.yaml -f compose.k3s.yaml up -d --no-recreate --scale reconciler=2 reconciler
```

## 5. DB を確認する

```sh
HOST_UID=$(id -u) docker compose -f compose.yaml -f compose.k3s.yaml exec postgres \
  psql -U runner -d runner -c 'select * from cluster'
```

`task db:psql` は普段用の DB に接続するので、検証環境では上のコマンドを使う。

## 6. 片付ける

```sh
task k3s:down
```

クラスタと DB のデータも消える。

## 普段の環境(task up)

```sh
task up
```

**kubeconfig の current-context のクラスタにつながる。** 起動ログの「Kubernetes 接続先」を確認すること。動作確認は検証用の環境(`task k3s:up`)を使う。
