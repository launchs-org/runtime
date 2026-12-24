# 4. アーキテクチャ

最終更新: 2026-12-24 21:47 JST

[← ファイルの場所](03-repository.md) | [目次](README.md) | [次: コーディング規約 →](05-coding.md)

- [層](#層)
- [起動の順番](#起動の順番)
- [デプロイが Kubernetes に届くまで](#デプロイが-kubernetes-に届くまで)
- [状態が戻ってくるまで](#状態が戻ってくるまで)
- [ログが保存されるまで](#ログが保存されるまで)
- [状態の決まり方](#状態の決まり方)
- [壊れないための工夫](#壊れないための工夫)
- [もっと詳しく](#もっと詳しく)

## 層

```mermaid
flowchart TD
    main[main.go / wire.go] --> controller
    controller -->|interface| service
    service -->|interface| repository
    service -->|interface| cluster
    service -->|interface| registry
    repository --> db[(PostgreSQL)]
    cluster --> k8s[Kubernetes]
    registry --> reg[コンテナレジストリ]
```

| 層 | すること | してはいけないこと |
|---|---|---|
| `controller` | HTTP と JSON を読み書きし、エラーを `code` に変える | DB や Kubernetes を直接使う |
| `service` | 手順を組み立てる。他のデータを見ないと決まらない判定 | 具体の DB や Kubernetes の型を知る |
| `model` | 1 つのオブジェクトの中で決まる規則、検証、状態の判断 | GORM、Kubernetes、`net/http` を使う |
| `repository` | DB の読み書きとロック | Kubernetes を触る |
| `cluster` | Kubernetes の読み書きと manifest の組み立て | DB を触る |

`model` はどの層からも使える。サービスどうしは import できない。どちらも lint(depguard)が止める。

**迷ったら:** 他のデータを見ずに決まるなら `model`、見ないと決まらないなら `service`。

## 起動の順番

1. PostgreSQL
2. `migrate`: Kubernetes のバージョンが範囲内か → マイグレーション → クラスタの ID を DB に記録(記録があれば、同じかを確かめる)
3. `logger` と、`runner`、`reconciler`、`watcher`。後の 3 つは、DB に記録したクラスタと、つないだ先が同じかを確かめてから働く。違えば止まる

`migrate` が失敗すると、他は起動しない。

## デプロイが Kubernetes に届くまで

`POST /api/v1/workloads/{id}/specs` を例に、読む順番を示す。

| 順 | 場所 | すること |
|---|---|---|
| 1 | `runner/src/controller/auth.go` | 鍵を確かめる |
| 2 | `runner/src/workload/controller/deploy.go` | JSON を読む |
| 3 | `runner/src/workload/service/deploy.go` の `Deploy` | 手順の本体。ここから読むと早い |
| 4 | `runner/src/workload/model/spec.go` の `NewSpec` | 入力を検証する。誤りはまとめて返す |
| 5 | `runner/src/registry/registry.go` | タグを digest に固定する(DB のロックの外で行う) |
| 6 | `runner/src/workload/repository/workload_change.go` | 行をロックし、今の版と比べ、違えば新しい版を保存する |
| 7 | `runner/src/workload/controller/deploy.go` | `202` を返す。**ここまでで、Kubernetes にはまだ何も起きていない** |
| 8 | `reconciler/src/workload/service/workload.go` | 次の回で、DB の行を読む |
| 9 | `reconciler/src/workload/cluster/workload.go` | 今の Deployment と比べる |
| 10 | `reconciler/src/workload/cluster/workload_config.go` | 新しい版の ConfigMap と Secret を作る。秘密の値はここで初めて復号する |
| 11 | `reconciler/src/workload/cluster/workload_replace.go` | Deployment を置き換える。ローリング更新が始まる |

## 状態が戻ってくるまで

| 順 | 場所 | すること |
|---|---|---|
| 1 | `watcher/src/workload/service/workload.go` の `observe` | Workload を 1 つずつ見る |
| 2 | `watcher/src/workload/cluster/workload.go` | Deployment と Pod を読み、Kubernetes の言葉を実行基盤の言葉に直す |
| 3 | `watcher/src/workload/model/judge.go` の `Judge` | 状態を決める。DB も Kubernetes も触らない純粋な関数で、時刻も引数 |
| 4 | `watcher/src/workload/repository/workload.go` | 変わったときだけ、状態の列を書く |

`reconciler` と `watcher` の繰り返しは `shared/service/loop.go` の `Loop` で、仕事は `Step` として足す。

## ログが保存されるまで

1. 各ノードの Fluent Bit が、コンテナの標準出力と標準エラーを読み、Tenant などのラベルを付けて logger に送る(`fluent-bit/fluent-bit.yaml`)
2. `logger/src/controller/ingest.go` が鍵を確かめ、本文を読む。送り直せば直る失敗は 503、直らないものは 4xx を返す(Fluent Bit は 4xx を捨てる)
3. `logger/src/service/ingest.go` と `logger/src/repository/log.go` が、日ごとのパーティションに書く
4. リーダーの 1 台が、先の日の表を作り、古い日の表と、消した Tenant のログを消す(`logger/src/service/maintenance.go`)

16KiB を超える行は、分かれたまま `partial` の印を付けて保存する。

## 状態の決まり方

```mermaid
stateDiagram-v2
    [*] --> progressing: 作成、デプロイ、台数の変更、再起動
    progressing --> running: 全台が今の版で 10 秒使えた
    progressing --> degraded: 時間切れ、または待っても直らない理由
    progressing --> stopped: count が 0 で、すべて止まった
    running --> degraded: 足りない状態が 60 秒続いた
    degraded --> running: 全台が使えるようになった
```

- デプロイが失敗しても、実行基盤は前の版に戻さない。`degraded` と理由を返し、戻すかは PaaS が決める。失敗している間も、多くの場合は古い版が動き続ける。
- 削除を受け付けると、どの状態でも API は `deleting` を返す。
- 判断の細かい条件は、仕様書 [03-deploy.md](../specs/03-deploy.md) の「決めること」にある。

## 壊れないための工夫

コードを直すとき、次を崩さないようにする。

| 工夫 | 理由 |
|---|---|
| 1 つの列を書くサービスは 1 つだけ([database.md](../database.md)) | 2 つのサービスが上書きし合わないように |
| 行のロックは Tenant → Volume → Workload の順 | デッドロックを防ぐ |
| Kubernetes の更新は `update`(resourceVersion 付き)だけ。`patch` は使わない | 他の人の変更を、気づかずに上書きしないように |
| 反映はどこで落ちても、次の回に続きからできる | reconciler はいつ止まるか分からない |
| 秘密の値は `shared/secret` の `Value` で持つ | ログや JSON に出しても、値が見えない |
| リーダーは PostgreSQL のロックで 1 台だけ選ぶ | 複数台で動かしても、二重に反映しない |
| 時刻は引数で受け取る | テストで時刻を決められる |

## もっと詳しく

- [architecture.md](../architecture.md): 段階ごとの、今のコードの細かい動き
- [database.md](../database.md): テーブル、ラベル、同時の要求の扱い
- `dev-docs/architecture.drawio`: 全体の図。段階 0 より前の形のままで、今とは違う
