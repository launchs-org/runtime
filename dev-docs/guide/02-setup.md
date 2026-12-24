# 2. 環境を作る

最終更新: 2026-12-25 01:55 JST

[← 全体像](01-overview.md) | [目次](README.md) | [次: ファイルの場所 →](03-repository.md)

- [必要なもの](#必要なもの)
- [最初の準備](#最初の準備)
- [動いたかの確認](#動いたかの確認)
- [エディタ](#エディタ)

## 必要なもの

| 道具 | 版 | 使うところ |
|---|---|---|
| Linux か macOS のシェル | | 下のコマンドは Linux で確かめている |
| Git | 2.42 以上を勧める | このリポジトリは **SHA-256 形式**(コミットの ID が 64 文字)なので、古い版や、対応していない GUI では開けない |
| Go | 1.27.5(`go.mod` と同じ) | ビルドとテスト |
| Docker と Docker Compose | `!override` を使える Compose(2.24.4 以上) | PostgreSQL、検証用の Kubernetes、サービスの起動 |
| [Task](https://taskfile.dev) | v3 | すべてのコマンドの入口(`Taskfile.yml`) |
| Python | 3 | hooks と `task service:new` |
| VS Code の REST Client 拡張 | | 任意。`runner/docs/api.http` を送る |

golangci-lint などの道具は、次の手順で決まった版が `.tools/bin` に入るので、自分で入れなくてよい。

## 最初の準備

```sh
git clone https://github.com/launchs-org/runtime.git
cd runtime
task tools:install   # lint などの道具を .tools/bin に入れる
task hooks:install   # git の hooks(pre-commit など)を有効にする。忘れずに
```

`task hooks:install` をしないと、コミットの前の確認が動かず、CI で初めて失敗に気づくことになる。

## 動いたかの確認

```sh
task test      # 単体テストと DB のテスト(PostgreSQL は自動で起動する)
task k3s:up    # 使い捨ての Kubernetes と、すべてのサービスを起動
curl -i http://127.0.0.1:18080/healthz
task k3s:down  # 片付け
```

`healthz` が `200` を返せば準備は終わり。初回は、イメージの取得とビルドに時間がかかる。`k3s:up` が `br_netfilter` のエラーで止まったら、[困ったとき](11-troubleshooting.md#br_netfilter-を読み込めない)を見る。

> **注意:** 動作確認には `task k3s:up` を使う。`task up` は、手元の kubeconfig が指すクラスタ(**本物かもしれない**)につながる。違いは [環境と設定](09-environments.md)にある。

## エディタ

- 保存のときに gofmt と goimports を当てる。まとめて当てるなら `task fmt`。
- DB を使うテストには `dbtest` の build タグが付いている。VS Code なら、`gopls` の `build.buildFlags` に `-tags=dbtest` を足すと、補完と定義への移動が効く。
- Go のモジュールが 9 つに分かれている(`go.work` は無い)。リポジトリの根ではなく、各モジュールのディレクトリで `go test` を実行する。
