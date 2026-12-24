# 6. 変更の作り方

最終更新: 2026-12-24 21:47 JST

[← コーディング規約](05-coding.md) | [目次](README.md) | [次: テストと検証 →](07-testing.md)

よくある変更で触るファイルと順番。どれも、最後は [ブランチから PR まで](08-workflow.md) の流れで出す。

- [API を足す](#api-を足す)
- [API の項目を足す](#api-の項目を足す)
- [DB の列やテーブルを足す](#db-の列やテーブルを足す)
- [Kubernetes に作るものを変える](#kubernetes-に作るものを変える)
- [状態や理由を足す](#状態や理由を足す)
- [環境変数を足す](#環境変数を足す)
- [定期の仕事を足す](#定期の仕事を足す)
- [サービスを足す](#サービスを足す)
- [依存や Go の版を上げる](#依存や-go-の版を上げる)

## API を足す

新しい機能は、機能ごとのパッケージに作る(見本は `runner/src/volume/`)。例は Workload に足すとき。

1. `runner/src/workload/model/`: 規則と、起きうる `Err...`
2. `runner/src/workload/service/`: 手順。使う保存先を interface で宣言する
3. `runner/src/workload/repository/`: DB の読み書き
4. `runner/src/workload/controller/`: ハンドラーと、`Routes()` への登録(Workload の鍵に開くなら、権限の `Action` も)。新しいエラーは `runner/src/base/web/error.go`
5. `runner/src/wire.go`: 新しい部品か機能があればつなぐ
6. `runner/docs/openapi.yaml` と `runner/docs/api.http`
7. テスト: 各層と、`e2e/`

controller だけを足して「効いていないのに成功を返す」API を作らない。反映と判断ができてから受け付ける。

## API の項目を足す

Spec の項目なら、次を全部通る。1 つでも抜けると、保存されない、反映されない、同じ中身と誤判定する、のどれかになる。

| 場所 | すること |
|---|---|
| `runner/src/workload/controller/workload_body.go` | JSON で受け取る(`specRequest` と `input()`) |
| `runner/src/workload/controller/spec_body.go` | 応答で返す |
| `runner/src/workload/model/input.go`、`runner/src/workload/model/spec.go` | 検証する |
| `runner/src/workload/model/spec_compare.go` | 「同じ中身か」の比較に足す |
| `runner/src/workload/model/spec_record.go`、`runner/src/workload/repository/spec_row.go` | 保存と復元 |
| `migrate/migration/` | 列を足す |
| `reconciler/src/workload/repository/workload.go` | DB から読む |
| `reconciler/src/workload/model/workload.go` | 読んだ行を写す(`SpecRecord` と `Restore`) |
| `reconciler/src/workload/cluster/workload_manifest.go` | manifest に入れる |

## DB の列やテーブルを足す

1. [database.md](../database.md) の表に足し、**どのサービスが書くか**を決める。`tools/checks` はこの表を読んで、違うサービスが書いていないかを確かめる。
2. `migrate/migration/` に、次の番号の SQL を作る。

   ```sql
   -- +goose Up
   ALTER TABLE workloads ADD COLUMN example integer;
   -- +goose Down
   ALTER TABLE workloads DROP COLUMN example;
   ```

3. 書くサービスの、行の構造体に足す。読むだけのサービスは、`TableName()` を持たない構造体で読む。

守ること:

- **main に入った SQL は書き換えない。** 直すときは新しい番号を足す。
- 番号は main に入る順にする。小さい番号を後から足すと、適用済みの DB で migrate が失敗し、全サービスが起動しない。並行して作っている PR と番号がぶつかったら、後から入る方がずらす。

## Kubernetes に作るものを変える

1. 機能の `cluster`(Workload なら `reconciler/src/workload/cluster/`)の manifest を組み立てる所を直す。
2. 同じ所の `testdata/` の正解の YAML を直す。テストが、組み立てた結果と比べる。
3. 手で変えられたのを戻したい項目は、`reconciler/src/workload/cluster/workload_drift.go` でも比べる。
4. 使う Kubernetes の種類や操作が増えるなら、[rbac.md](../rbac.md) も直す。

manifest が変わると、**すでに動いている Workload がローリング更新(再起動)になる**ことがある。PR に書く。selector は後から変えられない。

## 状態や理由を足す

1. `shared/model/workload.go`: 名前(と、理由なら並び順)
2. `watcher/src/workload/cluster/workload_pod.go`: Kubernetes の言葉から変える
3. `watcher/src/workload/model/reasons.go`: 決まった日本語の文。Kubernetes の文をそのまま出さない
4. `watcher/src/workload/model/judge.go`: 判断が変わるなら
5. `runner/docs/openapi.yaml`

## 環境変数を足す

1. そのサービスの `src/config/config.go`。既定値はここだけに書く。秘密の値には既定値を持たせず、無ければ起動を止める
2. 既定値の無い(必須の)ものだけ `compose.yaml`(検証環境で値が違うなら `deploy/k3s/config` も。秘密の値なら `deploy/base/services` と `Taskfile.yml` の `k3s:apply` も)
3. [環境と設定](09-environments.md#環境変数)の表(必須のものは、ルートの `README.md` の表も)

## 定期の仕事を足す

reconciler か watcher の、機能の `service/`(`watcher/src/route/service` など)に、`Name()` と `Run(ctx)` を持つ `Step` を作り、`wire.go` の `steps` に足す。1 つの失敗で他を止めず、失敗は集めて返す(`watcher/src/workload/service/workload.go` が見本)。

## サービスを足す

```sh
task service:new -- 名前   # 英小文字で始まる、英小文字と数字の 3〜20 文字
```

watcher を写した骨組みができ、`services.txt`、compose、Taskfile、`architecture.md` に登録される。残りの足し忘れは `task lint` が知らせる。

`.dockerignore` だけは、登録も確認もされない。`!名前` の行を自分で足す(無いと、イメージのビルドが `COPY` で失敗する)。

## 依存や Go の版を上げる

- 依存: 使っているモジュールのディレクトリで `go get` と `go mod tidy`。モジュールは 9 つあり、それぞれに `go.mod` がある。
- Go: `go.mod`、`Taskfile.yml` の `GO_TOOLCHAIN`、各サービスの `Dockerfile`(タグと digest の両方)、`.github/workflows/ci.yml` をそろえる。ずれは `tools/checks` が止める。
- 上げたら `task vuln` で脆弱性を確かめる。
